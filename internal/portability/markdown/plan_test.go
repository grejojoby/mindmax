package markdown

import (
	"fmt"
	"reflect"
	"testing"
)

func paths(p *Plan) []string {
	var out []string
	for _, it := range p.Items {
		out = append(out, fmt.Sprintf("%s|%s|%d", it.Path, it.Source, it.Parent))
	}
	return out
}

func TestPlanStripsRootAndNestsFolders(t *testing.T) {
	p := NewPlan([]string{
		"vault/Home.md", "vault/Projects/index.md", "vault/Projects/Alpha.md",
		"vault/Projects/Deep/Beta.md", "vault/img/logo.png", "vault/Empty/only.png",
	})
	if p.Root != "vault" {
		t.Fatalf("root %q", p.Root)
	}
	want := []string{
		"Home.md|Home.md|-1",
		"Projects|Projects/index.md|-1",
		"Projects/Alpha.md|Projects/Alpha.md|1",
		"Projects/Deep|Projects/Deep|1",
		"Projects/Deep/Beta.md|Projects/Deep/Beta.md|3",
	}
	// "Projects/Deep" has no index: an empty folder note is expected. Fix its source column.
	want[3] = "Projects/Deep||1"
	if got := paths(p); !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	if !reflect.DeepEqual(p.Assets, []string{"Empty/only.png", "img/logo.png"}) {
		t.Fatalf("assets %v (folders with only files get no note)", p.Assets)
	}
}

func TestPlanFolderNoteForms(t *testing.T) {
	// README wins over the folder-named file; a sibling file is used only when nothing is inside.
	p := NewPlan([]string{"A/README.md", "A/A.md", "B.md", "B/x.md", "C/C.md"})
	got := paths(p)
	want := []string{
		"A|A/README.md|-1", "A/A.md|A/A.md|0",
		"B|B.md|-1", "B/x.md|B/x.md|2",
		"C|C/C.md|-1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestPlanKeepsTwoTopLevelFoldersAndIsDeterministic(t *testing.T) {
	in := []string{"a/x.md", "b/y.md"}
	p1 := NewPlan(in)
	p2 := NewPlan([]string{"b/y.md", "a/x.md"})
	if p1.Root != "" || !reflect.DeepEqual(paths(p1), paths(p2)) {
		t.Fatalf("root %q, %q vs %q", p1.Root, paths(p1), paths(p2))
	}
}

func ids(p *Plan) []string {
	out := make([]string, len(p.Items))
	for i := range out {
		out[i] = fmt.Sprintf("id-%d", i)
	}
	return out
}

func itemOf(p *Plan, path string) int {
	for i, it := range p.Items {
		if it.Path == path {
			return i
		}
	}
	panic("no item " + path)
}

func TestRelativeLinksAndAssets(t *testing.T) {
	p := NewPlan([]string{"r/Home.md", "r/Sub/Page.md", "r/Sub/Other.md", "r/Sub/pic.png", "r/files/spec.pdf"})
	idv := ids(p)
	home := p.Resolver(itemOf(p, "Home.md"), idv)
	page := p.Resolver(itemOf(p, "Sub/Page.md"), idv)

	if id, ok := home.Note("Sub/Page.md", false); !ok || id != idv[itemOf(p, "Sub/Page.md")] {
		t.Fatalf("relative note: %q %v", id, ok)
	}
	if _, ok := home.Note("sub/page", false); !ok {
		t.Fatal("a missing .md and different case still resolves when unambiguous")
	}
	if id, ok := page.Note("../Home.md", false); !ok || id != idv[itemOf(p, "Home.md")] {
		t.Fatalf("parent link: %q %v", id, ok)
	}
	if id, ok := home.Note("Sub", false); !ok || id != idv[itemOf(p, "Sub")] {
		t.Fatalf("link to a folder reaches its note: %q %v", id, ok)
	}
	if _, ok := page.Note("../../../etc/passwd", false); ok {
		t.Fatal("a link climbing out of the root must not resolve")
	}
	if key, ok := page.Asset("pic.png"); !ok || key != "Sub/pic.png" {
		t.Fatalf("asset: %q %v", key, ok)
	}
	if key, ok := page.Asset("spec.pdf"); !ok || key != "files/spec.pdf" {
		t.Fatalf("bare asset name found by vault rule: %q %v", key, ok)
	}
	if _, ok := home.Asset("../../outside.png"); ok {
		t.Fatal("assets cannot escape the root")
	}
}

func TestUncreatedNotesStayUnresolved(t *testing.T) {
	p := NewPlan([]string{"a.md", "b.md"})
	idv := make([]string, len(p.Items)) // nothing created yet
	if _, ok := p.Resolver(0, idv).Note("b.md", false); ok {
		t.Fatal("a note with no ID yet cannot be linked")
	}
}

func TestWikiNamesPreferSameFolderThenShortest(t *testing.T) {
	p := NewPlan([]string{"r/Daily.md", "r/A/Idea.md", "r/B/Idea.md", "r/B/Sub/Only.md", "r/B/Sub/Idea Long.md", "r/C/Page.md", "r/D/Deep/Page.md"})
	idv := ids(p)
	inA := p.Resolver(itemOf(p, "A/Idea.md"), idv)
	home := p.Resolver(itemOf(p, "Daily.md"), idv)

	if id, ok := inA.Note("Idea", true); !ok || id != idv[itemOf(p, "A/Idea.md")] {
		t.Fatalf("same folder wins: %q %v", id, ok)
	}
	if _, ok := home.Note("Idea", true); ok {
		t.Fatal("two equally short matches elsewhere stay ambiguous")
	}
	if id, ok := home.Note("B/Idea", true); !ok || id != idv[itemOf(p, "B/Idea.md")] {
		t.Fatalf("path form: %q %v", id, ok)
	}
	if id, ok := home.Note("only", true); !ok || id != idv[itemOf(p, "B/Sub/Only.md")] {
		t.Fatalf("case-insensitive unique name: %q %v", id, ok)
	}
	if id, ok := home.Note("Page", true); !ok || id != idv[itemOf(p, "C/Page.md")] {
		t.Fatalf("a single shortest path wins: %q %v", id, ok)
	}
	if id, ok := home.Note("Sub", true); !ok || id != idv[itemOf(p, "B/Sub")] {
		t.Fatalf("a wikilink can name a folder note: %q %v", id, ok)
	}
}
