package meetings

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/jackc/pgx/v5"
)

// settingsRow is the stored configuration. The key stays ciphertext here.
type settingsRow struct {
	BaseURL            string
	KeyCiphertext      []byte
	TranscriptionModel string
	SummaryModel       string
	Language           string
	ConsentAudio       bool
	ConsentText        bool
	EmbeddingModel     string
	ConsentEmbeddings  bool
	ConsentAsk         bool
	ConsentAgents      bool
	// Monthly budgets; nil means no limit.
	BudgetAudioMinutes   *int32
	BudgetTextRequests   *int32
	BudgetEmbeddingChars *int64
	// AudioRetentionDays: days meeting audio is kept after a transcript; nil keeps it until deleted.
	AudioRetentionDays *int32
	// P4.3: who transcribes audio. "fastrouter" (text only) or "sarvam" (speaker turns with times).
	SpeechProvider      string
	SarvamKeyCiphertext []byte
	SarvamModel         string
	SarvamMode          string
	// P5.5: who answers text requests. "router" (the OpenAI-compatible provider above) or "anthropic" (Claude API).
	TextProvider           string
	AnthropicKeyCiphertext []byte
	AnthropicModel         string
}

// sarvamKeyAAD binds a sealed Sarvam key to its workspace and purpose, so it can never be opened as the FastRouter key.
func sarvamKeyAAD(workspace string) []byte { return []byte(workspace + "\x00sarvam") }

// budget is a capability's monthly budget in metered units (audio seconds, text requests, embedding characters).
func (s settingsRow) budget(capability string) *int64 {
	var v int64
	switch {
	case capability == "audio" && s.BudgetAudioMinutes != nil:
		v = int64(*s.BudgetAudioMinutes) * 60
	case capability == "text" && s.BudgetTextRequests != nil:
		v = int64(*s.BudgetTextRequests)
	case capability == "embedding" && s.BudgetEmbeddingChars != nil:
		v = *s.BudgetEmbeddingChars
	default:
		return nil
	}
	return &v
}

func defaultSettings() settingsRow {
	days := int32(DefaultAudioRetentionDays)
	return settingsRow{BaseURL: DefaultBaseURL, TranscriptionModel: DefaultTranscriptionModel, Language: "auto", AudioRetentionDays: &days,
		SpeechProvider: "fastrouter", SarvamModel: "saaras:v4", SarvamMode: "transcribe", TextProvider: "router", AnthropicModel: DefaultAnthropicModel}
}

func (h *Handler) loadSettings(ctx context.Context, workspace string) (settingsRow, error) {
	s := defaultSettings()
	err := h.pool.QueryRow(ctx, `SELECT base_url,api_key_ciphertext,transcription_model,summary_model,language,consent_audio,consent_text,embedding_model,consent_embeddings,budget_audio_minutes,budget_text_requests,budget_embedding_chars,consent_ask,audio_retention_days,speech_provider,sarvam_key_ciphertext,sarvam_model,sarvam_mode,consent_agents,text_provider,anthropic_key_ciphertext,anthropic_model FROM public.mindmax_meeting_settings WHERE workspace_id=$1`, workspace).
		Scan(&s.BaseURL, &s.KeyCiphertext, &s.TranscriptionModel, &s.SummaryModel, &s.Language, &s.ConsentAudio, &s.ConsentText, &s.EmbeddingModel, &s.ConsentEmbeddings, &s.BudgetAudioMinutes, &s.BudgetTextRequests, &s.BudgetEmbeddingChars, &s.ConsentAsk, &s.AudioRetentionDays, &s.SpeechProvider, &s.SarvamKeyCiphertext, &s.SarvamModel, &s.SarvamMode, &s.ConsentAgents, &s.TextProvider, &s.AnthropicKeyCiphertext, &s.AnthropicModel)
	if errors.Is(err, pgx.ErrNoRows) {
		return defaultSettings(), nil
	}
	return s, err
}

// needs lists what must be configured before a stage may send data to the provider.
func (s settingsRow) needs(stage string) []string {
	out := []string{}
	switch {
	case stage == "transcribe" && s.SpeechProvider == "sarvam":
		if len(s.SarvamKeyCiphertext) == 0 {
			out = append(out, "sarvam_key")
		}
	case stage != "transcribe" && s.TextProvider == "anthropic":
		if len(s.AnthropicKeyCiphertext) == 0 {
			out = append(out, "anthropic_key")
		}
	case len(s.KeyCiphertext) == 0:
		out = append(out, "api_key")
	}
	if stage == "transcribe" {
		if !s.ConsentAudio {
			out = append(out, "audio_consent")
		}
		return out
	}
	if !s.ConsentText {
		out = append(out, "text_consent")
	}
	if s.TextProvider != "anthropic" && s.SummaryModel == "" {
		out = append(out, "summary_model")
	}
	return out
}

type SettingsView struct {
	BaseURL            string `json:"baseUrl"`
	ProviderHost       string `json:"providerHost"`
	KeyConfigured      bool   `json:"keyConfigured"`
	TranscriptionModel string `json:"transcriptionModel"`
	// TranscriptionModelRetires is the announced shutdown date (YYYY-MM-DD) of the configured model, if any.
	TranscriptionModelRetires string  `json:"transcriptionModelRetires,omitempty"`
	SummaryModel              string  `json:"summaryModel"`
	Language                  string  `json:"language"`
	ConsentAudio              bool    `json:"consentAudio"`
	ConsentText               bool    `json:"consentText"`
	EncryptionAvailable       bool    `json:"encryptionAvailable"`
	AudioToolAvailable        bool    `json:"audioToolAvailable"`
	EmbeddingModel            string  `json:"embeddingModel"`
	ConsentEmbeddings         bool    `json:"consentEmbeddings"`
	ConsentAsk                bool    `json:"consentAsk"`
	ConsentAgents             bool    `json:"consentAgents"`
	BudgetAudioMinutes        *int32  `json:"budgetAudioMinutes"`
	BudgetTextRequests        *int32  `json:"budgetTextRequests"`
	BudgetEmbeddingChars      *int64  `json:"budgetEmbeddingChars"`
	AudioRetentionDays        *int32  `json:"audioRetentionDays"`
	SpeechProvider            string  `json:"speechProvider"`
	SpeechHost                string  `json:"speechHost"`
	SarvamKeyConfigured       bool    `json:"sarvamKeyConfigured"`
	SarvamModel               string  `json:"sarvamModel"`
	SarvamMode                string  `json:"sarvamMode"`
	TextProvider              string  `json:"textProvider"`
	TextHost                  string  `json:"textHost"`
	AnthropicKeyConfigured    bool    `json:"anthropicKeyConfigured"`
	AnthropicModel            string  `json:"anthropicModel"`
	Usage                     []Usage `json:"usage"`
}

func (h *Handler) settingsView(s settingsRow) SettingsView {
	host := ""
	if u, err := url.Parse(s.BaseURL); err == nil {
		host = u.Host
	}
	return SettingsView{
		BaseURL: s.BaseURL, ProviderHost: host, KeyConfigured: len(s.KeyCiphertext) > 0,
		TranscriptionModel: s.TranscriptionModel, TranscriptionModelRetires: RetirementDate(s.TranscriptionModel), SummaryModel: s.SummaryModel, Language: s.Language,
		ConsentAudio: s.ConsentAudio, ConsentText: s.ConsentText,
		EncryptionAvailable: h.sealer != nil, AudioToolAvailable: h.audio.Available(),
		EmbeddingModel: s.EmbeddingModel, ConsentEmbeddings: s.ConsentEmbeddings, ConsentAsk: s.ConsentAsk, ConsentAgents: s.ConsentAgents,
		BudgetAudioMinutes: s.BudgetAudioMinutes, BudgetTextRequests: s.BudgetTextRequests, BudgetEmbeddingChars: s.BudgetEmbeddingChars,
		AudioRetentionDays: s.AudioRetentionDays, SpeechProvider: s.SpeechProvider, SpeechHost: speechHost(s, host),
		SarvamKeyConfigured: len(s.SarvamKeyCiphertext) > 0, SarvamModel: s.SarvamModel, SarvamMode: s.SarvamMode, Usage: []Usage{},
		TextProvider: s.TextProvider, TextHost: textHost(s, host), AnthropicKeyConfigured: len(s.AnthropicKeyCiphertext) > 0, AnthropicModel: s.AnthropicModel,
	}
}

// textHost is where transcript and note text go for minutes, Ask AI and agents.
func textHost(s settingsRow, routerHost string) string {
	if s.TextProvider == "anthropic" {
		return "api.anthropic.com"
	}
	return routerHost
}

// speechHost is where meeting audio goes for transcription.
func speechHost(s settingsRow, fastRouterHost string) string {
	if s.SpeechProvider == "sarvam" {
		return "api.sarvam.ai"
	}
	return fastRouterHost
}

var languageCode = regexp.MustCompile(`^[a-z]{2}$`)

func validModel(m string, required bool) (string, bool) {
	m = strings.TrimSpace(m)
	if m == "" {
		return m, !required
	}
	if utf8.RuneCountInString(m) > 100 || strings.EqualFold(m, "fastrouter/auto") {
		return m, false
	}
	for _, r := range m {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return m, false
		}
	}
	return m, true
}

type settingsInput struct {
	BaseURL            string  `json:"baseUrl"`
	TranscriptionModel string  `json:"transcriptionModel"`
	SummaryModel       string  `json:"summaryModel"`
	Language           string  `json:"language"`
	ConsentAudio       bool    `json:"consentAudio"`
	ConsentText        bool    `json:"consentText"`
	APIKey             *string `json:"apiKey"`
	ClearAPIKey        bool    `json:"clearApiKey"`
	EmbeddingModel     string  `json:"embeddingModel"`
	ConsentEmbeddings  bool    `json:"consentEmbeddings"`
	ConsentAsk         bool    `json:"consentAsk"`
	// ConsentAgents: absent keeps the current value.
	ConsentAgents        *bool  `json:"consentAgents"`
	BudgetAudioMinutes   *int32 `json:"budgetAudioMinutes"`
	BudgetTextRequests   *int32 `json:"budgetTextRequests"`
	BudgetEmbeddingChars *int64 `json:"budgetEmbeddingChars"`
	// AudioRetentionDays: absent keeps the current value (older clients), null keeps audio until deleted.
	AudioRetentionDays json.RawMessage `json:"audioRetentionDays"`
	// P4.3. Absent fields keep their current values.
	SpeechProvider    *string `json:"speechProvider"`
	SarvamModel       *string `json:"sarvamModel"`
	SarvamMode        *string `json:"sarvamMode"`
	SarvamAPIKey      *string `json:"sarvamApiKey"`
	ClearSarvamAPIKey bool    `json:"clearSarvamApiKey"`
	// P5.5. Absent fields keep their current values.
	TextProvider         *string `json:"textProvider"`
	AnthropicModel       *string `json:"anthropicModel"`
	AnthropicAPIKey      *string `json:"anthropicApiKey"`
	ClearAnthropicAPIKey bool    `json:"clearAnthropicApiKey"`
}

func (h *Handler) getSettings(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	s, err := h.loadSettings(r.Context(), p.WorkspaceID)
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	v := h.settingsView(s)
	if v.Usage, err = h.usageThisMonth(r.Context(), p.WorkspaceID, s); err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	reply(w, 200, v)
}

func (h *Handler) putSettings(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in settingsInput
	if !decode(w, r, &in) {
		return
	}
	base, err := ValidateBaseURL(in.BaseURL)
	if err != nil || len(base) > 300 {
		msg := "Enter a full provider address such as https://api.fastrouter.ai/api/v1."
		if err != nil {
			msg = err.Error()
		}
		fail(w, 400, "invalid", msg)
		return
	}
	tm, ok := validModel(in.TranscriptionModel, true)
	if !ok {
		fail(w, 400, "invalid", "Enter an explicit transcription model ID, for example openai/gpt-transcribe. Automatic routing is not allowed.")
		return
	}
	sm, ok := validModel(in.SummaryModel, false)
	if !ok {
		fail(w, 400, "invalid", "Enter an explicit summary model ID. Automatic routing is not allowed.")
		return
	}
	em, ok := validModel(in.EmbeddingModel, false)
	if !ok {
		fail(w, 400, "invalid", "Enter an explicit embedding model ID. Automatic routing is not allowed.")
		return
	}
	if (in.BudgetAudioMinutes != nil && (*in.BudgetAudioMinutes < 0 || *in.BudgetAudioMinutes > 1000000)) ||
		(in.BudgetTextRequests != nil && (*in.BudgetTextRequests < 0 || *in.BudgetTextRequests > 1000000)) ||
		(in.BudgetEmbeddingChars != nil && (*in.BudgetEmbeddingChars < 0 || *in.BudgetEmbeddingChars > 1000000000000)) {
		fail(w, 400, "invalid", "Budgets are whole numbers from 0 (send nothing) upward; leave a budget empty for no limit.")
		return
	}
	retentionGiven := len(in.AudioRetentionDays) > 0
	var retention *int32
	if retentionGiven && string(in.AudioRetentionDays) != "null" {
		var d int32
		if json.Unmarshal(in.AudioRetentionDays, &d) != nil || d < 0 || d > 3650 {
			fail(w, 400, "invalid", "Keep meeting audio for 0 to 3,650 days, or until deleted.")
			return
		}
		retention = &d
	}
	lang := strings.ToLower(strings.TrimSpace(in.Language))
	if lang == "" {
		lang = "auto"
	}
	if lang != "auto" && !languageCode.MatchString(lang) {
		fail(w, 400, "invalid", "Choose Auto or a two-letter language code such as en or hi.")
		return
	}
	current, err := h.loadSettings(r.Context(), p.WorkspaceID)
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	if !retentionGiven {
		retention = current.AudioRetentionDays
	}
	agents := current.ConsentAgents
	if in.ConsentAgents != nil {
		agents = *in.ConsentAgents
	}
	speech, sarvamModel, sarvamMode := current.SpeechProvider, current.SarvamModel, current.SarvamMode
	if in.SpeechProvider != nil {
		speech = *in.SpeechProvider
	}
	if in.SarvamModel != nil {
		sarvamModel = strings.TrimSpace(*in.SarvamModel)
	}
	if in.SarvamMode != nil {
		sarvamMode = *in.SarvamMode
	}
	if speech != "fastrouter" && speech != "sarvam" {
		fail(w, 400, "invalid", "Choose FastRouter or Sarvam for transcription.")
		return
	}
	if m, ok := validModel(sarvamModel, true); !ok || len(m) > 60 {
		fail(w, 400, "invalid", "Enter an explicit Sarvam model ID, for example saaras:v4.")
		return
	}
	if _, ok := SarvamModes[sarvamMode]; !ok {
		fail(w, 400, "invalid", "Choose a Sarvam output mode.")
		return
	}
	sarvamCipher := current.SarvamKeyCiphertext
	switch {
	case in.ClearSarvamAPIKey:
		sarvamCipher = nil
	case in.SarvamAPIKey != nil:
		key := strings.TrimSpace(*in.SarvamAPIKey)
		if len(key) < 8 || len(key) > 400 || strings.ContainsFunc(key, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
			fail(w, 400, "invalid", "That does not look like a Sarvam API key. Paste it again without spaces.")
			return
		}
		if h.sealer == nil {
			fail(w, 503, "encryption_unavailable", "The server has no encryption secret. Set MINDMAX_SECRET_KEY, restart Mindmax, then save the key.")
			return
		}
		if sarvamCipher, err = h.sealer.Seal([]byte(key), sarvamKeyAAD(p.WorkspaceID)); err != nil {
			fail(w, 503, "unavailable", "")
			return
		}
	}
	textProvider, anthropicModel := current.TextProvider, current.AnthropicModel
	if in.TextProvider != nil {
		textProvider = *in.TextProvider
	}
	if in.AnthropicModel != nil {
		anthropicModel = strings.TrimSpace(*in.AnthropicModel)
	}
	if textProvider != "router" && textProvider != "anthropic" {
		fail(w, 400, "invalid", "Choose the OpenAI-compatible provider or the Claude API for text.")
		return
	}
	if m, ok := validModel(anthropicModel, true); !ok || !strings.HasPrefix(m, "claude-") {
		fail(w, 400, "invalid", "Enter a Claude model ID, for example claude-sonnet-5-5.")
		return
	}
	anthropicCipher := current.AnthropicKeyCiphertext
	switch {
	case in.ClearAnthropicAPIKey:
		anthropicCipher = nil
	case in.AnthropicAPIKey != nil:
		key := strings.TrimSpace(*in.AnthropicAPIKey)
		if len(key) < 8 || len(key) > 400 || strings.ContainsFunc(key, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
			fail(w, 400, "invalid", "That does not look like a Claude API key. Paste it again without spaces.")
			return
		}
		if h.sealer == nil {
			fail(w, 503, "encryption_unavailable", "The server has no encryption secret. Set MINDMAX_SECRET_KEY, restart Mindmax, then save the key.")
			return
		}
		if anthropicCipher, err = h.sealer.Seal([]byte(key), anthropicKeyAAD(p.WorkspaceID)); err != nil {
			fail(w, 503, "unavailable", "")
			return
		}
	}
	cipher := current.KeyCiphertext
	switch {
	case in.ClearAPIKey:
		cipher = nil
	case in.APIKey != nil:
		key := strings.TrimSpace(*in.APIKey)
		if len(key) < 8 || len(key) > 400 || strings.ContainsFunc(key, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
			fail(w, 400, "invalid", "That does not look like an API key. Paste it again without spaces.")
			return
		}
		if h.sealer == nil {
			fail(w, 503, "encryption_unavailable", "The server has no encryption secret. Set MINDMAX_SECRET_KEY, restart Mindmax, then save the key.")
			return
		}
		cipher, err = h.sealer.Seal([]byte(key), []byte(p.WorkspaceID))
		if err != nil {
			fail(w, 503, "unavailable", "")
			return
		}
	}
	_, err = h.pool.Exec(r.Context(), `INSERT INTO public.mindmax_meeting_settings(workspace_id,base_url,api_key_ciphertext,transcription_model,summary_model,language,consent_audio,consent_text,updated_by,embedding_model,consent_embeddings,budget_audio_minutes,budget_text_requests,budget_embedding_chars,consent_ask,audio_retention_days,speech_provider,sarvam_key_ciphertext,sarvam_model,sarvam_mode,consent_agents,text_provider,anthropic_key_ciphertext,anthropic_model)
		SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24 WHERE EXISTS(SELECT 1 FROM public.mindmax_memberships WHERE user_id=$9 AND workspace_id=$1 AND role='owner')
		ON CONFLICT(workspace_id) DO UPDATE SET base_url=$2,api_key_ciphertext=$3,transcription_model=$4,summary_model=$5,language=$6,consent_audio=$7,consent_text=$8,updated_by=$9,embedding_model=$10,consent_embeddings=$11,budget_audio_minutes=$12,budget_text_requests=$13,budget_embedding_chars=$14,consent_ask=$15,audio_retention_days=$16,speech_provider=$17,sarvam_key_ciphertext=$18,sarvam_model=$19,sarvam_mode=$20,consent_agents=$21,text_provider=$22,anthropic_key_ciphertext=$23,anthropic_model=$24,updated_at=CURRENT_TIMESTAMP`,
		p.WorkspaceID, base, cipher, tm, sm, lang, in.ConsentAudio, in.ConsentText, p.UserID, em, in.ConsentEmbeddings, in.BudgetAudioMinutes, in.BudgetTextRequests, in.BudgetEmbeddingChars, in.ConsentAsk, retention, speech, sarvamCipher, sarvamModel, sarvamMode, agents, textProvider, anthropicCipher, anthropicModel)
	if err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	current.BaseURL, current.KeyCiphertext, current.TranscriptionModel, current.SummaryModel = base, cipher, tm, sm
	current.Language, current.ConsentAudio, current.ConsentText = lang, in.ConsentAudio, in.ConsentText
	// Turning embeddings on, or changing the model, queues every live note of the workspace for (re)indexing.
	if (in.ConsentEmbeddings && !current.ConsentEmbeddings) || (in.ConsentEmbeddings && em != current.EmbeddingModel) {
		if _, err = h.pool.Exec(r.Context(), `INSERT INTO public.mindmax_embedding_queue(note_id,owner_id,workspace_id) SELECT id,owner_id,workspace_id FROM public.mindmax_notes WHERE workspace_id=$1 AND deleted_at IS NULL
			ON CONFLICT(note_id) DO UPDATE SET not_before=clock_timestamp(),attempts=0,last_error=''`, p.WorkspaceID); err != nil {
			fail(w, 503, "unavailable", "")
			return
		}
	}
	current.EmbeddingModel, current.ConsentEmbeddings, current.ConsentAsk = em, in.ConsentEmbeddings, in.ConsentAsk
	current.BudgetAudioMinutes, current.BudgetTextRequests, current.BudgetEmbeddingChars = in.BudgetAudioMinutes, in.BudgetTextRequests, in.BudgetEmbeddingChars
	current.AudioRetentionDays = retention
	current.ConsentAgents = agents
	current.SpeechProvider, current.SarvamKeyCiphertext, current.SarvamModel, current.SarvamMode = speech, sarvamCipher, sarvamModel, sarvamMode
	current.TextProvider, current.AnthropicKeyCiphertext, current.AnthropicModel = textProvider, anthropicCipher, anthropicModel
	v := h.settingsView(current)
	if v.Usage, err = h.usageThisMonth(r.Context(), p.WorkspaceID, current); err != nil {
		fail(w, 503, "unavailable", "")
		return
	}
	reply(w, 200, v)
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil || dec.More() {
		fail(w, 400, "invalid", "Invalid request.")
		return false
	}
	return true
}
