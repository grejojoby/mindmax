package meetings

// The Claude API with an Anthropic Console API key (P5.5): minutes, Ask AI and agents can use Claude directly. This is
// API billing, not a Claude subscription: Anthropic does not allow third-party products to offer claude.ai sign-in
// without its approval (docs/evaluations/provider-eligibility.md). Transcription and embeddings stay on the router,
// since the Claude API offers neither.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

const (
	// AnthropicBaseURL is the Claude API.
	AnthropicBaseURL = "https://api.anthropic.com"
	// anthropicVersion is the API version Mindmax speaks; it rejects temperature, top_p and top_k.
	anthropicVersion = "2026-10-21"
	// DefaultAnthropicModel is the model a new configuration starts with.
	DefaultAnthropicModel = "claude-sonnet-5-5"
	anthropicMaxTokens    = 16000
)

// anthropicKeyAAD binds a sealed Claude API key to its workspace and purpose.
func anthropicKeyAAD(workspace string) []byte { return []byte(workspace + "\x00anthropic") }

type anthropicBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   string          `json:"content,omitempty"`
}

type anthropicMessage struct {
	Role    string           `json:"role"`
	Content []anthropicBlock `json:"content"`
}

type anthropicTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

// anthropicRequest turns an OpenAI-style conversation into a Messages API request: system messages become the
// top-level system prompt, assistant tool calls become tool_use blocks, and consecutive tool results become one user
// message of tool_result blocks.
func anthropicRequest(model string, messages []ChatMessage, tools []ToolSpec) map[string]any {
	var system []string
	var out []anthropicMessage
	add := func(role string, blocks ...anthropicBlock) {
		if n := len(out); n > 0 && out[n-1].Role == role {
			out[n-1].Content = append(out[n-1].Content, blocks...)
			return
		}
		out = append(out, anthropicMessage{Role: role, Content: blocks})
	}
	for _, m := range messages {
		text := ""
		if m.Content != nil {
			text = *m.Content
		}
		switch m.Role {
		case "system":
			system = append(system, text)
		case "assistant":
			var blocks []anthropicBlock
			if text != "" {
				blocks = append(blocks, anthropicBlock{Type: "text", Text: text})
			}
			for _, c := range m.ToolCalls {
				input := json.RawMessage(c.Function.Arguments)
				if !json.Valid(input) || len(bytes.TrimSpace(input)) == 0 {
					input = json.RawMessage(`{}`)
				}
				blocks = append(blocks, anthropicBlock{Type: "tool_use", ID: c.ID, Name: c.Function.Name, Input: input})
			}
			if len(blocks) > 0 {
				add("assistant", blocks...)
			}
		case "tool":
			add("user", anthropicBlock{Type: "tool_result", ToolUseID: m.ToolCallID, Content: text})
		default:
			add("user", anthropicBlock{Type: "text", Text: text})
		}
	}
	body := map[string]any{"model": model, "max_tokens": anthropicMaxTokens, "messages": out}
	if len(system) > 0 {
		body["system"] = strings.Join(system, "\n\n")
	}
	if len(tools) > 0 {
		list := make([]anthropicTool, 0, len(tools))
		for _, t := range tools {
			list = append(list, anthropicTool{Name: t.Function.Name, Description: t.Function.Description, InputSchema: t.Function.Parameters})
		}
		body["tools"] = list
		body["tool_choice"] = map[string]any{"type": "auto", "disable_parallel_tool_use": true}
	}
	return body
}

// anthropicReply turns a Messages API response into an assistant ChatMessage (text and tool calls).
func anthropicReply(data []byte) (ChatMessage, error) {
	var resp struct {
		Content []anthropicBlock `json:"content"`
	}
	if json.Unmarshal(data, &resp) != nil {
		return ChatMessage{}, errBadOutput
	}
	var text []string
	msg := ChatMessage{Role: "assistant"}
	for _, b := range resp.Content {
		switch b.Type {
		case "text":
			text = append(text, b.Text)
		case "tool_use":
			var c ToolCall
			c.ID, c.Type = b.ID, "function"
			c.Function.Name = b.Name
			c.Function.Arguments = string(b.Input)
			msg.ToolCalls = append(msg.ToolCalls, c)
		}
	}
	if len(text) == 0 && len(msg.ToolCalls) == 0 {
		return ChatMessage{}, errBadOutput
	}
	if len(text) > 0 {
		msg.Content = Text(strings.Join(text, ""))
	}
	return msg, nil
}

// anthropicCall sends one Messages API request. The key goes in x-api-key; error bodies are never kept.
func (p *Provider) anthropicCall(ctx context.Context, cfg ProviderConfig, body map[string]any) ([]byte, error) {
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.BaseURL+"/v1/messages", bytes.NewReader(raw))
	if err != nil {
		return nil, providerError{}
	}
	req.Header.Set("x-api-key", cfg.Key)
	req.Header.Set("anthropic-version", anthropicVersion)
	req.Header.Set("content-type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, providerError{}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil || resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, providerError{status: resp.StatusCode}
	}
	return data, nil
}

func (p *Provider) anthropicChat(ctx context.Context, cfg ProviderConfig, system, user string) (string, error) {
	data, err := p.anthropicCall(ctx, cfg, anthropicRequest(cfg.Model, []ChatMessage{{Role: "system", Content: Text(system)}, {Role: "user", Content: Text(user)}}, nil))
	if err != nil {
		return "", err
	}
	m, err := anthropicReply(data)
	if err != nil || m.Content == nil {
		return "", errBadOutput
	}
	return *m.Content, nil
}

func (p *Provider) anthropicTools(ctx context.Context, cfg ProviderConfig, messages []ChatMessage, tools []ToolSpec) (ChatMessage, error) {
	data, err := p.anthropicCall(ctx, cfg, anthropicRequest(cfg.Model, messages, tools))
	if err != nil {
		return ChatMessage{}, err
	}
	return anthropicReply(data)
}
