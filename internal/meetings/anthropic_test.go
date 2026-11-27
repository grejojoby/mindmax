package meetings

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeClaude answers Messages API requests with reply and records the last request.
func fakeClaude(t *testing.T, reply string) (*httptest.Server, *map[string]any, *http.Header) {
	t.Helper()
	body, header := map[string]any{}, http.Header{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		body = map[string]any{}
		_ = json.Unmarshal(raw, &body)
		header = r.Header.Clone()
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	return srv, &body, &header
}

func TestClaudeChatSendsAMessagesRequest(t *testing.T) {
	srv, body, header := fakeClaude(t, `{"content":[{"type":"text","text":"{\"summary\":"},{"type":"text","text":"\"ok\"}"}],"stop_reason":"end_turn"}`)
	got, err := NewProvider().Chat(context.Background(), ProviderConfig{Kind: "anthropic", BaseURL: srv.URL, Key: "sk-ant-test-1", Model: "claude-sonnet-5-5"}, "Be exact.", "Transcript: hello")
	if err != nil || got != `{"summary":"ok"}` {
		t.Fatalf("%q %v", got, err)
	}
	b := *body
	if b["system"] != "Be exact." || b["model"] != "claude-sonnet-5-5" || b["max_tokens"] != float64(anthropicMaxTokens) {
		t.Fatalf("request %v", b)
	}
	for _, k := range []string{"temperature", "top_p", "top_k", "tools"} {
		if _, ok := b[k]; ok {
			t.Fatalf("%s must not be sent: %v", k, b)
		}
	}
	msgs := b["messages"].([]any)
	if len(msgs) != 1 || msgs[0].(map[string]any)["role"] != "user" {
		t.Fatalf("messages %v", msgs)
	}
	h := *header
	if h.Get("x-api-key") != "sk-ant-test-1" || h.Get("anthropic-version") != anthropicVersion || h.Get("Authorization") != "" {
		t.Fatalf("headers %v", h)
	}
}

func TestClaudeToolsRoundTrip(t *testing.T) {
	srv, body, _ := fakeClaude(t, `{"content":[{"type":"text","text":"Searching."},{"type":"tool_use","id":"toolu_2","name":"search_notes","input":{"query":"budget"}}],"stop_reason":"tool_use"}`)
	var spec ToolSpec
	spec.Type, spec.Function.Name, spec.Function.Description, spec.Function.Parameters = "function", "search_notes", "Search notes.", json.RawMessage(`{"type":"object"}`)
	var call ToolCall
	call.ID, call.Type, call.Function.Name, call.Function.Arguments = "toolu_1", "function", "read_note", `{"id":"n1"}`
	history := []ChatMessage{
		{Role: "system", Content: Text("You are an agent.")},
		{Role: "user", Content: Text("Find the budget.")},
		{Role: "assistant", ToolCalls: []ToolCall{call}},
		{Role: "tool", ToolCallID: "toolu_1", Content: Text("Budget is fixed.")},
	}
	h := &Handler{provider: NewProvider()}
	msg, err := h.AgentChat(context.Background(), ProviderConfig{Kind: "anthropic", BaseURL: srv.URL, Key: "sk-ant-test-1", Model: "claude-haiku-5-5", Meter: &countingMeter{allow: 5}}, history, []ToolSpec{spec})
	if err != nil || msg.Role != "assistant" || msg.Content == nil || *msg.Content != "Searching." || len(msg.ToolCalls) != 1 {
		t.Fatalf("%+v %v", msg, err)
	}
	if c := msg.ToolCalls[0]; c.ID != "toolu_2" || c.Function.Name != "search_notes" || !strings.Contains(c.Function.Arguments, "budget") {
		t.Fatalf("tool call %+v", c)
	}
	b := *body
	raw, _ := json.Marshal(b["messages"])
	want := `[{"role":"user","content":[{"type":"text","text":"Find the budget."}]},` +
		`{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"read_note","input":{"id":"n1"}}]},` +
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"Budget is fixed."}]}]`
	var wantV any
	_ = json.Unmarshal([]byte(want), &wantV)
	if norm, _ := json.Marshal(wantV); string(raw) != string(norm) {
		t.Fatalf("messages\n got %s\nwant %s", raw, want)
	}
	tools, _ := json.Marshal(b["tools"])
	if string(tools) != `[{"description":"Search notes.","input_schema":{"type":"object"},"name":"search_notes"}]` || b["system"] != "You are an agent." {
		t.Fatalf("tools %s system %v", tools, b["system"])
	}
}

func TestClaudeFailuresKeepNoBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		_, _ = io.WriteString(w, `{"error":{"message":"invalid x-api-key sk-ant-test-1"}}`)
	}))
	defer srv.Close()
	_, err := NewProvider().Chat(context.Background(), ProviderConfig{Kind: "anthropic", BaseURL: srv.URL, Key: "sk-ant-test-1", Model: "claude-sonnet-5-5", Meter: &countingMeter{allow: 5}}, "s", "u")
	if err == nil || strings.Contains(err.Error(), "sk-ant") {
		t.Fatalf("error must not carry the body: %v", err)
	}
	if _, err := anthropicReply([]byte(`{"content":[]}`)); err != errBadOutput {
		t.Fatalf("an empty reply is bad output: %v", err)
	}
}
