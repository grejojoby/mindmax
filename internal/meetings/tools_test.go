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

func TestChatToolsSendsToolsAndReadsToolCalls(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"search_notes","arguments":"{\"query\":\"budget\"}"}}]}}]}`)
	}))
	defer srv.Close()
	var spec ToolSpec
	spec.Type, spec.Function.Name, spec.Function.Parameters = "function", "search_notes", json.RawMessage(`{"type":"object"}`)
	meter := &countingMeter{allow: 10}
	h := &Handler{provider: NewProvider()}
	msg, err := h.AgentChat(context.Background(), ProviderConfig{BaseURL: srv.URL, Key: "k-12345678", Model: "m", Meter: meter},
		[]ChatMessage{{Role: "user", Content: Text("hi")}}, []ToolSpec{spec})
	if err != nil || len(msg.ToolCalls) != 1 || msg.ToolCalls[0].Function.Name != "search_notes" || !strings.Contains(msg.ToolCalls[0].Function.Arguments, "budget") || msg.Role != "assistant" {
		t.Fatalf("%+v %v", msg, err)
	}
	if body["tool_choice"] != "auto" || body["temperature"] != float64(0) || len(body["tools"].([]any)) != 1 || meter.reserved["text"] != 1 {
		t.Fatalf("request %v, reserved %v", body, meter.reserved)
	}
	// Over budget: nothing is sent.
	meter.allow = 0
	if _, err := h.AgentChat(context.Background(), ProviderConfig{BaseURL: srv.URL, Key: "k-12345678", Model: "m", Meter: &countingMeter{}}, nil, nil); ErrorCode(err) != "budget_exceeded" {
		t.Fatalf("budget: %v", err)
	}
}
