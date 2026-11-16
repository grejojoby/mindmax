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
