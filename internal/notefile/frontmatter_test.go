package notefile

import (
	"reflect"
	"testing"
)

func TestFrontMatterParse(t *testing.T) {
	cases := []struct {
		name   string
		in     string
		opaque bool
		meta   Meta
	}{
		{"none", "# hi\n", false, Meta{}},
		{"keys", "---\nmindmax-id: 3f0c1d1e-8a54-4c1b-9d2e-6b7a0c9e4f21\nmindmax-icon: \"🚀\"\ntags: [launch]\n---\n\nx\n", false,
			Meta{ID: "3f0c1d1e-8a54-4c1b-9d2e-6b7a0c9e4f21", Icon: "🚀"}},
		{"attachments", "---\nmindmax-attachments:\n  - a.png\n  - \"b c.pdf\"\nmindmax-templates: true\n---\n", false,
			Meta{Attachments: []string{"a.png", "b c.pdf"}, Templates: true}},
		{"title", "---\ntitle: My: note\n---\n", true, Meta{}},
		{"invalid", "---\n{{ nope\n---\n", true, Meta{}},
	}
	for _, c := range cases {
		fm, _ := splitFrontMatter(c.in)
		if fm == nil {
			if c.name != "none" {
				t.Errorf("%s: no front matter", c.name)
			}
			continue
		}
		if fm.opaque != c.opaque || !reflect.DeepEqual(fm.meta, c.meta) {
			t.Errorf("%s: opaque=%v meta=%+v", c.name, fm.opaque, fm.meta)
		}
	}
}

func TestFrontMatterUpdate(t *testing.T) {
	in := "---\ntags: [a]\nmindmax-icon: \"🚀\"\n# keep\naliases:\n  - x\n---\n"
	fm, _ := splitFrontMatter(in)
	if got := fm.update(fm.meta); got != in {
		t.Fatalf("unchanged: %q", got)
	}
	m := fm.meta
	m.Icon = "📝"
	m.ID = "3f0c1d1e-8a54-4c1b-9d2e-6b7a0c9e4f21"
	want := "---\ntags: [a]\nmindmax-icon: \"📝\"\n# keep\naliases:\n  - x\nmindmax-id: 3f0c1d1e-8a54-4c1b-9d2e-6b7a0c9e4f21\n---\n"
	if got := fm.update(m); got != want {
		t.Fatalf("got %q", got)
	}
	op, _ := splitFrontMatter("---\n{{ bad\n---\n")
	if got := op.update(Meta{ID: "x"}); got != op.raw {
		t.Fatalf("opaque touched: %q", got)
	}
}

func TestNewFrontMatter(t *testing.T) {
	got := newFrontMatter(Meta{ID: "3f0c1d1e-8a54-4c1b-9d2e-6b7a0c9e4f21", Title: "A: b", Icon: "🚀", Attachments: []string{"x y.png"}, Templates: true})
	want := "---\nmindmax-id: 3f0c1d1e-8a54-4c1b-9d2e-6b7a0c9e4f21\ntitle: \"A: b\"\nmindmax-icon: \"🚀\"\nmindmax-attachments:\n  - x y.png\nmindmax-templates: true\n---\n"
	if got != want {
		t.Fatalf("got %q", got)
	}
}
