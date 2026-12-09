// Package agents runs bounded agent loops whose only effect is a proposal that a person reviews and applies
// (P5.1, P5.2, P5.7; docs/decisions/0007-agent-proposals.md, docs/agents-contract.md).
package agents

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/meetings"
	"github.com/grejojoby/mindmax/internal/notes"
	"github.com/grejojoby/mindmax/internal/search"
)

// Limits bound one run (P5.7).
type Limits struct {
	ModelCalls, ToolCalls, Reads, Operations int
	CallTimeout, RunTimeout                  time.Duration
}

// DefaultLimits are the decision 0007 bounds.
var DefaultLimits = Limits{ModelCalls: 8, ToolCalls: 24, Reads: 12, Operations: 20, CallTimeout: 90 * time.Second, RunTimeout: 5 * time.Minute}

const (
	proposalLifetime = 7 * 24 * time.Hour
	undoWindow       = 7 * 24 * time.Hour
	maxReadChars     = 20_000
	maxRequestChars  = 2000
)

// Handler serves /api/v1/agents and runs agents in the background.
type Handler struct {
	Pool   *database.DB
	Config func(ctx context.Context, workspace string) (meetings.ProviderConfig, error)
	Chat   func(ctx context.Context, cfg meetings.ProviderConfig, messages []meetings.ChatMessage, tools []meetings.ToolSpec) (meetings.ChatMessage, error)
	Search func(ctx context.Context, p identity.Principal, q string, limit int) ([]search.Result, error)
	Limits Limits
	// Background is the server's lifetime; runs stop when it ends. Nil uses context.Background (tests).
	Background context.Context

	mu      sync.Mutex
	cancels map[string]context.CancelFunc
	wg      sync.WaitGroup
}

// Operation is one proposed change. Base fields record what the change was made against; Before/After are the note's
// lines for review. Decision and ResultNoteID are filled when the proposal is applied.
type Operation struct {
	ID              string          `json:"id"`
	Kind            string          `json:"kind"` // create, edit or move
	NoteID          string          `json:"noteId,omitempty"`
	Title           string          `json:"title"`
	ParentID        *string         `json:"parentId"`
	ParentTitle     string          `json:"parentTitle,omitempty"`
	BaseRevision    int64           `json:"baseRevision,omitempty"`
	BaseParentID    *string         `json:"baseParentId,omitempty"`
	BaseParentTitle string          `json:"baseParentTitle,omitempty"`
	Content         json.RawMessage `json:"content,omitempty"`
	Before          []string        `json:"before,omitempty"`
	After           []string        `json:"after,omitempty"`
	SharingLost     []string        `json:"sharingLost,omitempty"`
	SharingGained   []string        `json:"sharingGained,omitempty"`
	Decision        string          `json:"decision,omitempty"` // accepted or rejected, once applied
	ResultNoteID    string          `json:"resultNoteId,omitempty"`
}

// Proposal is what the person reviews.
type Proposal struct {
	ID         string      `json:"id"`
	Request    string      `json:"request"`
	Summary    string      `json:"summary"`
	Operations []Operation `json:"operations"`
	State      string      `json:"state"` // pending, applied, undone, discarded; expired is derived
	CreatedAt  time.Time   `json:"createdAt"`
	ExpiresAt  time.Time   `json:"expiresAt"`
	AppliedAt  *time.Time  `json:"appliedAt"`
	CanUndo    bool        `json:"canUndo"`
}

// Step is one line of a run's log: a tool name, a short safe detail and a result, never note contents.
type Step struct {
	Tool   string `json:"tool"`
	Detail string `json:"detail,omitempty"`
	NoteID string `json:"noteId,omitempty"`
	Result string `json:"result"`
}

// Run is one agent run as the client sees it.
type Run struct {
	ID            string     `json:"id"`
	Request       string     `json:"request"`
	ContextNoteID *string    `json:"contextNoteId"`
	State         string     `json:"state"` // running, done, failed, cancelled
	Steps         []Step     `json:"steps"`
	ModelCalls    int        `json:"modelCalls"`
	ToolCalls     int        `json:"toolCalls"`
	ErrorCode     string     `json:"errorCode,omitempty"`
	ErrorMessage  string     `json:"errorMessage,omitempty"`
	ProposalID    *string    `json:"proposalId"`
	CreatedAt     time.Time  `json:"createdAt"`
	FinishedAt    *time.Time `json:"finishedAt"`
}

func (h *Handler) limits() Limits {
	if h.Limits.ModelCalls == 0 {
		return DefaultLimits
	}
	return h.Limits
}

// ---- Document helpers ----

type node struct {
	Type    string                     `json:"type"`
	Attrs   map[string]json.RawMessage `json:"attrs,omitempty"`
	Content []node                     `json:"content,omitempty"`
	Text    string                     `json:"text,omitempty"`
	Marks   json.RawMessage            `json:"marks,omitempty"`
}

// lines returns one line per text block (paragraphs, headings, list and task items, table cells, code), in order.
func lines(content json.RawMessage) []string {
	var doc node
	if json.Unmarshal(content, &doc) != nil {
		return nil
	}
	var out []string
	var walk func(n node)
	walk = func(n node) {
		switch n.Type {
		case "paragraph", "heading", "codeBlock":
			var b strings.Builder
			var inline func(c node)
			inline = func(c node) {
				if c.Type == "text" {
					b.WriteString(c.Text)
				} else if c.Type == "hardBreak" {
					b.WriteString(" ")
				}
				for _, k := range c.Content {
					inline(k)
				}
			}
			for _, c := range n.Content {
				inline(c)
			}
			if t := strings.TrimSpace(b.String()); t != "" {
				out = append(out, t)
			}
		case "meetingBlock":
			out = append(out, "[meeting]")
		default:
			for _, c := range n.Content {
				walk(c)
			}
		}
	}
	walk(doc)
	return out
}

func paragraph(text string) map[string]any {
	p := map[string]any{"type": "paragraph", "attrs": map[string]any{"id": notes.NewID()}}
	if text != "" {
		p["content"] = []any{map[string]any{"type": "text", "text": text}}
	}
	return p
}

// newDocument builds a document of plain paragraphs (always at least one).
func newDocument(paragraphs []string) json.RawMessage {
	content := []any{}
	for _, t := range paragraphs {
		if t = strings.TrimSpace(t); t != "" {
			content = append(content, paragraph(t))
		}
	}
	if len(content) == 0 {
		content = append(content, paragraph(""))
	}
	raw, _ := json.Marshal(map[string]any{"type": "doc", "content": content})
	return raw
}
