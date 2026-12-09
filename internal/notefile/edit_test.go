package notefile

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/grejojoby/mindmax/internal/notes"
)

// editFirstText changes the text of the first text node inside top-level block idx.
func editBlock(t *testing.T, f *File, idx int, newText string) json.RawMessage {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(f.Doc, &doc); err != nil {
		t.Fatal(err)
	}
	var find func(n map[string]any) bool
	find = func(n map[string]any) bool {
		if _, ok := n["text"]; ok {
			n["text"] = newText
			return true
		}
		cs, _ := n["content"].([]any)
		for _, c := range cs {
			if find(c.(map[string]any)) {
				return true
			}
		}
		return false
	}
	blk := doc["content"].([]any)[idx].(map[string]any)
	if !find(blk) {
		t.Fatalf("block %d has no text", idx)
	}
	b, _ := json.Marshal(doc)
	return b
}

func TestEditChangesOnlyOneBlock(t *testing.T) {
	src := "---\ntags: [a]\nmindmax-id: 3f0c1d1e-8a54-4c1b-9d2e-6b7a0c9e4f21\n---\n\n# Title\n\n*  odd   spacing   *x*\n\n\n\n* star bullet\n* two\n\n__old bold__ para\n\nlast one\n"
	f, err := Read([]byte(src), "T", Options{NewID: counterID()})
	if err != nil {
		t.Fatal(err)
	}
	for idx, u := range f.units {
		doc := editBlock(t, f, idx, "CHANGED")
		out, err := f.Write(f.Meta, doc, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := notes.ValidateDocument(doc); err != nil {
			t.Fatal(err)
		}
		before, after := f.body[:u.start], f.body[u.end:]
		got := string(out)
		pre := f.fm.raw + before
		if !strings.HasPrefix(got, pre) || !strings.HasSuffix(got, after) {
			t.Errorf("block %d: neighbours changed:\n%q", idx, got)
		}
		mid := got[len(pre) : len(got)-len(after)]
		if !strings.Contains(mid, "CHANGED") {
			t.Errorf("block %d: edit missing: %q", idx, mid)
		}
	}
}

func TestEditMetaOnlyKeepsBody(t *testing.T) {
	src := "---\ntags: [a]\n---\n\n* x\n"
	f, _ := Read([]byte(src), "T", Options{NewID: counterID()})
	m := f.Meta
	m.ID = "3f0c1d1e-8a54-4c1b-9d2e-6b7a0c9e4f21"
	out, err := f.Write(m, f.Doc, Options{})
	want := "---\ntags: [a]\nmindmax-id: 3f0c1d1e-8a54-4c1b-9d2e-6b7a0c9e4f21\n---\n\n* x\n"
	if err != nil || string(out) != want {
		t.Fatalf("%v %q", err, out)
	}
}

func TestEscapeRoundTrip(t *testing.T) {
	strs := []string{"*a*", "# x", "1. x", "[x](y)", "`", "\\", "<u>", "~~", "a|b", "> q", "- x", "+ x", "a_b_c", "_a_", "**a**", "[a]", "![a](b)", "&amp;", "<b>x</b>", "1) x", "---", "=", "$$", "%%x%%", "a\\*", "\\\\", "x  y", "trailing\\"}
	for _, s := range strs {
		for _, cell := range []bool{false, true} {
			para := &node{Type: "paragraph", Content: []*node{{Type: "text", Text: &s}}}
			var doc *node
			if cell {
				doc = &node{Type: "doc", Content: []*node{{Type: "table", Content: []*node{
					{Type: "tableRow", Content: []*node{{Type: "tableHeader", Content: []*node{para}}}}}}}}
			} else {
				doc = &node{Type: "doc", Content: []*node{para}}
			}
			assignIDs(doc, counterID())
			raw := marshal(doc)
			md, err := Write(Meta{}, raw, Options{})
			if err != nil {
				t.Fatal(err)
			}
			f, err := Read(md, "T", Options{NewID: counterID()})
			if err != nil {
				t.Fatal(err)
			}
			var back node
			_ = json.Unmarshal(f.Doc, &back)
			var got strings.Builder
			var walk func(n *node)
			walk = func(n *node) {
				if n.Text != nil {
					got.WriteString(*n.Text)
				}
				for _, c := range n.Content {
					walk(c)
				}
			}
			walk(&back)
			if got.String() != s || f.ReadOnly || len(back.Content) != 1 {
				t.Errorf("cell=%v %q -> %q -> %q (%s)", cell, s, md, got.String(), back.Content[0].Type)
			}
		}
	}
}

func TestColspanKeepsColumns(t *testing.T) {
	doc := `{"type":"doc","content":[{"type":"table","content":[` +
		`{"type":"tableRow","content":[{"type":"tableHeader","attrs":{"colspan":2},"content":[{"type":"paragraph","content":[{"type":"text","text":"a"}]}]},{"type":"tableHeader","content":[{"type":"paragraph","content":[{"type":"text","text":"b"}]}]}]},` +
		`{"type":"tableRow","content":[{"type":"tableCell","content":[{"type":"paragraph","content":[{"type":"text","text":"1"}]}]},{"type":"tableCell","content":[{"type":"paragraph","content":[{"type":"text","text":"2"}]}]},{"type":"tableCell","content":[{"type":"paragraph","content":[{"type":"text","text":"3"}]}]}]}]}]}`
	out, err := Write(Meta{}, json.RawMessage(doc), Options{})
	want := "| a |  | b |\n| --- | --- | --- |\n| 1 | 2 | 3 |\n"
	if err != nil || string(out) != want {
		t.Fatalf("%v %q", err, out)
	}
}
