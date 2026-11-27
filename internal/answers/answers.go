// Package answers implements Ask AI (P3.5): answer a question from notes the person selected, citing them. It sends
// nothing until asked, only the selected notes the person may read, within a bounded context, and it returns
// "not enough evidence" rather than an uncited answer.
package answers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/meetings"
	"github.com/grejojoby/mindmax/internal/search"
	"github.com/grejojoby/mindmax/internal/semantic"
	"github.com/grejojoby/mindmax/internal/sharing"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	MaxSources      = 8
	MaxContextChars = 12000
	maxPassages     = 24
	maxQuestion     = 1000
	maxAnswer       = 6000
)

type Handler struct {
	Pool    *pgxpool.Pool
	Config  func(ctx context.Context, workspace string) (meetings.ProviderConfig, error)
	Chat    func(ctx context.Context, cfg meetings.ProviderConfig, system, user string) (string, error)
	Timeout time.Duration // default 90 seconds
}

// Selected names a note to answer from: one's own, or one shared with the person (ShareID set).
type Selected struct {
	NoteID  string `json:"noteId"`
	ShareID string `json:"shareId,omitempty"`
}

// Passage is a numbered excerpt given to the model; a citation points at one.
type Passage struct {
	ID         string `json:"id"` // S1, S2, …
	NoteID     string `json:"noteId"`
	ShareID    string `json:"shareId,omitempty"`
	Title      string `json:"title"`
	ChunkIndex int    `json:"chunkIndex"`
	Text       string `json:"text"`
}

type Answer struct {
	Answer       string    `json:"answer"`
	Insufficient bool      `json:"insufficient"`
	Citations    []Passage `json:"citations"` // the passages the answer cites, in order of first citation
	Passages     []Passage `json:"passages"`  // everything that was sent
	Model        string    `json:"model"`
}

// ErrUnavailable means a selected note is not one the person may read; nothing is sent.
var ErrUnavailable = errors.New("a selected note is not available")

type source struct {
	sel         Selected
	title, text string
}

// load reads every selected note the person may read, or fails with ErrUnavailable.
func (h *Handler) load(ctx context.Context, p identity.Principal, sel []Selected) ([]source, error) {
	var out []source
	for _, s := range sel {
		var title, text string
		var err error
		if s.ShareID == "" {
			err = h.Pool.QueryRow(ctx, `SELECT title, public.mindmax_note_text(content) FROM public.mindmax_notes
				WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL
				AND EXISTS(SELECT 1 FROM public.mindmax_memberships m WHERE m.user_id=$2 AND m.workspace_id=$3)`, s.NoteID, p.UserID, p.WorkspaceID).Scan(&title, &text)
		} else {
			// The same rule as reading a share: live share to this person from an active owner, and the note is the
			// shared one or, when sub-notes are included, a live descendant of it.
			err = h.Pool.QueryRow(ctx, `WITH RECURSIVE sh AS (
					SELECT s.note_id, s.owner_id, s.workspace_id, s.include_children FROM public.mindmax_shares s
					JOIN public.mindmax_users u ON u.id=s.owner_id
					JOIN public.mindmax_notes r ON r.id=s.note_id AND r.owner_id=s.owner_id AND r.workspace_id=s.workspace_id AND r.deleted_at IS NULL
					WHERE s.id=$2 AND s.recipient_id=$3 AND s.revoked_at IS NULL AND u.disabled_at IS NULL),
				up(id, parent_id, depth) AS (
					SELECT n.id, n.parent_id, 0 FROM public.mindmax_notes n, sh WHERE n.id=$1 AND n.owner_id=sh.owner_id AND n.workspace_id=sh.workspace_id AND n.deleted_at IS NULL
					UNION ALL
					SELECT n.id, n.parent_id, up.depth+1 FROM public.mindmax_notes n JOIN up ON n.id=up.parent_id, sh
					WHERE n.owner_id=sh.owner_id AND n.workspace_id=sh.workspace_id AND n.deleted_at IS NULL AND up.depth<64)
				SELECT n.title, public.mindmax_note_text(n.content) FROM public.mindmax_notes n, sh
				WHERE n.id=$1 AND EXISTS(SELECT 1 FROM up WHERE up.id=sh.note_id AND (up.depth=0 OR sh.include_children))`, s.NoteID, s.ShareID, p.UserID).Scan(&title, &text)
			if errors.Is(err, pgx.ErrNoRows) { // a project grant (P7.4): any live note of the shared project
				err = h.Pool.QueryRow(ctx, `SELECT n.title, public.mindmax_note_text(n.content) FROM public.mindmax_notes n WHERE n.id=$1 AND `+
					fmt.Sprintf(sharing.ProjectGrantNoteSQL, "$2", "$3"), s.NoteID, s.ShareID, p.UserID).Scan(&title, &text)
			}
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrUnavailable
		}
		if err != nil {
			return nil, err
		}
		out = append(out, source{s, title, text})
	}
	return out, nil
}

// Passages picks the excerpts to send: every source's best-matching chunk first, then the next best chunks overall,
// within MaxContextChars and maxPassages. Chunks are scored by how many question words they contain as word prefixes.
func Passages(sources []source, question string) []Passage {
	words := search.Words(question)
	type cand struct {
		src, idx, score int
		text            string
	}
	score := func(text string) int {
		lower := strings.ToLower(text)
		tokens := strings.FieldsFunc(lower, func(r rune) bool { return !isWordRune(r) })
		n := 0
		for _, w := range words {
			for _, t := range tokens {
				if strings.HasPrefix(t, w) {
					n++
					break
				}
			}
		}
		return n
	}
	var all []cand
	best := map[int]int{} // source -> index into all of its best chunk
	for si, s := range sources {
		for ci, ch := range semantic.Split(s.title, s.text) {
			c := cand{si, ci, score(ch.Text), ch.Text}
			if b, ok := best[si]; !ok || c.score > all[b].score {
				best[si] = len(all)
			}
			all = append(all, c)
		}
	}
	chosen := map[int]bool{}
	used := 0
	take := func(i int) bool {
		n := utf8.RuneCountInString(all[i].text)
		if chosen[i] || len(chosen) >= maxPassages || used+n > MaxContextChars {
			return false
		}
		chosen[i], used = true, used+n
		return true
	}
	for si := range sources {
		if b, ok := best[si]; ok {
			take(b)
		}
	}
	order := make([]int, len(all))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return all[order[a]].score > all[order[b]].score })
	for _, i := range order {
		if all[i].score > 0 {
			take(i)
		}
	}
	// Keep the notes' own order so passages read naturally.
	var picked []int
	for i := range all {
		if chosen[i] {
			picked = append(picked, i)
		}
	}
	out := make([]Passage, len(picked))
	for k, i := range picked {
		c := all[i]
		s := sources[c.src]
		out[k] = Passage{ID: "S" + strconv.Itoa(k+1), NoteID: s.sel.NoteID, ShareID: s.sel.ShareID, Title: s.title, ChunkIndex: c.idx, Text: c.text}
	}
	return out
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r) }

const system = `You answer questions using only the numbered sources from the user's own notes.
Rules:
- Use only facts stated in the sources. Do not use outside knowledge.
- After every sentence of the answer, cite the source or sources it comes from as [S1], [S2] and so on.
- If the sources do not contain enough information to answer, set "insufficient" to true and say briefly what is missing.
- Answer in the language of the question.
- Reply with one JSON object only: {"answer": "...", "insufficient": false}`

func prompt(question string, passages []Passage) string {
	var sb strings.Builder
	sb.WriteString("Question: " + question + "\n\nSources:\n")
	for _, p := range passages {
		sb.WriteString("[" + p.ID + "] " + strings.ReplaceAll(p.Text, "\n", " — ") + "\n")
	}
	return sb.String()
}

var citation = regexp.MustCompile(`\[S(\d{1,3})\]`)
var fence = regexp.MustCompile("(?s)^\\s*```(?:json)?\\s*(.*?)\\s*```\\s*$")

// Interpret validates the model's reply: only citations of passages that were sent count, an answer without a valid
// citation is not shown as an answer, and unknown citation markers are removed.
func Interpret(raw string, passages []Passage) (Answer, bool) {
	if m := fence.FindStringSubmatch(raw); m != nil {
		raw = m[1]
	}
	var out struct {
		Answer       string `json:"answer"`
		Insufficient bool   `json:"insufficient"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(raw)), &out) != nil {
		return Answer{}, false
	}
	text := strings.TrimSpace(out.Answer)
	if utf8.RuneCountInString(text) > maxAnswer {
		text = string([]rune(text)[:maxAnswer]) + "…"
	}
	byID := map[string]Passage{}
	for _, p := range passages {
		byID[p.ID] = p
	}
	seen := map[string]bool{}
	var cited []Passage
	text = citation.ReplaceAllStringFunc(text, func(m string) string {
		id := "S" + citation.FindStringSubmatch(m)[1]
		p, ok := byID[id]
		if !ok {
			return "" // a source that was never sent
		}
		if !seen[id] {
			seen[id] = true
			cited = append(cited, p)
		}
		return m
	})
	text = strings.Join(strings.Fields(text), " ")
	a := Answer{Answer: text, Insufficient: out.Insufficient, Citations: cited, Passages: passages}
	if !a.Insufficient && len(cited) == 0 {
		a.Insufficient = true
		a.Answer = "The selected notes do not contain enough evidence to answer this. The model's reply cited none of them, so it is not shown."
	}
	if a.Citations == nil {
		a.Citations = []Passage{}
	}
	return a, true
}

// Ask answers a question from the selected notes.
func (h *Handler) Ask(ctx context.Context, p identity.Principal, question string, sel []Selected) (Answer, error) {
	sources, err := h.load(ctx, p, sel)
	if err != nil {
		return Answer{}, err
	}
	passages := Passages(sources, question)
	if len(passages) == 0 {
		return Answer{Insufficient: true, Answer: "The selected notes are empty.", Citations: []Passage{}, Passages: []Passage{}}, nil
	}
	cfg, err := h.Config(ctx, p.WorkspaceID)
	if err != nil {
		return Answer{}, err
	}
	raw, err := h.Chat(ctx, cfg, system, prompt(question, passages))
	if err != nil {
		return Answer{}, err
	}
	a, ok := Interpret(raw, passages)
	if !ok {
		return Answer{}, meetings.Failure("bad_output", "The model's reply could not be read. Nothing is shown; try again.")
	}
	a.Model = cfg.Model
	return a, nil
}

// ServeHTTP serves POST /api/v1/ask {question, sources: [{noteId, shareId?}]}; wrap it with the session middleware.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, code, msg string) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"code": code, "error": msg})
	}
	p, ok := identity.PrincipalFromContext(r.Context())
	if !ok {
		fail(401, "unauthorized", "Sign in to continue.")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		fail(405, "method", "Method not allowed.")
		return
	}
	var in struct {
		Question string     `json:"question"`
		Sources  []Selected `json:"sources"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in) != nil {
		fail(400, "invalid", "Send a question and the notes to answer from.")
		return
	}
	in.Question = strings.TrimSpace(in.Question)
	if in.Question == "" || utf8.RuneCountInString(in.Question) > maxQuestion {
		fail(422, "invalid", "Ask a question of up to 1,000 characters.")
		return
	}
	if len(in.Sources) == 0 || len(in.Sources) > MaxSources {
		fail(422, "invalid", "Choose 1 to 8 notes to answer from.")
		return
	}
	seen := map[string]bool{}
	for _, s := range in.Sources {
		if !validUUID(s.NoteID) || (s.ShareID != "" && !validUUID(s.ShareID)) || seen[s.NoteID] {
			fail(422, "invalid", "The selected notes are not valid.")
			return
		}
		seen[s.NoteID] = true
	}
	timeout := h.Timeout
	if timeout == 0 {
		timeout = 90 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	a, err := h.Ask(ctx, p, in.Question, in.Sources)
	switch {
	case err == nil:
		_ = json.NewEncoder(w).Encode(a)
	case errors.Is(err, ErrUnavailable):
		fail(404, "not_found", "One of the selected notes is not available to you. Nothing was sent.")
	case r.Context().Err() != nil:
		// The person cancelled; the connection is gone.
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded):
		fail(504, "timeout", "Ask AI took too long. Try fewer or shorter notes.")
	case meetings.ErrorCode(err) == "consent_required" || meetings.ErrorCode(err) == "not_configured":
		fail(409, meetings.ErrorCode(err), err.Error())
	case meetings.ErrorCode(err) == "budget_exceeded":
		fail(409, "budget_exceeded", "This month's text budget in AI settings is used up, and Ask AI counts against it. Nothing was sent. Raise the budget or wait for next month.")
	case meetings.ErrorCode(err) == "bad_output":
		fail(502, "bad_output", err.Error())
	default:
		fail(502, "provider_error", "The provider could not answer. Check AI settings and try again.")
	}
}

func validUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
		} else if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
