package notefile

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/grejojoby/mindmax/internal/notes"
)

type fakeLinks struct {
	Paths, Titles, IDToPath, IDToTitle map[string]string
}

func (l fakeLinks) NoteForPath(p string) (string, bool)  { v, ok := l.Paths[p]; return v, ok }
func (l fakeLinks) NoteForTitle(p string) (string, bool) { v, ok := l.Titles[p]; return v, ok }
func (l fakeLinks) PathForNote(p string) (string, bool)  { v, ok := l.IDToPath[p]; return v, ok }
func (l fakeLinks) TitleForNote(p string) (string, bool) { v, ok := l.IDToTitle[p]; return v, ok }

func loadLinks(t testing.TB) fakeLinks {
	b, err := os.ReadFile("testdata/links.json")
	if err != nil {
		t.Fatal(err)
	}
	var raw struct {
		Paths, Titles, IDToPath, IDToTitle map[string]string
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	return fakeLinks(raw)
}

func testOpts(t testing.TB) Options {
	return Options{Links: loadLinks(t), NewID: counterID(), MeetingFiles: func(id string) string { return "_attachments/Meeting " + id[:4] }}
}

type expected struct {
	FileTitle string          `json:"fileTitle"`
	Title     string          `json:"title"`
	Meta      Meta            `json:"meta"`
	Version   int             `json:"version"`
	Doc       json.RawMessage `json:"doc"`
}

func fixtureCases(t testing.TB) []string {
	files, _ := filepath.Glob("testdata/*.md")
	var out []string
	for _, f := range files {
		if !strings.HasSuffix(f, ".canonical.md") {
			out = append(out, strings.TrimSuffix(filepath.Base(f), ".md"))
		}
	}
	return out
}

func indent(raw []byte) []byte {
	var b bytes.Buffer
	_ = json.Indent(&b, raw, "", "  ")
	return append(b.Bytes(), '\n')
}

func TestFixtures(t *testing.T) {
	update := os.Getenv("UPDATE_FIXTURES") != ""
	cases := fixtureCases(t)
	if len(cases) == 0 {
		t.Fatal("no fixtures")
	}
	for _, name := range cases {
		t.Run(name, func(t *testing.T) {
			md, _ := os.ReadFile("testdata/" + name + ".md")
			opts := testOpts(t)
			f, err := Read(md, name, opts)
			if err != nil {
				t.Fatal(err)
			}
			got := expected{FileTitle: name, Title: f.Title, Meta: f.Meta, Version: f.Version, Doc: f.Doc}
			canonPath := "testdata/" + name + ".canonical.md"
			if update {
				b, _ := json.Marshal(got)
				_ = os.WriteFile("testdata/"+name+".json", indent(b), 0o644)
				can, err := Write(f.Meta, f.Doc, opts)
				if err != nil {
					t.Fatal(err)
				}
				if bytes.Equal(can, md) {
					_ = os.Remove(canonPath)
				} else {
					_ = os.WriteFile(canonPath, can, 0o644)
				}
			}
			jb, err := os.ReadFile("testdata/" + name + ".json")
			if err != nil {
				t.Fatal(err)
			}
			var want expected
			if err := json.Unmarshal(jb, &want); err != nil {
				t.Fatal(err)
			}
			g, _ := json.Marshal(got)
			var gv expected
			_ = json.Unmarshal(g, &gv)
			if canonJSON(g) != canonJSON(mustJSON(want)) {
				t.Errorf("Read mismatch\n got %s\nwant %s", g, mustJSON(want))
			}
			if v, err := notes.ValidateDocument(f.Doc); err != nil || v != f.Version {
				t.Errorf("validate: v=%d err=%v version=%d", v, err, f.Version)
			}
			canon := md
			if b, err := os.ReadFile(canonPath); err == nil {
				canon = b
			}
			w, err := Write(want.Meta, want.Doc, testOpts(t))
			if err != nil || !bytes.Equal(w, canon) {
				t.Errorf("Write(json) != canonical (%v)\n got %q\nwant %q", err, w, canon)
			}
			un, err := f.Write(f.Meta, f.Doc, testOpts(t))
			if err != nil || !bytes.Equal(un, md) {
				t.Errorf("unedited rewrite differs (%v)\n got %q\nwant %q", err, un, md)
			}
			f2, err := Read(canon, name, testOpts(t))
			if err != nil {
				t.Fatal(err)
			}
			un2, _ := f2.Write(f2.Meta, f2.Doc, testOpts(t))
			if !bytes.Equal(un2, canon) {
				t.Errorf("canonical not stable\n got %q\nwant %q", un2, canon)
			}
			if !f.ReadOnly && !f2.ReadOnly {
				c2, _ := Write(f2.Meta, f2.Doc, testOpts(t))
				if !bytes.Equal(c2, canon) {
					t.Errorf("Write(Read(canonical)) differs\n got %q\nwant %q", c2, canon)
				}
			}
		})
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }
