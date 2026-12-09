package markdown

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/grejojoby/mindmax/internal/notes"
)

type fakeResolver struct {
	notes  map[string]string // target or wiki name -> note id
	assets map[string]string
}

func (f fakeResolver) Note(t string, _ bool) (string, bool) { id, ok := f.notes[t]; return id, ok }
func (f fakeResolver) Asset(t string) (string, bool)        { k, ok := f.assets[t]; return k, ok }

func counter() func() string {
	n := 0
	return func() string { n++; return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }
}

func convert(t *testing.T, src string, r Resolver) *Result {
	t.Helper()
	res, err := Convert([]byte(src), Options{FileName: "Note.md", Resolver: r, NewID: counter()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := notes.ValidateDocument(res.Doc); err != nil {
		t.Fatalf("output must satisfy the server validator: %v\n%s", err, res.Doc)
	}
	return res
}

func has(t *testing.T, res *Result, want string) {
	t.Helper()
	if !strings.Contains(string(res.Doc), want) {
		t.Fatalf("missing %q in %s", want, res.Doc)
	}
}

func kinds(res *Result) map[string]bool {
	m := map[string]bool{}
	for _, w := range res.Warnings {
		m[w.Kind] = true
	}
	return m
}

func TestStructureTitleAndMarks(t *testing.T) {
	res := convert(t, "# Plan\n\nSome **bold**, *italic*, ~~gone~~ and `code` with a [site](https://example.com/a).\n\n## Next\n\n> quoted\n\n---\n\n```go\nfmt.Println(1)\n```\n", nil)
	if res.Title != "Plan" || strings.Contains(string(res.Doc), `"Plan"`) && strings.Contains(string(res.Doc), `"level":1`) {
		t.Fatalf("the leading H1 becomes the title and is not repeated: %q", res.Title)
	}
	for _, w := range []string{`"type":"bold"`, `"type":"italic"`, `"type":"strike"`, `"type":"code"`, `"href":"https://example.com/a"`, `"type":"blockquote"`, `"type":"horizontalRule"`, `"language":"go"`, `"level":2`} {
		has(t, res, w)
	}
	if res.Version != 1 {
		t.Fatalf("no tables: schema version %d", res.Version)
	}
}

func TestTitleFromFrontMatterAndPreservedMetadata(t *testing.T) {
	res := convert(t, "---\ntitle: \"My page\"\ntags: [a, b]\nauthor: Me\n---\nBody text\n", nil)
	if res.Title != "My page" {
		t.Fatalf("title %q", res.Title)
	}
	has(t, res, "Imported front matter")
	has(t, res, "tags: [a, b]")
	if strings.Contains(string(res.Doc), "title:") {
		t.Fatal("the recognized title line is not duplicated")
	}
	if !kinds(res)["front-matter"] {
		t.Fatal("front matter preservation must be reported")
	}
	// Only a title: nothing left to preserve.
	only := convert(t, "---\ntitle: Only\n---\nx\n", nil)
	if strings.Contains(string(only.Doc), "front matter") {
		t.Fatal("no leftover front matter section expected")
	}
}

func TestFileNameIsTheFallbackTitle(t *testing.T) {
	res, err := Convert([]byte("just text"), Options{FileName: "Meeting notes.md", NewID: counter()})
	if err != nil || res.Title != "Meeting notes" {
		t.Fatalf("%v %q", err, res.Title)
	}
	empty, err := Convert([]byte(""), Options{FileName: ".md", NewID: counter()})
	if err != nil || empty.Title != "Untitled" {
		t.Fatalf("%v %q", err, empty.Title)
	}
	if _, err := notes.ValidateDocument(empty.Doc); err != nil {
		t.Fatal("an empty file still yields a valid document", err)
	}
}

func TestListsAndTasks(t *testing.T) {
	res := convert(t, "- one\n- two\n  - nested\n\n3. three\n4. four\n\n- [ ] todo\n- [x] done\n", nil)
	for _, w := range []string{`"type":"bulletList"`, `"type":"orderedList"`, `"start":3`, `"type":"taskList"`, `"checked":true`, `"checked":false`, "nested"} {
		has(t, res, w)
	}
	mixed := convert(t, "- [ ] a\n- plain\n", nil)
	has(t, mixed, `"type":"bulletList"`)
	has(t, mixed, `"text":"[ ] "`) // the checkbox stays visible as text when the list is mixed
}

func TestTablesAndOversizeFallback(t *testing.T) {
	res := convert(t, "| A | B |\n|---|---|\n| 1 | **2** |\n| 3 |\n", nil)
	has(t, res, `"type":"tableHeader"`)
	has(t, res, `"type":"tableCell"`)
	if res.Version != 2 {
		t.Fatalf("tables require schema version 2, got %d", res.Version)
	}
	header := "| " + strings.Repeat("c | ", 9)
	wide := convert(t, header+"\n|"+strings.Repeat("---|", 9)+"\n| "+strings.Repeat("x | ", 9)+"\n", nil)
	if strings.Contains(string(wide.Doc), `"type":"table"`) || !kinds(wide)["table-too-large"] {
		t.Fatalf("a table wider than 8 columns falls back to text with a warning: %v", wide.Warnings)
	}
}

func TestHeadingDepthHTMLAndSoftBreaks(t *testing.T) {
	res := convert(t, "###### deep\n\n<div>raw</div>\n\nline one\nline two <b>x</b>\n", nil)
	has(t, res, `"level":6`)
	has(t, res, "raw")
	has(t, res, "line one line two")
	k := kinds(res)
	if k["heading-level"] || !k["html"] {
		t.Fatalf("expected an html warning and no heading-level warning (levels 4-6 are kept, schema version 6): %v", res.Warnings)
	}
	if strings.Contains(string(res.Doc), "<b>") || strings.Contains(string(res.Doc), "<div>") && !strings.Contains(string(res.Doc), "codeBlock") {
		t.Fatal("HTML must never be kept as markup")
	}
}

func TestLinksResolveToNotesAndUnsafeOnesStayText(t *testing.T) {
	r := fakeResolver{
		notes:  map[string]string{"sub/Other Page.md": "11111111-1111-4111-8111-111111111111", "Wiki Page": "22222222-2222-4222-8222-222222222222"},
		assets: map[string]string{"img/a b.png": "asset:img/a b.png", "doc.pdf": "asset:doc.pdf", "pic.png": "asset:pic.png"},
	}
	res := convert(t, "See [other](sub/Other%20Page.md#part), [[Wiki Page|the wiki]], [[Missing]], ![alt text](img/a%20b.png), ![[pic.png]], [paper](doc.pdf), [bad](javascript:alert(1)), [top](#heading), https://example.com/x and ![remote](https://example.com/i.png).\n", r)
	for _, w := range []string{`"href":"#note=11111111-1111-4111-8111-111111111111"`, `"href":"#note=22222222-2222-4222-8222-222222222222"`, "the wiki", "[Image: alt text]", "[Attachment: pic.png]", `"href":"https://example.com/x"`, "[Image: remote]"} {
		has(t, res, w)
	}
	if strings.Contains(string(res.Doc), "javascript:") {
		t.Fatal("an unsafe scheme must never become a link")
	}
	if len(res.Links) != 2 {
		t.Fatalf("links: %v", res.Links)
	}
	if len(res.Assets) != 3 {
		t.Fatalf("assets (inline image, embed, linked file): %v", res.Assets)
	}
	k := kinds(res)
	for _, want := range []string{"unresolved-link", "unsafe-link", "heading-link", "image-not-inline", "embed", "file-link", "remote-image"} {
		if !k[want] {
			t.Errorf("missing %s warning: %v", want, res.Warnings)
		}
	}
}

func TestUnresolvedResourcesAreReportedNotLost(t *testing.T) {
	res := convert(t, "[gone](nowhere.md) ![x](missing.png) ![[nothing.png]]", nil)
	has(t, res, "gone")
	has(t, res, "[Missing image: x]")
	has(t, res, "[Missing: nothing.png]")
	k := kinds(res)
	if !k["unresolved-link"] || !k["unresolved-image"] || !k["unresolved-embed"] {
		t.Fatalf("%v", res.Warnings)
	}
}

func TestNeverProducesInvalidDocumentsOnHostileInput(t *testing.T) {
	inputs := []string{
		"\x00\x00", "[[", "[[]]", "![[", "- \n-\n", ">\n>\n", "```\n```", "| a |\n|---|\n", "1. ", "* [ ]", "\u0000# x",
		strings.Repeat("> ", 40) + "deep", strings.Repeat("- a\n  ", 40) + "- b", "[x](" + strings.Repeat("a", 5000) + ")",
	}
	for i, in := range inputs {
		res, err := Convert([]byte(in), Options{FileName: "x.md", NewID: counter()})
		if err != nil {
			continue // a clear error is acceptable; an invalid document is not
		}
		if _, err := notes.ValidateDocument(res.Doc); err != nil {
			t.Fatalf("input %d produced an invalid document: %v\n%s", i, err, res.Doc)
		}
		var any map[string]any
		if json.Unmarshal(res.Doc, &any) != nil {
			t.Fatalf("input %d produced invalid JSON", i)
		}
	}
}

func TestBlockIDsAreUniqueAndRandomByDefault(t *testing.T) {
	a, err1 := Convert([]byte("a\n\nb\n"), Options{FileName: "x.md"})
	b, err2 := Convert([]byte("a\n\nb\n"), Options{FileName: "x.md"})
	if err1 != nil || err2 != nil || string(a.Doc) == string(b.Doc) {
		t.Fatal("default block IDs must be fresh random UUIDs")
	}
	if _, err := notes.ValidateDocument(a.Doc); err != nil {
		t.Fatal(err)
	}
}

func TestAdmonitionQuotesBecomeCallouts(t *testing.T) {
	res := convert(t, "> [!CAUTION]\n> No rollback.\n\n> [!important]\n> Read this\n\n> [!BOGUS]\n> stays\n\n> [!NOTE]\n> # heading\n", nil)
	has(t, res, `"kind":"risk"`)
	has(t, res, `"kind":"warning"`)
	if n := strings.Count(string(res.Doc), `"type":"callout"`); n != 2 {
		t.Fatalf("callouts: %d in %s", n, res.Doc)
	}
	if n := strings.Count(string(res.Doc), `"type":"blockquote"`); n != 2 {
		t.Fatalf("quotes: %d in %s", n, res.Doc)
	}
	warned := false
	for _, w := range res.Warnings {
		warned = warned || w.Kind == "callout-content"
	}
	if !warned {
		t.Fatal("expected a callout-content warning")
	}
}
