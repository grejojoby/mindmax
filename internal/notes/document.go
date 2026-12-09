package notes

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

func validUUID(s string) bool {
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return false
	}
	_, err := hex.DecodeString(strings.ReplaceAll(s, "-", ""))
	return err == nil
}
func strictJSON(b []byte, dst any) error {
	if !utf8.Valid(b) {
		return errors.New("invalid UTF-8")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("expected one JSON value")
	}
	return nil
}

type documentNode struct {
	Type    string                     `json:"type"`
	Attrs   map[string]json.RawMessage `json:"attrs,omitempty"`
	Content []documentNode             `json:"content,omitempty"`
	Text    *string                    `json:"text,omitempty"`
	Marks   []documentMark             `json:"marks,omitempty"`
}
type documentMark struct {
	Type  string                     `json:"type"`
	Attrs map[string]json.RawMessage `json:"attrs,omitempty"`
}

// Schema versions: 1 is the original node set. 2 adds table nodes and meetingBlock.
// 3 adds the optional taskItem owner and due attributes (a null or absent value does
// not need version 3).
// 4 adds the toggle block (its first paragraph is the title; the rest folds away).
// 5 adds the callout block (a kind plus paragraphs and lists) and the decision block
// (a kind, optional condition, replaces and date, with inline text).
// 6 adds heading levels 4-6 and the markdownSource block: Markdown a note cannot represent, kept as
// plain text with no marks and written back verbatim (files contract, sections 9 and 11).
// A document's version is derived from its content and must be stated exactly, so a
// client that only knows version 1 refuses to open (and therefore cannot rewrite
// without) tables or meeting blocks, instead of silently dropping them.
const (
	maxNodes         = 200000
	maxTableColumns  = 8
	maxTableRows     = 5000
	maxTablesPerNote = 20
	// MaxContentBytes bounds one saved note document request.
	MaxContentBytes = 4 << 20
)

// ValidateDocument reports the schema version a valid note document requires, or an error.
// Importers use it so that converted content is accepted by the same rules as saved notes.
func ValidateDocument(raw json.RawMessage) (int, error) { return documentSchema(raw) }

func validateDocument(raw json.RawMessage) error {
	_, err := documentSchema(raw)
	return err
}

// documentSchema validates a document and returns the schema version it requires.
func documentSchema(raw json.RawMessage) (int, error) {
	var root documentNode
	if err := strictJSON(raw, &root); err != nil {
		return 0, err
	}
	ids := map[string]bool{}
	nodes, text, tables := 0, 0, 0
	version := 1
	var walk func(documentNode, int, string) bool
	walk = func(n documentNode, depth int, parent string) bool {
		if n.Type != "text" && n.Text != nil {
			return false
		}
		nodes++
		if depth > 32 || nodes > maxNodes {
			return false
		}
		inline := n.Type == "text" || n.Type == "hardBreak"
		switch parent {
		case "":
			if n.Type != "doc" {
				return false
			}
		case "doc", "blockquote", "listItem", "taskItem", "toggle":
			if inline || n.Type == "doc" || n.Type == "listItem" || n.Type == "taskItem" {
				return false
			}
			// A callout sits only at the top level or inside a toggle.
			if n.Type == "callout" && parent != "doc" && parent != "toggle" {
				return false
			}
		case "callout":
			if n.Type != "paragraph" && n.Type != "bulletList" && n.Type != "orderedList" && n.Type != "taskList" {
				return false
			}
		case "paragraph", "heading", "decision":
			if !inline {
				return false
			}
		case "codeBlock", "markdownSource":
			if n.Type != "text" || len(n.Marks) > 0 {
				return false
			}
		case "table":
			if n.Type != "tableRow" {
				return false
			}
		case "tableRow":
			if n.Type != "tableHeader" && n.Type != "tableCell" {
				return false
			}
		case "tableHeader", "tableCell":
			if n.Type != "paragraph" {
				return false
			}
		case "bulletList", "orderedList":
			if n.Type != "listItem" {
				return false
			}
		case "taskList":
			if n.Type != "taskItem" {
				return false
			}
		default:
			return false
		}
		allowed := map[string]bool{}
		switch n.Type {
		case "doc":
			if len(n.Attrs) != 0 || len(n.Content) == 0 {
				return false
			}
		case "text":
			if n.Text == nil || *n.Text == "" || strings.ContainsRune(*n.Text, 0) || len(n.Content) > 0 || len(n.Attrs) > 0 {
				return false
			}
			text += utf8.RuneCountInString(*n.Text)
			if text > 200000 {
				return false
			}
		case "hardBreak":
			if len(n.Attrs) > 0 || len(n.Content) > 0 || n.Text != nil {
				return false
			}
		case "paragraph", "heading", "blockquote", "listItem", "bulletList", "orderedList", "codeBlock", "horizontalRule", "taskList", "taskItem", "toggle", "callout", "decision", "markdownSource":
			allowed["id"] = true
			var id string
			if json.Unmarshal(n.Attrs["id"], &id) != nil || !validUUID(id) || ids[strings.ToLower(id)] {
				return false
			}
			ids[strings.ToLower(id)] = true
			if n.Text != nil {
				return false
			}
			switch n.Type {
			case "heading":
				allowed["level"] = true
				var level int
				if json.Unmarshal(n.Attrs["level"], &level) != nil || level < 1 || level > 6 {
					return false
				}
				if level > 3 {
					version = max(version, 6)
				}
			case "orderedList":
				allowed["start"] = true
				if v, ok := n.Attrs["start"]; ok {
					var start int
					if json.Unmarshal(v, &start) != nil || start < 1 || start > 2147483647 {
						return false
					}
				}
				allowed["type"] = true
				if v, ok := n.Attrs["type"]; ok && string(v) != "null" {
					return false
				}
			case "codeBlock":
				allowed["language"] = true
				if v, ok := n.Attrs["language"]; ok && string(v) != "null" {
					var language string
					if json.Unmarshal(v, &language) != nil || len(language) > 100 || strings.ContainsFunc(language, unicode.IsControl) {
						return false
					}
				}
			case "markdownSource":
				version = max(version, 6)
			case "callout":
				allowed["kind"] = true
				var kind string
				if json.Unmarshal(n.Attrs["kind"], &kind) != nil || (kind != "note" && kind != "tip" && kind != "warning" && kind != "risk") {
					return false
				}
				if len(n.Content) == 0 || n.Content[0].Type != "paragraph" {
					return false
				}
				version = max(version, 5)
			case "decision":
				allowed["kind"], allowed["condition"], allowed["replaces"], allowed["date"] = true, true, true, true
				var kind string
				if json.Unmarshal(n.Attrs["kind"], &kind) != nil || (kind != "decision" && kind != "conditional" && kind != "rejected" && kind != "proposal" && kind != "open") {
					return false
				}
				if v, ok := n.Attrs["condition"]; ok && string(v) != "null" {
					var condition string
					if json.Unmarshal(v, &condition) != nil || !validDecisionText(condition, 1) {
						return false
					}
				}
				if v, ok := n.Attrs["replaces"]; ok && string(v) != "null" {
					var replaces string
					if json.Unmarshal(v, &replaces) != nil || !validDecisionText(replaces, 0) {
						return false
					}
				}
				if v, ok := n.Attrs["date"]; ok && string(v) != "null" {
					var date string
					if json.Unmarshal(v, &date) != nil || !validTaskDue(date) {
						return false
					}
				}
				version = max(version, 5)
			case "taskItem":
				allowed["checked"] = true
				var checked bool
				if v, ok := n.Attrs["checked"]; !ok || string(v) == "null" || json.Unmarshal(v, &checked) != nil {
					return false
				}
				allowed["owner"], allowed["due"] = true, true
				if v, ok := n.Attrs["owner"]; ok && string(v) != "null" {
					var owner string
					if json.Unmarshal(v, &owner) != nil || !validTaskOwner(owner) {
						return false
					}
					version = max(version, 3)
				}
				if v, ok := n.Attrs["due"]; ok && string(v) != "null" {
					var due string
					if json.Unmarshal(v, &due) != nil || !validTaskDue(due) {
						return false
					}
					version = max(version, 3)
				}
			}
			if n.Type == "horizontalRule" && len(n.Content) > 0 {
				return false
			}
			if (n.Type == "bulletList" || n.Type == "orderedList" || n.Type == "taskList" || n.Type == "blockquote" || n.Type == "listItem" || n.Type == "taskItem") && len(n.Content) == 0 {
				return false
			}
			if (n.Type == "listItem" || n.Type == "taskItem") && n.Content[0].Type != "paragraph" {
				return false
			}
			// A toggle (schema version 4): its first paragraph is the always-visible title, the rest folds away.
			if n.Type == "toggle" {
				if len(n.Content) == 0 || n.Content[0].Type != "paragraph" {
					return false
				}
				version = max(version, 4)
			}
		case "table", "tableRow":
			if n.Text != nil || len(n.Attrs) > 0 || len(n.Content) == 0 {
				return false
			}
			version = max(version, 2)
			if n.Type == "table" {
				tables++
				if tables > maxTablesPerNote || len(n.Content) > maxTableRows {
					return false
				}
				for _, row := range n.Content {
					width := 0
					for _, cell := range row.Content {
						span := 1
						if v, ok := cell.Attrs["colspan"]; ok {
							_ = json.Unmarshal(v, &span)
						}
						width += span
					}
					if width > maxTableColumns {
						return false
					}
				}
			}
		case "tableCell", "tableHeader":
			version = max(version, 2)
			if n.Text != nil || len(n.Content) == 0 {
				return false
			}
			allowed["colspan"], allowed["rowspan"], allowed["colwidth"] = true, true, true
			for _, name := range []string{"colspan", "rowspan"} {
				if v, ok := n.Attrs[name]; ok {
					var span int
					if json.Unmarshal(v, &span) != nil || span < 1 || span > 8 {
						return false
					}
				}
			}
			if v, ok := n.Attrs["colwidth"]; ok && string(v) != "null" {
				var widths []int
				if json.Unmarshal(v, &widths) != nil || len(widths) == 0 || len(widths) > maxTableColumns {
					return false
				}
				for _, w := range widths {
					if w < 1 || w > 10000 {
						return false
					}
				}
			}
		case "meetingBlock":
			version = max(version, 2)
			allowed["meetingId"] = true
			if n.Text != nil || len(n.Content) > 0 {
				return false
			}
			if v, ok := n.Attrs["meetingId"]; ok && string(v) != "null" {
				var id string
				if json.Unmarshal(v, &id) != nil || !validUUID(id) {
					return false
				}
			}
		default:
			return false
		}
		for k := range n.Attrs {
			if !allowed[k] {
				return false
			}
		}
		if n.Type != "text" && len(n.Marks) > 0 {
			return false
		}
		seen := map[string]bool{}
		for _, m := range n.Marks {
			if seen[m.Type] {
				return false
			}
			seen[m.Type] = true
			switch m.Type {
			case "bold", "italic", "strike", "code", "underline":
				if len(m.Attrs) > 0 {
					return false
				}
			case "link":
				var href string
				if json.Unmarshal(m.Attrs["href"], &href) != nil || !safeLink(href) {
					return false
				}
				for k, v := range m.Attrs {
					var value string
					if string(v) == "null" && (k == "target" || k == "rel" || k == "class") {
						continue
					}
					if json.Unmarshal(v, &value) != nil {
						return false
					}
					switch k {
					case "href":
					case "target":
						if value != "_blank" && value != "_self" {
							return false
						}
					case "rel":
						for _, part := range strings.Fields(value) {
							if part != "noopener" && part != "noreferrer" && part != "nofollow" {
								return false
							}
						}
					case "class":
						if value != "" {
							return false
						}
					default:
						return false
					}
				}
			default:
				return false
			}
		}
		for _, child := range n.Content {
			if !walk(child, depth+1, n.Type) {
				return false
			}
		}
		return true
	}
	if !walk(root, 1, "") {
		return 0, errors.New("unsupported or invalid document")
	}
	return version, nil
}

// validTaskOwner accepts a non-empty, already trimmed name of at most 100 characters
// without control characters.
// ValidTaskOwner and ValidTaskDue let server features that write task items (meeting minutes)
// decide whether a value fits the schema before writing it.
func ValidTaskOwner(s string) bool { return validTaskOwner(s) }
func ValidTaskDue(s string) bool   { return validTaskDue(s) }

func validTaskOwner(s string) bool {
	return s != "" && strings.TrimSpace(s) == s && utf8.ValidString(s) && utf8.RuneCountInString(s) <= 100 && !strings.ContainsFunc(s, unicode.IsControl)
}

// validDecisionText accepts text of min to 500 characters without control characters.
func validDecisionText(s string, min int) bool {
	n := utf8.RuneCountInString(s)
	return utf8.ValidString(s) && n >= min && n <= 500 && !strings.ContainsFunc(s, unicode.IsControl)
}

// validTaskDue accepts only a real calendar date written YYYY-MM-DD.
func validTaskDue(s string) bool {
	if len(s) != 10 {
		return false
	}
	d, err := time.Parse("2006-01-02", s)
	return err == nil && d.Format("2006-01-02") == s
}

func safeLink(s string) bool {
	if s == "" || len(s) > 4096 || strings.TrimSpace(s) != s || strings.ContainsAny(s, "\\") || strings.ContainsFunc(s, unicode.IsControl) {
		return false
	}
	u, err := url.Parse(s)
	if err != nil || u.User != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "https", "http":
		return u.Host != ""
	case "mailto", "tel":
		return u.Opaque != ""
	case "":
		return u.Host == "" && !strings.HasPrefix(s, "//")
	default:
		return false
	}
}
