package attachments

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"github.com/grejojoby/mindmax/internal/identity"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRequiresPrincipal(t *testing.T) {
	for _, method := range []string{"GET", "PUT", "HEAD"} {
		w := httptest.NewRecorder()
		New(nil, nil).ServeHTTP(w, httptest.NewRequest(method, "/api/v1/attachments", nil))
		if w.Code != 401 {
			t.Fatalf("%s %d", method, w.Code)
		}
	}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, errors.New("private detail") }
func TestFailedReadRemovesTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.receive(io.MultiReader(strings.NewReader("hello"), brokenReader{})); err == nil {
		t.Fatal("read failure ignored")
	}
	entries, err := os.ReadDir(filepath.Join(dir, "attachments"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("temporary files remain: %v %v", entries, err)
	}
}
func TestStorageRejectsLinksAndUnknownKeys(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	key := "blob-" + strings.Repeat("a", 64)
	outside := filepath.Join(t.TempDir(), "private")
	os.WriteFile(outside, []byte("private"), 0600)
	if err = os.Symlink(outside, filepath.Join(dir, "attachments", key)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.open(key); err == nil {
		t.Fatal("opened link")
	}
	if err = s.remove(key); err == nil {
		t.Fatal("removed link")
	}
	if _, err = s.open("private"); err == nil {
		t.Fatal("opened arbitrary name")
	}
	if _, err = os.Stat(outside); err != nil {
		t.Fatal("outside file altered")
	}
}
func TestStorageInitializationRejectsAttachmentSymlink(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "attachments")); err != nil {
		t.Fatal(err)
	}
	if s, err := Open(dir); err == nil {
		s.Close()
		t.Fatal("symlink root accepted")
	}
}

func TestPublishFailureKeepsTemporaryOriginal(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	item, err := s.receive(strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}
	// A closed storage root makes publication fail; the caller receives no key
	// that could be mistaken for a committed original.
	s.Close()
	if key, err := s.publish(item.key); err == nil || key != "" {
		t.Fatalf("publication %q %v", key, err)
	}
}
func TestStreamHashMatchesOriginal(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	body := strings.Repeat("hello हिन्दी\n", 10000)
	item, err := s.receive(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	want := sha256.Sum256([]byte(body))
	if !bytes.Equal(item.hash, want[:]) {
		t.Fatal("stream receipt does not hash complete original")
	}
}

func TestUploadCapacityFailsBeforeReadingBody(t *testing.T) {
	uploads <- struct{}{}
	uploads <- struct{}{}
	defer func() { <-uploads; <-uploads }()
	r := httptest.NewRequest("PUT", "/api/v1/attachments/11111111-1111-4111-8111-111111111111?noteId=22222222-2222-4222-8222-222222222222", brokenReader{})
	r.Header.Set("Content-Type", "application/octet-stream")
	r.Header.Set("X-Filename", "note.txt")
	w := httptest.NewRecorder()
	New(nil, nil).upload(w, r, identity.Principal{}, "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222")
	if w.Code != 429 {
		t.Fatalf("busy status %d", w.Code)
	}
}

func TestRenameFailureRemovesReservedTarget(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if key, err := s.publish("tmp-" + strings.Repeat("a", 64)); err == nil || key != "" {
		t.Fatalf("rename result %q %v", key, err)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "attachments"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("reserved target remains: %v %v", entries, err)
	}
}

func TestPublishPreservesPrivateOriginal(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	item, err := s.receive(strings.NewReader("original"))
	if err != nil {
		t.Fatal(err)
	}
	key, err := s.publish(item.key)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(key, "blob-") {
		t.Fatal("not an immutable generated key")
	}
	if _, err = s.open(item.key); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary entry still present: %v", err)
	}
	f, err := s.open(key)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	body, err := io.ReadAll(f)
	if err != nil || string(body) != "original" {
		t.Fatalf("published original %q %v", body, err)
	}
}
