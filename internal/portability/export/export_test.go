package export

import (
	"encoding/json"
	"strings"
	"testing"
)

func parse(t *testing.T, s string) node {
	t.Helper()
	var n node
	if err := json.Unmarshal([]byte(s), &n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestMarkdownBlocks(t *testing.T) {
	doc := parse(t, `{"type":"doc","content":[
	 {"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Plan"}]},
	 {"type":"orderedList","attrs":{"start":3},"content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"a"}]}]}]},
	 {"type":"blockquote","content":[{"type":"paragraph","content":[{"type":"text","text":"q"}]}]},
	 {"type":"codeBlock","attrs":{"language":"go"},"content":[{"type":"text","text":"x := 1\n"}]},
	 {"type":"table","content":[
	  {"type":"tableRow","content":[{"type":"tableHeader","content":[{"type":"paragraph","content":[{"type":"text","text":"A"}]}]},{"type":"tableHeader","content":[{"type":"paragraph","content":[{"type":"text","text":"B"}]}]}]},
	  {"type":"tableRow","content":[{"type":"tableCell","content":[{"type":"paragraph","content":[{"type":"text","text":"1"}]}]},{"type":"tableCell","content":[{"type":"paragraph","content":[{"type":"text","text":"2"}]}]}]}]},
	 {"type":"horizontalRule"}]}`)
	got := Markdown(doc, nil, nil)
	want := "## Plan\n\n3. a\n\n> q\n\n```go\nx := 1\n```\n\n| A | B |\n| --- | --- |\n| 1 | 2 |\n\n---"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestMarkdownMarksAndLinks(t *testing.T) {
	doc := parse(t, `{"type":"doc","content":[{"type":"paragraph","content":[
	 {"type":"text","text":"a*b "},
	 {"type":"text","text":"strong","marks":[{"type":"bold"}]},
	 {"type":"text","text":" ","marks":[]},
	 {"type":"text","text":"site","marks":[{"type":"link","attrs":{"href":"https://x.test/a b"}}]},
	 {"type":"text","text":" ","marks":[]},
	 {"type":"text","text":"note","marks":[{"type":"link","attrs":{"href":"#note=11111111-1111-4111-8111-111111111111"}}]},
	 {"type":"text","text":" gone","marks":[{"type":"link","attrs":{"href":"#note=22222222-2222-4222-8222-222222222222"}}]}]}]}`)
	link := func(id string) string {
		if id == "11111111-1111-4111-8111-111111111111" {
			return "../Other.md"
		}
		return ""
	}
	got := Markdown(doc, link, nil)
	want := `a\*b **strong** [site](<https://x.test/a%20b>) [note](<../Other.md>) gone`
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestPathsAndNames(t *testing.T) {
	if got := rel("Projects/", "Other/B.md"); got != "../Other/B.md" {
		t.Fatalf("rel %q", got)
	}
	if got := rel("", "A B.md"); got != "A%20B.md" {
		t.Fatalf("rel %q", got)
	}
	if got := rel("A/B/", "A/C.md"); got != "../C.md" {
		t.Fatalf("rel %q", got)
	}
	if cleanName(`  a/b:c?.. `) != "a b c" || cleanName("") != "Untitled" || len([]rune(cleanName(strings.Repeat("x", 500)))) != maxName {
		t.Fatalf("cleanName")
	}
	used := map[string]bool{}
	if uniqueName(used, "Note") != "Note" || uniqueName(used, "note") != "note (2)" {
		t.Fatalf("uniqueName must ignore case")
	}
}
