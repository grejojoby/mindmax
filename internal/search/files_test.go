package search

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/grejojoby/mindmax/internal/attachments"
	"github.com/grejojoby/mindmax/internal/filetext"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/notes"
)

// fakePDF stands in for pdftotext so the test does not need poppler.
type fakePDF struct{ filetext.Tools }

func (fakePDF) Ready(m string) bool { return true }
func (f fakePDF) Extract(ctx context.Context, m string, file *os.File) (string, string, error) {
	if m == "application/pdf" {
		return "Signed lease agreement for the Pune office", "fake-pdf", nil
	}
	if strings.HasPrefix(m, "image/") {
		return "", "", errors.New("ocr failed")
	}
	return f.Tools.Extract(ctx, m, file)
}

// TestFileTextSearchIntegration covers L5 stage 1: text inside attached files is indexed on this server and found by
// keyword search for the note's owner only, within a budget, and disappears with the file or a trashed note.
func TestFileTextSearchIntegration(t *testing.T) {
	ctx, pool := disposableDB(t)
	h := &Handler{Pool: pool}
	p0 := identity.Principal{UserID: "user0", WorkspaceID: "workspace0"}
	p1 := identity.Principal{UserID: "user1", WorkspaceID: "workspace1"}
	store, err := attachments.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	files := attachments.New(pool, store)
	note := func(title string) string {
		tx, _ := pool.Begin(ctx)
		defer tx.Rollback(ctx)
		id, _, err := notes.CreateChild(ctx, tx, "user0", "workspace0", "", title, []byte(`{"type":"doc","content":[{"type":"paragraph","attrs":{"id":"`+notes.NewID()+`"}}]}`))
		if err != nil {
			t.Fatal(err)
		}
		_ = tx.Commit(ctx)
		return id
	}
	plan, lease, trashed := note("Plan"), note("Office"), note("Old")
	ingest := func(id, noteID, name, body string) {
		if _, err := files.Ingest(ctx, p0, id, noteID, name, strings.NewReader(body)); err != nil {
			t.Fatal(name, err)
		}
	}
	ingest("aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", plan, "minutes.txt", "Decision: hire two designers before शुक्रवार.")
	ingest("bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", lease, "lease.pdf", "%PDF-1.7\nbody\n%%EOF")
	ingest("cccccccc-cccc-4ccc-8ccc-cccccccccccc", trashed, "old.txt", "designers were hired last year")

	x := &filetext.Indexer{Pool: pool, Open: files.OpenBlob, Extract: fakePDF{}}
	if n, err := x.RunOnce(ctx, 10); err != nil || n != 3 {
		t.Fatalf("indexed %d %v", n, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE public.mindmax_notes SET deleted_at=CURRENT_TIMESTAMP WHERE id=$1`, trashed); err != nil {
		t.Fatal(err)
	}
	find := func(p identity.Principal, q string) []Result {
		r, err := h.Search(ctx, p, q, 20)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := find(p0, "designers"); len(r) != 1 || r[0].NoteID != plan || r[0].File != "minutes.txt" || !strings.Contains(r[0].Snippet, "\x02designers\x03") {
		t.Fatalf("a word in a text file finds its note, not the trashed one: %+v", r)
	}
	if r := find(p0, "शुक्रवार"); len(r) != 1 || r[0].NoteID != plan {
		t.Fatalf("Hindi inside a file: %+v", r)
	}
	if r := find(p0, "lease Pune"); len(r) != 1 || r[0].NoteID != lease || r[0].File != "lease.pdf" {
		t.Fatalf("a PDF's text: %+v", r)
	}
	if r := find(p1, "designers"); len(r) != 0 {
		t.Fatalf("another account must find nothing: %+v", r)
	}
	if r := find(p0, "office"); len(r) != 1 || r[0].File != "" {
		t.Fatalf("a note matching by title is listed once, as a note match: %+v", r)
	}
	if r, err := h.SearchIn(ctx, p0, "designers", 20, Scope{Project: "none"}); err != nil || len(r) != 1 {
		t.Fatalf("a project scope applies to file matches: %+v %v", r, err)
	}
	// Deleting the file deletes its text; a budget stops indexing more.
	if _, err := pool.Exec(ctx, `DELETE FROM public.mindmax_attachments WHERE id='aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa'`); err != nil {
		t.Fatal(err)
	}
	if r := find(p0, "designers"); len(r) != 0 {
		t.Fatalf("a deleted file no longer matches: %+v", r)
	}
	ingest("dddddddd-dddd-4ddd-8ddd-dddddddddddd", plan, "more.txt", "another budget line")
	x.Budget = 10
	if _, err := x.RunOnce(ctx, 10); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM public.mindmax_attachment_text WHERE attachment_id='dddddddd-dddd-4ddd-8ddd-dddddddddddd'`).Scan(&status); err != nil || status != "over_budget" {
		t.Fatalf("over the budget: %q %v", status, err)
	}
	if n, _ := x.RunOnce(ctx, 10); n != 0 {
		t.Fatalf("each file is handled once: %d", n)
	}
}
