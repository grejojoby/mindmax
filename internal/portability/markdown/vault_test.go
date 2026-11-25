package markdown

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/grejojoby/mindmax/internal/notes"
)

// TestVaultFixture plans and converts a small Obsidian-style vault kept in testdata/vault. It
// pins hierarchy, link forms, attachments and the findings a person would see in the report.
func TestVaultFixture(t *testing.T) {
	root := "testdata/vault"
	var files []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		// The archive reader drops tool folders before planning; mirror that here.
		if strings.HasPrefix(rel, ".obsidian") {
			return nil
		}
		files = append(files, "vault/"+filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	p := NewPlan(files)

	index := map[string]int{}
	ids := make([]string, len(p.Items))
	for i, it := range p.Items {
		index[it.Path] = i
		ids[i] = fmt.Sprintf("10000000-0000-4000-8000-%012d", i)
	}
	for _, want := range []string{"Home.md", "Projects", "Projects/Alpha", "Projects/Alpha/Plan.md", "Projects/Alpha/Retro.md", "Journal", "Journal/Daily 2026-11-01.md", "Templates", "Templates/T.md"} {
		if _, ok := index[want]; !ok {
			t.Fatalf("plan is missing %q: %v", want, paths(p))
		}
	}
	if p.Items[index["Projects/Alpha"]].Parent != index["Projects"] {
		t.Fatalf("Alpha must nest under Projects: %v", paths(p))
	}
	if p.Items[index["Projects"]].Source != "Projects/index.md" {
		t.Fatalf("Projects folder note should come from index.md, got %q", p.Items[index["Projects"]].Source)
	}

	convertItem := func(path string) *Result {
		i := index[path]
		it := p.Items[i]
		var src []byte
		if it.Source != "" {
			src, err = os.ReadFile(filepath.Join(root, it.Source))
			if err != nil {
				t.Fatal(err)
			}
		}
		res, err := Convert(src, Options{FileName: it.Name, Resolver: p.Resolver(i, ids), NewID: counter()})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := notes.ValidateDocument(res.Doc); err != nil {
			t.Fatalf("%s: server validator rejected the output: %v", path, err)
		}
		return res
	}
	kinds := func(r *Result) map[string]int {
		m := map[string]int{}
		for _, w := range r.Warnings {
			m[w.Kind]++
		}
		return m
	}

	home := convertItem("Home.md")
	if len(home.Links) != 3 { // Projects, Alpha plan, Daily
		t.Fatalf("Home should link to 3 notes, got %v", home.Links)
	}
	if k := kinds(home); k["unresolved-link"] != 1 {
		t.Fatalf("Home should have exactly one unresolved link (Ghost note): %v", home.Warnings)
	}
	if len(home.Assets) != 1 {
		t.Fatalf("Home embeds one asset, got %v", home.Assets)
	}

	plan := convertItem("Projects/Alpha/Plan.md")
	if len(plan.Assets) != 2 || len(plan.Links) != 1 {
		t.Fatalf("Plan: assets %v links %v", plan.Assets, plan.Links)
	}
	if plan.Title != "Alpha plan" {
		t.Fatalf("title %q", plan.Title)
	}
	if plan.Version != 2 {
		t.Fatalf("a note with a table needs schema version 2, got %d", plan.Version)
	}

	retro := convertItem("Projects/Alpha/Retro.md")
	if retro.Title != "Retro" {
		t.Fatalf("a note without a heading takes its file name, got %q", retro.Title)
	}
	if k := kinds(retro); k["unresolved-link"]+k["unsafe-link"] != 1 {
		t.Fatalf("a link that escapes the vault must not resolve: %v", retro.Warnings)
	}

	folder := convertItem("Projects")
	if k := kinds(folder); k["front-matter"] != 1 {
		t.Fatalf("unused front matter should be kept and reported: %v", folder.Warnings)
	}
	if len(folder.Links) != 2 {
		t.Fatalf("folder note links to Plan and Retro, got %v", folder.Links)
	}

	empty := convertItem("Journal")
	if empty.Title != "Journal" {
		t.Fatalf("a folder with no index takes its name, got %q", empty.Title)
	}
}
