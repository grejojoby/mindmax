package providers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func validOptions(provider string) Options {
	return Options{Provider: provider, Model: "example/model", Route: "example-provider", Version: "2026-10-21", APIKey: "private-test-key", Live: true, Policy: Policy{ExternalText: true}}
}
func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
}

const chatSuccess = `{"choices":[{"message":{"role":"assistant","content":"READY"},"finish_reason":"stop"}]}`
const claudeSuccess = `{"type":"message","role":"assistant","content":[{"type":"text","text":"READY"}],"stop_reason":"end_turn"}`

func TestDryRunAndDeniedPermissionNeverSend(t *testing.T) {
	client := &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected egress"); return nil, nil })}
	o := validOptions("openrouter")
	o.Live, o.APIKey, o.Policy = false, "", Policy{}
	r, err := probe(context.Background(), o, client)
	if err != nil || r.Status != "dry_run" {
		t.Fatalf("dry run: %+v %v", r, err)
	}
	o.Live = true
	o.APIKey = "private-test-key"
	o.Policy = Policy{ExternalAudio: true, ExternalEmbeddings: true, ExternalAgentActions: true}
	if _, err := probe(context.Background(), o, client); !errors.Is(err, ErrPolicy) {
		t.Fatal(err)
	}
	o.Policy.ExternalText = true
	o.APIKey = ""
	if _, err := probe(context.Background(), o, client); !errors.Is(err, ErrConfig) {
		t.Fatal(err)
	}
}

func TestExplicitDestinationsAndNoBroaderRouting(t *testing.T) {
	for _, provider := range []string{"openrouter", "fastrouter", "anthropic"} {
		t.Run(provider, func(t *testing.T) {
			o := validOptions(provider)
			calls := 0
			client := &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				expected := map[string]string{"openrouter": "https://openrouter.ai/api/v1/chat/completions", "fastrouter": "https://api.fastrouter.ai/api/v1/chat/completions", "anthropic": "https://api.anthropic.com/v1/messages"}[provider]
				if req.URL.String() != expected || req.Method != "POST" {
					t.Fatal("unexpected destination", req.URL)
				}
				var payload map[string]any
				if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
					t.Fatal(err)
				}
				if payload["model"] != o.Model || payload["tools"] != nil || payload["models"] != nil {
					t.Fatal("unexpected model or tools")
				}
				messages := payload["messages"].([]any)
				if len(messages) != 1 || messages[0].(map[string]any)["content"] != syntheticPrompt {
					t.Fatal("unexpected prompt")
				}
				if provider == "anthropic" {
					if req.Header.Get("x-api-key") != o.APIKey || req.Header.Get("anthropic-version") != o.Version || req.Header.Get("Authorization") != "" {
						t.Fatal("wrong Anthropic authentication")
					}
					return response(200, claudeSuccess), nil
				}
				if req.Header.Get("Authorization") != "Bearer "+o.APIKey {
					t.Fatal("missing bearer credential")
				}
				routing := payload["provider"].(map[string]any)
				if routing["allow_fallbacks"] != false || routing["order"] != nil || len(routing["only"].([]any)) != 1 || routing["only"].([]any)[0] != o.Route {
					t.Fatal("broadened routing")
				}
				if provider == "openrouter" && (routing["zdr"] != true || routing["data_collection"] != "deny" || routing["require_parameters"] != true) {
					t.Fatal("missing private routing constraints")
				}
				return response(200, chatSuccess), nil
			})}
			r, err := probe(context.Background(), o, client)
			if err != nil || r.Status != "ok" || !r.ReplyMatched || calls != 1 {
				t.Fatalf("%+v %v calls=%d", r, err, calls)
			}
		})
	}
}

func TestInvalidConfigurationNeverSends(t *testing.T) {
	client := &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected egress"); return nil, nil })}
	for _, mutate := range []func(*Options){
		func(o *Options) { o.Provider = "codex-subscription" }, func(o *Options) { o.Model = "" },
		func(o *Options) { o.Model = "fastrouter/auto" }, func(o *Options) { o.Model = "openrouter/auto" },
		func(o *Options) { o.Model = "openrouter/free" },
		func(o *Options) { o.Model = "openrouter/auto-code" },
		func(o *Options) { o.Model = "openrouter/pareto-code" },
		func(o *Options) { o.Model = "fastrouter/free" },
		func(o *Options) { o.Model = "vendor/model:free" },
		func(o *Options) { o.Model = "vendor/model:online" },
		func(o *Options) { o.Model = "x\nsecret" }, func(o *Options) { o.Route = "" },
		func(o *Options) { o.APIKey = "key\nsecret" },
		func(o *Options) { o.Provider = "anthropic"; o.Version = "latest" },
		func(o *Options) { o.Provider = "anthropic"; o.Workspace = "bad\nheader" },
	} {
		o := validOptions("openrouter")
		mutate(&o)
		if _, err := probe(context.Background(), o, client); !errors.Is(err, ErrConfig) {
			t.Fatalf("bad config accepted: %v", err)
		}
	}
}

func TestRedirectIsNotFollowedAndErrorsAreRedacted(t *testing.T) {
	for _, status := range []int{302, 401, 429, 500} {
		calls := 0
		client := &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
			calls++
			r := response(status, "private-test-key and secret prompt")
			r.Header.Set("Location", "https://untrusted.example/steal")
			return r, nil
		})}
		_, err := probe(context.Background(), validOptions("openrouter"), client)
		if !errors.Is(err, ErrProvider) || calls != 1 {
			t.Fatalf("redirect/retry: %v calls=%d", err, calls)
		}
		if strings.Contains(err.Error(), "private-test-key") || strings.Contains(err.Error(), "secret prompt") {
			t.Fatal("sensitive error")
		}
	}
	client := &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) { return nil, errors.New("secret transport detail") })}
	if _, err := probe(context.Background(), validOptions("openrouter"), client); err != ErrNetwork {
		t.Fatal("transport error leaked", err)
	}
}

func TestMalformedOversizeAndToolResponsesFailClosed(t *testing.T) {
	for _, body := range []string{
		`{`, `{}`, `{"choices":[]}`, `{"choices":[{"message":{"role":"assistant","content":null},"finish_reason":"stop"}]}`,
		strings.Replace(chatSuccess, `"stop"`, `"length"`, 1),
		strings.Replace(chatSuccess, `"content":"READY"`, `"content":"READY","tool_calls":[{"name":"shell"}]`, 1),
		chatSuccess + strings.Repeat(" ", maxResponseBytes),
		chatSuccess + ` {"second":"object"}`,
	} {
		client := &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) { return response(200, body), nil })}
		if _, err := probe(context.Background(), validOptions("openrouter"), client); !errors.Is(err, ErrResponse) {
			t.Fatal("invalid response accepted", err)
		}
	}
	client := &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		r := response(200, chatSuccess)
		r.Header.Set("Content-Type", "text/html")
		return r, nil
	})}
	if _, err := probe(context.Background(), validOptions("openrouter"), client); !errors.Is(err, ErrResponse) {
		t.Fatal("unexpected content type accepted", err)
	}
}

func TestCancellationAndReportContainNoGeneratedText(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Millisecond)
	defer cancel()
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) { <-r.Context().Done(); return nil, r.Context().Err() })}
	if _, err := probe(ctx, validOptions("openrouter"), client); err != ErrNetwork {
		t.Fatal(err)
	}
	client.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
		return response(200, strings.Replace(chatSuccess, "READY", "private generated text", 1)), nil
	})
	r, err := probe(context.Background(), validOptions("openrouter"), client)
	encoded, _ := json.Marshal(r)
	if err != nil || r.ReplyMatched || strings.Contains(string(encoded), "private") {
		t.Fatalf("response leaked: %s %v", encoded, err)
	}
}

func TestAnthropicToolIncompleteAndEmptyOutputRejected(t *testing.T) {
	for _, body := range []string{
		strings.Replace(claudeSuccess, `"end_turn"`, `"max_tokens"`, 1),
		strings.Replace(claudeSuccess, `"end_turn"`, `"tool_use"`, 1),
		strings.Replace(claudeSuccess, `"type":"text"`, `"type":"tool_use"`, 1),
		strings.Replace(claudeSuccess, `"text":"READY"`, `"text":null`, 1),
		strings.Replace(claudeSuccess, `"text":"READY"`, `"text":" "`, 1),
	} {
		client := &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) { return response(200, body), nil })}
		if _, err := probe(context.Background(), validOptions("anthropic"), client); !errors.Is(err, ErrResponse) {
			t.Fatal("invalid Anthropic response accepted", err)
		}
	}
}
