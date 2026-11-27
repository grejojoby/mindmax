package filetext

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCleanKeepsWordsAndDropsControls(t *testing.T) {
	got := Clean("Budget\x00 is\tfixed\n\n\nनमस्ते  दुनिया \xff end")
	if got != "Budget is fixed नमस्ते दुनिया end" {
		t.Fatalf("%q", got)
	}
	if n := len([]rune(Clean(strings.Repeat("ab ", MaxChars)))); n > MaxChars {
		t.Fatalf("capped at MaxChars: %d", n)
	}
}

func TestToolsExtractTextAndReportMissingTools(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(path, []byte("Quarterly budget\nशुक्रवार को भेजें"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, _ := os.Open(path)
	defer f.Close()
	tools := Tools{}
	text, ex, err := tools.Extract(context.Background(), "text/plain; charset=utf-8", f)
	if err != nil || ex != "text" || text != "Quarterly budget शुक्रवार को भेजें" {
		t.Fatalf("%q %q %v", text, ex, err)
	}
	if _, _, err := tools.Extract(context.Background(), "application/pdf", f); err != ErrNoTool {
		t.Fatalf("a PDF without pdftotext: %v", err)
	}
	if _, _, err := tools.Extract(context.Background(), "application/zip", f); err != ErrUnsupported {
		t.Fatalf("an unknown type: %v", err)
	}
	if !tools.Ready("text/plain; charset=utf-8") || tools.Ready("application/pdf") || tools.Ready("image/png") {
		t.Fatal("only text is ready without tools")
	}
}

// A tool is run with the file on stdin and no shell: a fake pdftotext that echoes its input proves both.
func TestToolsRunPassesTheFileOnStdin(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "pdftotext")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n[ \"$1 $2 $3 $4 $5\" = \"-q -enc UTF-8 - -\" ] || exit 9\nexec cat\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	in := filepath.Join(dir, "x.pdf")
	_ = os.WriteFile(in, []byte("%PDF-1.7 Invoice total"), 0o600)
	f, _ := os.Open(in)
	defer f.Close()
	text, ex, err := Tools{PDFToText: fake, Timeout: 10e9}.Extract(context.Background(), "application/pdf", f)
	if err != nil || ex != "pdftotext" || text != "%PDF-1.7 Invoice total" {
		t.Fatalf("%q %q %v", text, ex, err)
	}
}
