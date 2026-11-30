package meetings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
)

const DefaultBaseURL = "https://api.fastrouter.ai/api/v1"

// DefaultTranscriptionModel is OpenAI's current file-transcription model. The earlier default, gpt-4o-transcribe,
// shuts down on 26 February 2027 (RetirementDate).
const DefaultTranscriptionModel = "openai/gpt-transcribe"

// usesLanguagesList reports whether a model takes the `languages` list instead of the singular `language` field
// (OpenAI's gpt-transcribe family). Its default response is JSON, so no response_format is sent either.
func usesLanguagesList(model string) bool {
	name := model[strings.LastIndex(model, "/")+1:]
	return name == "gpt-transcribe" || strings.HasPrefix(name, "gpt-transcribe-")
}

// IsSarvamModel reports whether a transcription model is one of Sarvam's speech models served by FastRouter
// (for example sarvam/saaras:v3). FastRouter documents a BCP-47 `language_code` for them instead of `language`, always
// answers in JSON and returns text only (no speakers or times). Read 30 November 2026.
func IsSarvamModel(model string) bool { return strings.HasPrefix(strings.ToLower(model), "sarvam/") }

// SarvamSliceSecs is the slice length for Sarvam models. Sarvam's own REST speech API takes about 30 seconds of audio
// per request; FastRouter does not state a limit for these models, so slices stay under 30 seconds.
const SarvamSliceSecs = 25

// sarvamLanguageCode maps the settings language ("en", "hi", "auto") to a BCP-47 code for India, or "" to auto-detect.
func sarvamLanguageCode(lang string) string {
	if lang == "" || lang == "auto" {
		return ""
	}
	return lang + "-IN"
}

// RetirementDate is the date a known transcription model stops working, or "" when none is announced.
// Source: OpenAI's deprecations page (notice 26 August 2026), read 26 November 2026.
func RetirementDate(model string) string {
	name := model[strings.LastIndex(model, "/")+1:]
	switch {
	case name == "whisper-1", name == "gpt-4o-transcribe", name == "gpt-4o-transcribe-diarize", name == "gpt-4o-mini-transcribe", strings.HasPrefix(name, "gpt-4o-mini-transcribe-"):
		return "2027-02-26"
	}
	return ""
}

// ProviderConfig is resolved per request from workspace settings. Key is secret:
// it only ever goes into the Authorization header.
type ProviderConfig struct {
	// Kind is "" for an OpenAI-compatible router, "anthropic" for the Claude API (text only, P5.5).
	Kind    string
	BaseURL string
	Key     string
	Model   string
	// Language is "auto" or an ISO-639-1 code. Auto omits the field.
	Language string
	// Meter reserves budgeted usage before each request (nil: unmetered, tests only).
	Meter Meter
}

// reserve asks the meter, if any, before data leaves the server.
func (c ProviderConfig) reserve(ctx context.Context, capability string, units int64) error {
	if c.Meter == nil {
		return nil
	}
	return c.Meter.Reserve(ctx, capability, units)
}

// providerError carries only the HTTP status. Response bodies are never kept
// because they may echo request content.
type providerError struct{ status int }

func (e providerError) Error() string {
	if e.status == 0 {
		return "provider request failed"
	}
	return fmt.Sprintf("provider returned HTTP %d", e.status)
}

type Provider struct{ client *http.Client }

func NewProvider() *Provider {
	return &Provider{client: &http.Client{
		// A redirect could carry the Authorization header to another host.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// ValidateBaseURL accepts an https URL, or http on a loopback host (development and
// tests), without credentials, query or fragment. It returns the URL without a
// trailing slash.
func ValidateBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return "", errors.New("Enter a full provider address such as https://api.fastrouter.ai/api/v1.")
	}
	switch u.Scheme {
	case "https":
	case "http":
		ip := net.ParseIP(u.Hostname())
		if !(u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback())) {
			return "", errors.New("Use https. Plain http is allowed only for localhost.")
		}
	default:
		return "", errors.New("Use an https provider address.")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func (p *Provider) do(ctx context.Context, cfg ProviderConfig, path, contentType string, body io.Reader) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.BaseURL+path, body)
	if err != nil {
		return nil, providerError{}
	}
	req.Header.Set("Authorization", "Bearer "+cfg.Key)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, providerError{} // url.Error text is dropped on purpose
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, providerError{status: resp.StatusCode}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, providerError{status: resp.StatusCode}
	}
	return data, nil
}

// Transcribe sends one slice. The model returns no timestamps or speakers.
func (p *Provider) Transcribe(ctx context.Context, cfg ProviderConfig, m4a []byte) (string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("model", cfg.Model)
	list := usesLanguagesList(cfg.Model)
	sarvam := IsSarvamModel(cfg.Model)
	if !list && !sarvam {
		_ = w.WriteField("response_format", "json")
	}
	if sarvam {
		if code := sarvamLanguageCode(cfg.Language); code != "" {
			_ = w.WriteField("language_code", code)
		}
	} else if cfg.Language != "" && cfg.Language != "auto" {
		if list {
			_ = w.WriteField("languages[]", cfg.Language)
		} else {
			_ = w.WriteField("language", cfg.Language)
		}
	}
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="file"; filename="slice.m4a"`)
	h.Set("Content-Type", "audio/mp4")
	part, err := w.CreatePart(h)
	if err != nil {
		return "", err
	}
	if _, err = part.Write(m4a); err != nil {
		return "", err
	}
	if err = w.Close(); err != nil {
		return "", err
	}
	data, err := p.do(ctx, cfg, "/audio/transcriptions", w.FormDataContentType(), &buf)
	if err != nil {
		return "", err
	}
	var out struct {
		Text *string `json:"text"`
	}
	if json.Unmarshal(data, &out) != nil || out.Text == nil {
		return "", providerError{status: http.StatusOK}
	}
	return *out.Text, nil
}

// Chat sends the minutes request: temperature 0, no response_format.
func (p *Provider) Chat(ctx context.Context, cfg ProviderConfig, system, user string) (string, error) {
	if cfg.Kind == "anthropic" {
		return p.anthropicChat(ctx, cfg, system, user)
	}
	body, _ := json.Marshal(map[string]any{
		"model":       cfg.Model,
		"temperature": 0,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": user},
		},
	})
	data, err := p.do(ctx, cfg, "/chat/completions", "application/json", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content any `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(data, &out) != nil || len(out.Choices) == 0 {
		return "", errBadOutput
	}
	text, ok := out.Choices[0].Message.Content.(string)
	if !ok {
		return "", errBadOutput
	}
	return text, nil
}

// Embed asks the embedding model for one vector per input, in input order (OpenAI-compatible /embeddings).
func (p *Provider) Embed(ctx context.Context, cfg ProviderConfig, inputs []string) ([][]float32, error) {
	body, _ := json.Marshal(map[string]any{"model": cfg.Model, "input": inputs})
	data, err := p.do(ctx, cfg, "/embeddings", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	var out struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &out) != nil || len(out.Data) != len(inputs) {
		return nil, errBadOutput
	}
	vectors := make([][]float32, len(inputs))
	for _, d := range out.Data {
		if d.Index < 0 || d.Index >= len(inputs) || vectors[d.Index] != nil || len(d.Embedding) == 0 || len(d.Embedding) > 8192 {
			return nil, errBadOutput
		}
		vectors[d.Index] = d.Embedding
	}
	dims := len(vectors[0])
	for _, v := range vectors {
		if len(v) != dims {
			return nil, errBadOutput
		}
	}
	return vectors, nil
}
