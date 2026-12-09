package notes

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestDocumentValidation(t *testing.T) {
	valid := `{"type":"doc","content":[{"type":"paragraph","attrs":{"id":"11111111-1111-4111-8111-111111111111"},"content":[{"type":"text","text":"Hello हिन्दी","marks":[{"type":"bold"}]}]}]}`
	for _, tc := range []struct {
		name, body string
		ok         bool
	}{
		{"valid", valid, true}, {"unknown field", strings.Replace(valid, `"type":"doc"`, `"type":"doc","secret":1`, 1), false},
		{"missing ID", strings.Replace(valid, `"id":"11111111-1111-4111-8111-111111111111"`, `"other":1`, 1), false},
		{"unsafe link", strings.Replace(valid, `{"type":"bold"}`, `{"type":"link","attrs":{"href":"javascript:alert(1)"}}`, 1), false},
		{"wrong nesting", `{"type":"doc","content":[{"type":"text","text":"bad"}]}`, false},
		{"empty", `{"type":"doc","content":[]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateDocument(json.RawMessage(tc.body)); (err == nil) != tc.ok {
				t.Fatalf("validation %v", err)
			}
		})
	}
}

func TestDocumentLimitsAndAttributes(t *testing.T) {
	paragraph := func(id, content string) string {
		return `{"type":"paragraph","attrs":{"id":"` + id + `"},"content":` + content + `}`
	}
	id := "11111111-1111-4111-8111-111111111111"
	p := paragraph(id, `[]`)
	for _, body := range []string{
		`{"type":"doc","text":"unexpected","content":[` + p + `]}`,
		`{"type":"doc","content":[` + paragraph(id, `[{"type":"text","text":"before\u0000after"}]`) + `]}`,
		`{"type":"doc","content":[` + p + `,` + p + `]}`,
		`{"type":"doc","content":[` + strings.Replace(p, `"id":`, `"onclick":"bad","id":`, 1) + `]}`,
		`{"type":"doc","content":[` + paragraph(id, `[{"type":"text","text":"`+strings.Repeat("ह", 200001)+`"}]`) + `]}`,
	} {
		if validateDocument(json.RawMessage(body)) == nil {
			t.Fatal("accepted invalid document")
		}
	}
	node := p
	for i := 0; i < 33; i++ {
		node = `{"type":"blockquote","attrs":{"id":"` + fmt.Sprintf("22222222-2222-4222-8222-%012d", i) + `"},"content":[` + node + `]}`
	}
	if validateDocument(json.RawMessage(`{"type":"doc","content":[`+node+`]}`)) == nil {
		t.Fatal("accepted excessive depth")
	}
	for _, link := range []string{"javascript:alert(1)", "data:text/html,x", "//evil.example", "\\evil.example", " https://example.com", "https://user:pass@example.com"} {
		if safeLink(link) {
			t.Errorf("accepted unsafe link %q", link)
		}
	}
	for _, link := range []string{"https://example.com/path", "http://localhost/x", "mailto:user@example.com", "tel:+123", "/notes/test", "../relative", "#anchor"} {
		if !safeLink(link) {
			t.Errorf("rejected safe link %q", link)
		}
	}
}

// Toggle blocks (schema version 4): the first child is the title paragraph; any blocks may follow.
func TestToggleBlock(t *testing.T) {
	p := func(n int) string {
		return fmt.Sprintf(`{"type":"paragraph","attrs":{"id":"00000000-0000-4000-8000-%012d"}}`, n)
	}
	toggle := func(n int, kids ...string) string {
		return fmt.Sprintf(`{"type":"toggle","attrs":{"id":"00000000-0000-4000-8000-%012d"},"content":[%s]}`, n, strings.Join(kids, ","))
	}
	ok := `{"type":"doc","content":[` + toggle(1, p(2), `{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableCell","content":[`+p(3)+`]}]}]}`, toggle(4, p(5))) + `]}`
	if v, err := documentSchema(json.RawMessage(ok)); err != nil || v != 4 {
		t.Fatalf("toggle with a table and a nested toggle: %d %v", v, err)
	}
	for name, doc := range map[string]string{
		"empty":           `{"type":"doc","content":[` + toggle(1) + `]}`,
		"title not first": `{"type":"doc","content":[` + toggle(1, `{"type":"horizontalRule","attrs":{"id":"00000000-0000-4000-8000-000000000009"}}`, p(2)) + `]}`,
		"inline child":    `{"type":"doc","content":[` + toggle(1, `{"type":"text","text":"x"}`) + `]}`,
		"no id":           `{"type":"doc","content":[{"type":"toggle","content":[` + p(2) + `]}]}`,
	} {
		if _, err := documentSchema(json.RawMessage(doc)); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
}

// Schema version 6 (files contract section 11): heading levels 4-6 and the markdownSource block.
func TestSchemaVersion6(t *testing.T) {
	id := func(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }
	heading := func(level int) string {
		return fmt.Sprintf(`{"type":"doc","content":[{"type":"heading","attrs":{"id":"%s","level":%d},"content":[{"type":"text","text":"H"}]}]}`, id(1), level)
	}
	for level, want := range map[int]int{1: 1, 3: 1, 4: 6, 6: 6} {
		if v, err := documentSchema(json.RawMessage(heading(level))); err != nil || v != want {
			t.Errorf("heading level %d: version %d, %v; want %d", level, v, err, want)
		}
	}
	for _, level := range []int{0, 7} {
		if _, err := documentSchema(json.RawMessage(heading(level))); err == nil {
			t.Errorf("accepted heading level %d", level)
		}
	}
	source := func(n int, inner string) string {
		return fmt.Sprintf(`{"type":"markdownSource","attrs":{"id":"%s"},"content":[%s]}`, id(n), inner)
	}
	text := `{"type":"text","text":"[^1]: <div>kept</div>"}`
	para := func(n int) string { return fmt.Sprintf(`{"type":"paragraph","attrs":{"id":"%s"}}`, id(n)) }
	valid := map[string]string{
		"top level":   `{"type":"doc","content":[` + source(1, text) + `]}`,
		"empty":       `{"type":"doc","content":[` + source(1, ``) + `]}`,
		"in a toggle": `{"type":"doc","content":[{"type":"toggle","attrs":{"id":"` + id(2) + `"},"content":[` + para(3) + `,` + source(1, text) + `]}]}`,
		"in a list":   `{"type":"doc","content":[{"type":"bulletList","attrs":{"id":"` + id(2) + `"},"content":[{"type":"listItem","attrs":{"id":"` + id(3) + `"},"content":[` + para(4) + `,` + source(1, text) + `]}]}]}`,
		"in a quote":  `{"type":"doc","content":[{"type":"blockquote","attrs":{"id":"` + id(2) + `"},"content":[` + source(1, text) + `]}]}`,
	}
	for name, doc := range valid {
		if v, err := documentSchema(json.RawMessage(doc)); err != nil || v != 6 {
			t.Errorf("%s: version %d, %v; want 6", name, v, err)
		}
	}
	invalid := map[string]string{
		"marked text":    `{"type":"doc","content":[` + source(1, `{"type":"text","text":"x","marks":[{"type":"bold"}]}`) + `]}`,
		"hard break":     `{"type":"doc","content":[` + source(1, `{"type":"hardBreak"}`) + `]}`,
		"block child":    `{"type":"doc","content":[` + source(1, para(2)) + `]}`,
		"no id":          `{"type":"doc","content":[{"type":"markdownSource","content":[` + text + `]}]}`,
		"extra attr":     `{"type":"doc","content":[{"type":"markdownSource","attrs":{"id":"` + id(1) + `","language":"md"}}]}`,
		"in a callout":   `{"type":"doc","content":[{"type":"callout","attrs":{"id":"` + id(2) + `","kind":"note"},"content":[` + para(3) + `,` + source(1, text) + `]}]}`,
		"in a paragraph": `{"type":"doc","content":[{"type":"paragraph","attrs":{"id":"` + id(2) + `"},"content":[` + source(1, text) + `]}]}`,
	}
	for name, doc := range invalid {
		if _, err := documentSchema(json.RawMessage(doc)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
