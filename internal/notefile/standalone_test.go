package notefile

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStandaloneCorpus(t *testing.T) {
	corpus, err := filepath.Glob("testdata/*.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range corpus {
		t.Run(filepath.Base(name), func(t *testing.T) {
			src, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			file, reason := Standalone(src, "Fixture")
			if file == nil {
				t.Fatal(reason)
			}
			out, err := RewriteStandalone(src, file.Doc, file.Doc)
			if err != nil || !bytes.Equal(out, src) {
				t.Fatalf("unchanged file: %v", err)
			}
			doc, err := decodeDoc(file.Doc)
			if err != nil {
				t.Fatal(err)
			}
			added := "New editor text"
			doc.Content = append(doc.Content, &node{Type: "paragraph", Attrs: map[string]any{"id": randomID()}, Content: []*node{{Type: "text", Text: &added}}})
			out, err = RewriteStandalone(src, file.Doc, marshal(doc))
			if err != nil {
				t.Fatal(err)
			}
			for _, block := range file.units {
				raw := file.body[block.start:block.end]
				if file.crlf {
					raw = strings.ReplaceAll(raw, "\n", "\r\n")
				}
				if !bytes.Contains(out, []byte(raw)) {
					t.Fatalf("append lost unchanged Markdown %q", raw)
				}
			}
		})
	}
}

func TestStandalonePreservesSpacingAndMetadata(t *testing.T) {
	src := []byte("\xef\xbb\xbf---\r\ntags: [work]\r\ndate: 2000-01-01\r\n---\r\n\r\n\r\n__first__\r\n\r\n\r\nEdit me\r\n\r\n\r\n<div>raw</div>\r\n\r\n")
	f, reason := Standalone(src, "Spacing")
	if f == nil {
		t.Fatal(reason)
	}
	doc, err := decodeDoc(f.Doc)
	if err != nil {
		t.Fatal(err)
	}
	text := "Edited here"
	doc.Content[1].Content[0].Text = &text
	out, err := RewriteStandalone(src, f.Doc, marshal(doc))
	want := bytes.Replace(src, []byte("Edit me"), []byte("Edited here"), 1)
	if err != nil || !bytes.Equal(out, want) {
		t.Fatalf("want %q, got %q (%v)", want, out, err)
	}
}

func TestStandaloneUnsafeSource(t *testing.T) {
	for _, src := range [][]byte{
		{0xff, 0x00},
		[]byte("# mixed\r\n\r\nLast\n"),
		[]byte("<<<<<<< HEAD\nFirst\n=======\nSecond\n>>>>>>> branch\n"),
		bytes.Repeat([]byte("x"), MaxBytes+1),
	} {
		if f, reason := Standalone(src, "Fixture"); f != nil || reason == "" {
			t.Fatal("unsafe source became editable")
		}
	}
	if f, reason := Standalone([]byte("```text\n<<<<<<< HEAD\nA\n=======\nB\n>>>>>>> branch\n```\n"), "Fixture"); f == nil {
		t.Fatal(reason)
	}
}
