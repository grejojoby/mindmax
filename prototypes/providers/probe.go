package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const syntheticPrompt = "Reply with exactly the word READY."
const maxResponseBytes = 64 * 1024
const timeout = 30 * time.Second

// Options selects one documented API connection. Subscription runtimes are separate.
type Options struct {
	Provider  string
	Model     string
	Route     string
	Version   string
	Workspace string
	APIKey    string
	Live      bool
	Policy    Policy
}

// Report intentionally excludes credentials, raw responses and generated text.
type Report struct {
	Status        string `json:"status"`
	Provider      string `json:"provider"`
	Model         string `json:"model"`
	ReplyMatched  bool   `json:"reply_matched"`
	ResponseBytes int    `json:"response_bytes"`
	ElapsedMS     int64  `json:"elapsed_ms"`
}

var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,199}$`)

func configuration(o Options) (string, map[string]any, error) {
	model := strings.ToLower(o.Model)
	// Router-owned virtual models and colon modifiers can select another model,
	// endpoint or external tool. This probe only accepts an unmodified model ID.
	if !identifier.MatchString(o.Model) || strings.HasPrefix(model, "openrouter/") || strings.HasPrefix(model, "fastrouter/") || strings.Contains(model, ":") || model == "auto" {
		return "", nil, ErrConfig
	}
	payload := map[string]any{
		"model":      o.Model,
		"messages":   []map[string]string{{"role": "user", "content": syntheticPrompt}},
		"max_tokens": 32,
		"stream":     false,
	}
	switch o.Provider {
	case "openrouter", "fastrouter":
		if !identifier.MatchString(o.Route) {
			return "", nil, ErrConfig
		}
		payload["provider"] = map[string]any{"only": []string{o.Route}, "allow_fallbacks": false}
		if o.Provider == "openrouter" {
			routing := payload["provider"].(map[string]any)
			routing["data_collection"], routing["zdr"], routing["require_parameters"] = "deny", true, true
			return "https://openrouter.ai/api/v1/chat/completions", payload, nil
		}
		return "https://api.fastrouter.ai/api/v1/chat/completions", payload, nil
	case "anthropic":
		if (o.Version != "2023-06-01" && o.Version != "2026-10-21") || (o.Workspace != "" && !identifier.MatchString(o.Workspace)) {
			return "", nil, ErrConfig
		}
		return "https://api.anthropic.com/v1/messages", payload, nil
	default:
		return "", nil, ErrConfig
	}
}

// Probe never reads credential files or environment variables. Live traffic requires
// caller-supplied API credentials and separate text permission. Tests use fake HTTP.
func Probe(ctx context.Context, options Options) (Report, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil // An inherited proxy must not receive credentials implicitly.
	defer transport.CloseIdleConnections()
	return probe(ctx, options, &http.Client{Transport: transport, Timeout: timeout})
}

func probe(ctx context.Context, o Options, client *http.Client) (Report, error) {
	report := Report{Status: "dry_run", Provider: o.Provider, Model: o.Model}
	endpoint, payload, err := configuration(o)
	if err != nil {
		return Report{}, err
	}
	if !o.Live {
		return report, nil
	}
	if err := o.Policy.Check(Text); err != nil {
		return Report{}, err
	}
	if len(o.APIKey) < 1 || len(o.APIKey) > 4096 || strings.TrimSpace(o.APIKey) != o.APIKey || strings.ContainsAny(o.APIKey, "\r\n\x00") {
		return Report{}, ErrConfig
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Report{}, ErrConfig
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return Report{}, ErrConfig
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	if o.Provider == "anthropic" {
		request.Header.Set("x-api-key", o.APIKey)
		request.Header.Set("anthropic-version", o.Version)
		if o.Workspace != "" {
			request.Header.Set("anthropic-workspace-id", o.Workspace)
		}
	} else {
		request.Header.Set("Authorization", "Bearer "+o.APIKey)
	}
	// Copy the testable client; neither an injected client's redirect policy nor
	// provider error responses may widen routing or introduce automatic retries.
	sender := *client
	sender.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	started := time.Now()
	response, err := sender.Do(request)
	if err != nil {
		return Report{}, ErrNetwork
	}
	if response.Body == nil {
		return Report{}, ErrResponse
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Report{}, ErrProvider
	}
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return Report{}, ErrResponse
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil || len(data) > maxResponseBytes {
		return Report{}, ErrResponse
	}
	text, err := responseText(o.Provider, data)
	if err != nil {
		return Report{}, err
	}
	report.Status, report.ReplyMatched = "ok", strings.TrimSpace(text) == "READY"
	report.ResponseBytes, report.ElapsedMS = len(data), time.Since(started).Milliseconds()
	return report, nil
}

func responseText(provider string, data []byte) (string, error) {
	if provider == "anthropic" {
		var result struct {
			Type       string `json:"type"`
			Role       string `json:"role"`
			StopReason string `json:"stop_reason"`
			Content    []struct {
				Type string  `json:"type"`
				Text *string `json:"text"`
			} `json:"content"`
		}
		if json.Unmarshal(data, &result) != nil || result.Type != "message" || result.Role != "assistant" || result.StopReason != "end_turn" || len(result.Content) == 0 {
			return "", ErrResponse
		}
		var text strings.Builder
		for _, block := range result.Content {
			if block.Type != "text" || block.Text == nil {
				return "", ErrResponse
			}
			text.WriteString(*block.Text)
		}
		if strings.TrimSpace(text.String()) == "" {
			return "", ErrResponse
		}
		return text.String(), nil
	}
	var result struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Role      string          `json:"role"`
				Content   *string         `json:"content"`
				ToolCalls json.RawMessage `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(data, &result) != nil || len(result.Choices) != 1 {
		return "", ErrResponse
	}
	choice := result.Choices[0]
	if choice.FinishReason != "stop" || choice.Message.Role != "assistant" || choice.Message.Content == nil || strings.TrimSpace(*choice.Message.Content) == "" {
		return "", ErrResponse
	}
	tools := strings.TrimSpace(string(choice.Message.ToolCalls))
	if tools != "" && tools != "null" && tools != "[]" {
		return "", ErrResponse
	}
	return *choice.Message.Content, nil
}
