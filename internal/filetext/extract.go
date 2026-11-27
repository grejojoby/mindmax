// Package filetext extracts searchable text from attachments on this server (L5 stage 1): plain-text files directly,
// PDFs with pdftotext and images with tesseract when those tools are installed. Nothing is sent to an AI provider.
// An indexer stores the text per attachment for keyword search, within a per-workspace character budget.
package filetext

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"
)

// MaxChars bounds the text kept for one file.
const MaxChars = 1_000_000

var (
	// ErrUnsupported means the file type has no extractor.
	ErrUnsupported = errors.New("unsupported file type")
	// ErrNoTool means the type is supported but its tool (pdftotext, tesseract) is not installed.
	ErrNoTool = errors.New("extraction tool not installed")
)

// Extractor turns one stored file into text.
type Extractor interface {
	// Extract returns the file's text, at most MaxChars characters.
	Extract(ctx context.Context, mediaType string, f *os.File) (text, extractor string, err error)
	// Ready reports whether a file of this type can be extracted now (its tool is installed).
	Ready(mediaType string) bool
}

// Tools is the server's extractor. Empty paths mean the tool is not installed.
type Tools struct {
	PDFToText, Tesseract string
	// OCRLanguages is tesseract's -l value, for example "eng" or "eng+hin".
	OCRLanguages string
	Timeout      time.Duration
}

// FindTools looks for pdftotext and tesseract on PATH. languages is tesseract's -l value ("" means "eng").
func FindTools(languages string) Tools {
	t := Tools{OCRLanguages: languages, Timeout: 2 * time.Minute}
	if t.OCRLanguages == "" {
		t.OCRLanguages = "eng"
	}
	t.PDFToText, _ = exec.LookPath("pdftotext")
	t.Tesseract, _ = exec.LookPath("tesseract")
	return t
}

func kind(mediaType string) string {
	switch {
	case strings.HasPrefix(mediaType, "text/plain"):
		return "text"
	case mediaType == "application/pdf":
		return "pdf"
	case mediaType == "image/png" || mediaType == "image/jpeg" || mediaType == "image/gif":
		return "image"
	}
	return ""
}

func (t Tools) Ready(mediaType string) bool {
	switch kind(mediaType) {
	case "text":
		return true
	case "pdf":
		return t.PDFToText != ""
	case "image":
		return t.Tesseract != ""
	}
	return false
}

func (t Tools) Extract(ctx context.Context, mediaType string, f *os.File) (string, string, error) {
	switch kind(mediaType) {
	case "text":
		raw, err := io.ReadAll(io.LimitReader(f, 4*MaxChars))
		if err != nil {
			return "", "", err
		}
		return Clean(string(raw)), "text", nil
	case "pdf":
		if t.PDFToText == "" {
			return "", "", ErrNoTool
		}
		out, err := t.run(ctx, t.PDFToText, f, "-q", "-enc", "UTF-8", "-", "-")
		return Clean(out), "pdftotext", err
	case "image":
		if t.Tesseract == "" {
			return "", "", ErrNoTool
		}
		out, err := t.run(ctx, t.Tesseract, f, "stdin", "stdout", "-l", t.OCRLanguages, "--psm", "3")
		return Clean(out), "tesseract:" + t.OCRLanguages, err
	}
	return "", "", ErrUnsupported
}

// run feeds the file on stdin and reads at most 4*MaxChars bytes of stdout. No shell is involved and the file name
// is never passed to the tool.
func (t Tools) run(ctx context.Context, bin string, f *os.File, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, t.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdin = f
	cmd.Env = []string{"PATH=/usr/bin:/bin", "OMP_THREAD_LIMIT=1"}
	var out limited
	out.max = 4 * MaxChars
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return out.String(), nil
}

type limited struct {
	bytes.Buffer
	max int
}

func (l *limited) Write(p []byte) (int, error) {
	if room := l.max - l.Len(); room > 0 {
		l.Buffer.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

// Clean makes extracted text safe to store and search: valid UTF-8, no NUL or other control characters except
// line breaks and tabs, runs of blank space folded, at most MaxChars characters.
func Clean(s string) string {
	s = strings.ToValidUTF8(s, " ")
	var b strings.Builder
	space := false
	n := 0
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' || r == ' ' || r == '\f' || r == '\v' || (r < 0x20) || r == 0x7f {
			space = true
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
			n++
		}
		space = false
		if n >= MaxChars {
			break
		}
		b.WriteRune(r)
		n++
	}
	out := b.String()
	if utf8.RuneCountInString(out) > MaxChars {
		out = string([]rune(out)[:MaxChars])
	}
	return out
}
