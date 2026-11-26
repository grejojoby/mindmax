package meetings

// Tool calling for agents (P5.3; decision 0007): OpenAI-compatible /chat/completions with "tools", which FastRouter
// and OpenRouter accept. A model or router that rejects tools surfaces as a provider error; there is no fallback.

import (
	"bytes"
	"context"
	"encoding/json"
)

// ChatMessage is one message of a tool-calling conversation.
type ChatMessage struct {
	Role       string     `json:"role"`
	Content    *string    `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

// ToolCall is a model's request to run one tool with JSON arguments.
type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// ToolSpec describes one tool to the model.
type ToolSpec struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function"`
}

// Text is a helper for message content.
func Text(s string) *string { return &s }

// ChatTools sends one tool-calling request at temperature 0 and returns the assistant's message.
func (p *Provider) ChatTools(ctx context.Context, cfg ProviderConfig, messages []ChatMessage, tools []ToolSpec) (ChatMessage, error) {
	body, _ := json.Marshal(map[string]any{"model": cfg.Model, "temperature": 0, "messages": messages, "tools": tools, "tool_choice": "auto"})
	data, err := p.do(ctx, cfg, "/chat/completions", "application/json", bytes.NewReader(body))
	if err != nil {
		return ChatMessage{}, err
	}
	var out struct {
		Choices []struct {
			Message ChatMessage `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(data, &out) != nil || len(out.Choices) == 0 {
		return ChatMessage{}, errBadOutput
	}
	m := out.Choices[0].Message
	m.Role = "assistant"
	return m, nil
}

// AgentConfig returns the summary model configuration for agents, metered against the text budget. It fails with
// consent_required or not_configured, sending nothing, unless Agents are allowed and a summary model and key are set.
func (h *Handler) AgentConfig(ctx context.Context, workspace string) (ProviderConfig, error) {
	s, err := h.loadSettings(ctx, workspace)
	if err != nil {
		return ProviderConfig{}, err
	}
	switch {
	case !s.ConsentAgents:
		return ProviderConfig{}, failure("consent_required", "Agents are off. Allow them in AI settings. Nothing was sent.")
	case s.SummaryModel == "" || len(s.KeyCiphertext) == 0:
		return ProviderConfig{}, failure("not_configured", "Set a summary model and an API key in AI settings. Nothing was sent.")
	case h.sealer == nil:
		return ProviderConfig{}, failure("not_configured", "The server has no encryption secret to read the provider key. Set MINDMAX_SECRET_KEY.")
	}
	key, err := h.sealer.Open(s.KeyCiphertext, []byte(workspace))
	if err != nil {
		return ProviderConfig{}, failure("not_configured", "The saved provider key cannot be read. Save it again in AI settings.")
	}
	meter := dbMeter{pool: h.pool, workspace: workspace, budgets: map[string]*int64{"text": s.budget("text")}}
	return ProviderConfig{BaseURL: s.BaseURL, Key: string(key), Model: s.SummaryModel, Meter: meter}, nil
}

// AgentChat reserves one text request and sends one tool-calling request.
func (h *Handler) AgentChat(ctx context.Context, cfg ProviderConfig, messages []ChatMessage, tools []ToolSpec) (ChatMessage, error) {
	if err := cfg.reserve(ctx, "text", 1); err != nil {
		return ChatMessage{}, err
	}
	return h.provider.ChatTools(ctx, cfg, messages, tools)
}
