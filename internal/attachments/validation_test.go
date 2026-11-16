package attachments

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
)

func TestFilenameBoundary(t *testing.T) {
	for _, n := range []string{"", ".", "...", "../x.txt", `a\b.txt`, "a\n.txt", strings.Repeat("界", 181), string([]byte{0xff})} {
		if validName(n) {
			t.Errorf("accepted invalid filename %q", n)
		}
	}
	for _, n := range []string{"notes.md", "résumé.txt", strings.Repeat("界", 176) + ".txt"} {
		if !validName(n) {
			t.Errorf("rejected %q", n)
		}
	}
}
func TestContentValidation(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		ok         bool
	}{
		{"note.txt", "hello हिन्दी\n", true}, {"note.md", "# title\n", true}, {"data.csv", "a,b\n1,2\n", true},
		{"empty.txt", "", false}, {"note.txt", "bad\x00text", false}, {"note.txt", "bad\x1btext", false}, {"note.txt", string([]byte{0xff}), false},
		{"note.txt", "<html><body>HTML</body></html>", false}, {"note.svg", "<svg></svg>", false}, {"note.png", "hello", false},
		{"note.pdf", "%PDF-1.7\n1 0 obj\n<<>>\nendobj\n%%EOF\n", true}, {"note.pdf", "%PDF-1.7\nbroken", false},
		{"note.webp", "RIFF\x0e\x00\x00\x00WEBPVP8 \x02\x00\x00\x00xx", true}, {"note.webp", "RIFF\xff\xff\xff\xffWEBPVP8 ", false},
	} {
		t.Run(tc.name+tc.body[:min(len(tc.body), 8)], func(t *testing.T) {
			f, err := os.CreateTemp(t.TempDir(), "content")
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if _, err = f.WriteString(tc.body); err != nil {
				t.Fatal(err)
			}
			_, err = validateContent(f, tc.name, int64(len(tc.body)))
			if (err == nil) != tc.ok {
				t.Fatalf("valid=%v err=%v", tc.ok, err)
			}
		})
	}
}
func TestTextValidationCrossesBufferBoundary(t *testing.T) {
	for _, end := range []string{"界\n", string([]byte{0xe7, 0x95}), "\x00"} {
		f, err := os.CreateTemp(t.TempDir(), "text")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		body := strings.Repeat("a", 32767) + end
		f.WriteString(body)
		_, err = validateContent(f, "note.txt", int64(len(body)))
		want := end == "界\n"
		if (err == nil) != want {
			t.Fatalf("end %q: %v", end, err)
		}
	}
}
func TestStreamLimitsHashAndPrivateStorage(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	item, err := s.receive(bytes.NewBufferString("hello"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.remove(item.key)
	if item.size != 5 || len(item.hash) != 32 {
		t.Fatalf("bad receipt %+v", item)
	}
	f, err := s.open(item.key)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	info, _ := f.Stat()
	if info.Mode().Perm() != 0600 {
		t.Fatalf("mode %v", info.Mode())
	}
	if _, err = s.receive(strings.NewReader("")); err != errContent {
		t.Fatalf("empty: %v", err)
	}
	if _, err = s.open("../outside"); err == nil {
		t.Fatal("traversal accepted")
	}
	if _, err = s.receive(&ioLimitReader{remaining: MaxFileBytes + 1}); err != errTooLarge {
		t.Fatalf("overlimit: %v", err)
	}
}

type ioLimitReader struct{ remaining int64 }

func (r *ioLimitReader) Read(p []byte) (int, error) {
	if r.remaining == 0 {
		return 0, io.EOF
	}
	n := min(int64(len(p)), r.remaining)
	clear(p[:n])
	r.remaining -= n
	return int(n), nil
}
