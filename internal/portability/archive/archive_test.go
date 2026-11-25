package archive

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

type entry struct {
	name string
	body string
	mode os.FileMode
	enc  bool
}

func build(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		if e.mode != 0 {
			h.SetMode(e.mode)
		}
		if e.enc {
			h.Flags |= 0x1
		}
		f, err := w.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(f, e.body)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func open(t *testing.T, data []byte, lim Limits) (*Archive, error) {
	t.Helper()
	return Open(bytes.NewReader(data), int64(len(data)), lim)
}

func wantRejected(t *testing.T, data []byte, lim Limits, contains string) {
	t.Helper()
	_, err := open(t, data, lim)
	var rej *Rejected
	if !errors.As(err, &rej) || !strings.Contains(rej.Reason, contains) {
		t.Fatalf("want rejection containing %q, got %v", contains, err)
	}
}

func TestReadsFilesAndSkipsMetadata(t *testing.T) {
	data := build(t,
		entry{name: "vault/"},
		entry{name: "vault/a.md", body: "# A"},
		entry{name: "vault/img/p.png", body: "png"},
		entry{name: "__MACOSX/vault/._a.md", body: "x"},
		entry{name: "vault/.obsidian/app.json", body: "{}"},
		entry{name: "vault/.DS_Store", body: "x"},
	)
	a, err := open(t, data, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Files) != 2 || len(a.Skipped) != 3 {
		t.Fatalf("files=%v skipped=%v", a.Files, a.Skipped)
	}
	b, err := a.Files[0].Read(1 << 20)
	if err != nil || string(b) != "# A" {
		t.Fatalf("read: %q %v", b, err)
	}
}

func TestRejectsUnsafePaths(t *testing.T) {
	for name, want := range map[string]string{
		"../evil.md":             "escapes",
		"a/../../evil.md":        "escapes",
		"/etc/passwd":            "absolute",
		"a//b.md":                "escapes",
		"C:/x.md":                "drive",
		"a\\b.md":                "backslash",
		"a/./b.md":               "escapes",
		"a/\x01b.md":             "control",
		strings.Repeat("x", 600): "too long",
	} {
		wantRejected(t, build(t, entry{name: name, body: "x"}), DefaultLimits(), want)
	}
}

func TestRejectsSymlinkEncryptedAndSpecial(t *testing.T) {
	wantRejected(t, build(t, entry{name: "l.md", body: "/etc/passwd", mode: os.ModeSymlink | 0o777}), DefaultLimits(), "symbolic")
	wantRejected(t, build(t, entry{name: "e.md", body: "x", enc: true}), DefaultLimits(), "encrypted")
	wantRejected(t, build(t, entry{name: "d.md", body: "x", mode: os.ModeDevice | 0o600}), DefaultLimits(), "special")
}

func TestRejectsCaseAndUnicodeCollisions(t *testing.T) {
	wantRejected(t, build(t, entry{name: "Notes.md", body: "a"}, entry{name: "notes.MD", body: "b"}), DefaultLimits(), "case")
	// "é" precomposed vs "e" + combining acute.
	wantRejected(t, build(t, entry{name: "caf\u00e9.md", body: "a"}, entry{name: "cafe\u0301.md", body: "b"}), DefaultLimits(), "Unicode")
	// A file and a folder that differ only by case also collide.
	wantRejected(t, build(t, entry{name: "Docs/a.md", body: "a"}, entry{name: "docs/b.md", body: "b"}), DefaultLimits(), "case")
}

func TestEnforcesLimits(t *testing.T) {
	small := DefaultLimits()
	data := build(t, entry{name: "a.md", body: "x"}, entry{name: "b.md", body: "x"})

	lim := small
	lim.MaxFiles = 1
	wantRejected(t, data, lim, "too many")

	lim = small
	lim.MaxArchiveBytes = 10
	wantRejected(t, data, lim, "larger than the limit")

	lim = small
	lim.MaxDepth = 2
	wantRejected(t, build(t, entry{name: "a/b/c.md", body: "x"}), lim, "nested")

	lim = small
	lim.MaxTotalBytes = 5
	wantRejected(t, build(t, entry{name: "a.md", body: "123456"}), lim, "expands")

	_, err := open(t, []byte("not a zip"), small)
	var rej *Rejected
	if !errors.As(err, &rej) {
		t.Fatalf("garbage must be rejected, got %v", err)
	}
}

func TestCompressionBombIsRejectedByRatio(t *testing.T) {
	bomb := strings.Repeat("A", 8<<20) // compresses ~1000:1
	wantRejected(t, build(t, entry{name: "bomb.md", body: bomb}), DefaultLimits(), "ratio")
}

func TestOversizeFileIsSkippedNotRejected(t *testing.T) {
	lim := DefaultLimits()
	lim.MaxFileBytes = 4
	a, err := open(t, build(t, entry{name: "ok.md", body: "ab"}, entry{name: "big.bin", body: "abcdefgh"}), lim)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Files) != 1 || len(a.Skipped) != 1 || a.Skipped[0].Reason != "file-too-large" {
		t.Fatalf("files=%v skipped=%v", a.Files, a.Skipped)
	}
}

func TestReadIsBoundedByCallerAndDeclaredSize(t *testing.T) {
	a, err := open(t, build(t, entry{name: "a.md", body: "0123456789"}), DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Files[0].Read(4); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("a read past the caller's bound must fail, got %v", err)
	}
	rc, err := a.Files[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	if b, err := io.ReadAll(rc); err != nil || string(b) != "0123456789" {
		t.Fatalf("stream: %q %v", b, err)
	}
}
