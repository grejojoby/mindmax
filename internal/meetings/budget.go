package meetings

// Budgets (P3.1). Every request that sends data to a provider first reserves its size against the workspace's
// monthly budget for that capability: audio in seconds, text in requests, embeddings in characters. A reservation
// that would exceed the budget sends nothing and fails the job with budget_exceeded; there is never a fallback to
// another provider or model. Reservations are counted even if the request then fails, because the data was sent.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
)

// Meter reserves usage before a provider request. A nil Meter (tests) allows everything.
type Meter interface {
	Reserve(ctx context.Context, capability string, units int64) error
}

// Usage is one capability's use this month and its budget (nil: no limit).
type Usage struct {
	Capability string `json:"capability"`
	Units      int64  `json:"units"`
	Requests   int    `json:"requests"`
	Budget     *int64 `json:"budget"`
}

type dbMeter struct {
	pool      *database.DB
	workspace string
	budgets   map[string]*int64
	now       func() time.Time
}

func monthOf(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

var capabilityLabel = map[string]string{"audio": "audio", "text": "transcript text", "embedding": "embedding"}

func budgetExceeded(capability string) error {
	return failure("budget_exceeded", fmt.Sprintf("This month's %s budget in AI settings is used up. Nothing more was sent; the audio and notes are kept. Raise the budget or wait for next month.", capabilityLabel[capability]))
}

// Reserve atomically adds units to this month's usage if the result stays within the budget.
func (m dbMeter) Reserve(ctx context.Context, capability string, units int64) error {
	now := time.Now
	if m.now != nil {
		now = m.now
	}
	return m.pool.Write(ctx, func(tx *database.Tx) error {
		return reserveIn(ctx, tx, m.workspace, monthOf(now()), capability, units, m.budgets[capability])
	})
}

type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) *sql.Row
}

// reserveIn is the one atomic reservation, usable inside a transaction so that several capabilities are reserved
// together or not at all.
func reserveIn(ctx context.Context, q rowQuerier, workspace string, month time.Time, capability string, units int64, budget *int64) error {
	if units < 0 {
		units = 0
	}
	if budget != nil && units > *budget {
		return budgetExceeded(capability)
	}
	var total int64
	err := q.QueryRow(ctx, `INSERT INTO mindmax_ai_usage AS u(workspace_id,month,capability,units,requests) VALUES($1,$2,$3,$4,1)
		ON CONFLICT(workspace_id,month,capability) DO UPDATE SET units=u.units+EXCLUDED.units, requests=u.requests+1
		WHERE $5 IS NULL OR u.units+EXCLUDED.units <= $5
		RETURNING units`, workspace, month.Format("2006-01-02"), capability, units, budget).Scan(&total)
	if errors.Is(err, database.ErrNoRows) {
		return budgetExceeded(capability)
	}
	return err
}

// reserveNative counts a request the Mac app is about to send to its own provider (FastRouter) against this
// workspace's budgets. The page calls it after the Mac's own confirmation and before the Mac sends anything; audio
// (seconds still to transcribe) and text (the minutes request) are reserved together or not at all.
func (h *Handler) reserveNative(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		AudioSeconds int64 `json:"audioSeconds"`
		TextRequests int64 `json:"textRequests"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.AudioSeconds < 0 || in.AudioSeconds > 2*MaxDurationSecs || in.TextRequests < 0 || in.TextRequests > 1 {
		fail(w, 400, "invalid", "Invalid request.")
		return
	}
	m, s, ok := h.meetingOr(w, r, p)
	if !ok {
		return
	}
	if m.Source != "native" {
		fail(w, 409, "not_native", "Only meetings recorded by the Mac app are processed there.")
		return
	}
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	defer tx.Rollback()
	month := monthOf(time.Now())
	for _, c := range []struct {
		capability string
		units      int64
	}{{"audio", in.AudioSeconds}, {"text", in.TextRequests}} {
		if c.units == 0 {
			continue
		}
		if err := reserveIn(r.Context(), tx, p.WorkspaceID, month, c.capability, c.units, s.budget(c.capability)); err != nil {
			var je *jobError
			if errors.As(err, &je) {
				fail(w, 409, je.code, strings.Replace(je.message, "Nothing more was sent; the audio and notes are kept.", "Nothing was sent; the recording stays on this Mac.", 1))
				return
			}
			fail(w, 503, "unavailable", "")
			return
		}
	}
	if tx.Commit() != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// usageThisMonth lists every capability with its use and budget.
func (h *Handler) usageThisMonth(ctx context.Context, workspace string, s settingsRow) ([]Usage, error) {
	out := []Usage{{Capability: "audio", Budget: s.budget("audio")}, {Capability: "text", Budget: s.budget("text")}, {Capability: "embedding", Budget: s.budget("embedding")}}
	rows, err := h.pool.Query(ctx, `SELECT capability,units,requests FROM mindmax_ai_usage WHERE workspace_id=$1 AND month=$2`, workspace, monthOf(time.Now()).Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c string
		var units int64
		var requests int
		if err := rows.Scan(&c, &units, &requests); err != nil {
			return nil, err
		}
		for i := range out {
			if out[i].Capability == c {
				out[i].Units, out[i].Requests = units, requests
			}
		}
	}
	return out, rows.Err()
}

// EmbeddingConfig returns the provider configuration for embedding a workspace's notes, metered against its
// embedding budget. It fails with consent_required or not_configured, sending nothing, unless embeddings are
// allowed, a model is set and the key can be read.
func (h *Handler) EmbeddingConfig(ctx context.Context, workspace string) (ProviderConfig, error) {
	s, err := h.loadSettings(ctx, workspace)
	if err != nil {
		return ProviderConfig{}, err
	}
	switch {
	case !s.ConsentEmbeddings:
		return ProviderConfig{}, failure("consent_required", "Permission to send note text for embeddings is off in AI settings. Nothing was sent.")
	case s.EmbeddingModel == "" || len(s.KeyCiphertext) == 0:
		return ProviderConfig{}, failure("not_configured", "Set an embedding model and an API key in AI settings. Nothing was sent.")
	case h.sealer == nil:
		return ProviderConfig{}, failure("not_configured", "The server has no encryption secret to read the provider key. Set MINDMAX_SECRET_KEY.")
	}
	key, err := h.sealer.Open(s.KeyCiphertext, []byte(workspace))
	if err != nil {
		return ProviderConfig{}, failure("not_configured", "The saved provider key cannot be read. Save it again in AI settings.")
	}
	meter := dbMeter{pool: h.pool, workspace: workspace, budgets: map[string]*int64{"embedding": s.budget("embedding")}}
	return ProviderConfig{BaseURL: s.BaseURL, Key: string(key), Model: s.EmbeddingModel, Meter: meter}, nil
}

// Embed sends inputs to the embedding model after reserving their characters against the budget.
func (h *Handler) Embed(ctx context.Context, cfg ProviderConfig, inputs []string) ([][]float32, error) {
	var chars int64
	for _, in := range inputs {
		chars += int64(len([]rune(in)))
	}
	if err := cfg.reserve(ctx, "embedding", chars); err != nil {
		return nil, err
	}
	return h.provider.Embed(ctx, cfg, inputs)
}

// ErrorCode is the stable code of a job failure ("" for other errors).
func ErrorCode(err error) string {
	var je *jobError
	if errors.As(err, &je) {
		return je.code
	}
	return ""
}

// Failure makes a job failure with a stable code, for other packages' tests and callers.
func Failure(code, message string) error { return failure(code, message) }

// AskConfig returns the chat (summary) model configuration for Ask AI, metered against the text budget. It fails
// with consent_required or not_configured, sending nothing, unless Ask AI is allowed and a summary model and key are set.
func (h *Handler) AskConfig(ctx context.Context, workspace string) (ProviderConfig, error) {
	s, err := h.loadSettings(ctx, workspace)
	if err != nil {
		return ProviderConfig{}, err
	}
	switch {
	case !s.ConsentAsk:
		return ProviderConfig{}, failure("consent_required", "Ask AI is off. Allow sending selected notes for Ask AI in AI settings. Nothing was sent.")
	}
	return h.textConfig(s, workspace)
}

// textConfig is the configuration for text requests (minutes, Ask AI, agents), metered against the text budget: the
// Claude API when chosen (P5.5), otherwise the router's summary model. It fails with not_configured, sending nothing,
// when the chosen provider's key or model is missing or unreadable.
func (h *Handler) textConfig(s settingsRow, workspace string) (ProviderConfig, error) {
	if h.sealer == nil {
		return ProviderConfig{}, failure("not_configured", "The server has no encryption secret to read the provider key. Set MINDMAX_SECRET_KEY.")
	}
	meter := dbMeter{pool: h.pool, workspace: workspace, budgets: map[string]*int64{"text": s.budget("text")}}
	if s.TextProvider == "anthropic" {
		if len(s.AnthropicKeyCiphertext) == 0 || s.AnthropicModel == "" {
			return ProviderConfig{}, failure("not_configured", "Set a Claude API key and model in AI settings. Nothing was sent.")
		}
		key, err := h.sealer.Open(s.AnthropicKeyCiphertext, anthropicKeyAAD(workspace))
		if err != nil {
			return ProviderConfig{}, failure("not_configured", "The saved Claude API key cannot be read. Save it again in AI settings.")
		}
		return ProviderConfig{Kind: "anthropic", BaseURL: h.anthropicBase(), Key: string(key), Model: s.AnthropicModel, Meter: meter}, nil
	}
	if s.SummaryModel == "" || len(s.KeyCiphertext) == 0 {
		return ProviderConfig{}, failure("not_configured", "Set a summary model and an API key in AI settings. Nothing was sent.")
	}
	key, err := h.sealer.Open(s.KeyCiphertext, []byte(workspace))
	if err != nil {
		return ProviderConfig{}, failure("not_configured", "The saved provider key cannot be read. Save it again in AI settings.")
	}
	return ProviderConfig{BaseURL: s.BaseURL, Key: string(key), Model: s.SummaryModel, Meter: meter}, nil
}

// anthropicBase is the Claude API address (tests point it at a stand-in).
func (h *Handler) anthropicBase() string {
	if h.AnthropicBaseURL != "" {
		return h.AnthropicBaseURL
	}
	return AnthropicBaseURL
}

// Chat reserves one text request against the budget, then asks the chat model.
func (h *Handler) Chat(ctx context.Context, cfg ProviderConfig, system, user string) (string, error) {
	if err := cfg.reserve(ctx, "text", 1); err != nil {
		return "", err
	}
	return h.provider.Chat(ctx, cfg, system, user)
}
