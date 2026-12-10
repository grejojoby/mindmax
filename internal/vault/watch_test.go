//go:build darwin || linux

package vault

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
)

func TestWatchIndexesStableOutsideChanges(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	root := t.TempDir()
	const id = "11111111-1111-4111-8111-111111111111"
	const heading = "---\nmindmax-id: " + id + "\n---\n\n"
	put(t, root, "Original.md", heading+"Before\n")
	put(t, root, "Without ID.md", "Unaffected\n")
	db := database.OpenTest(t)
	s, err := NewService(t.TempDir(), root)
	if err != nil {
		t.Fatal(err)
	}
	db.SetCommitHook(s.Commit)
	auth, err := identity.New(db, "")
	if err != nil {
		t.Fatal(err)
	}
	cfg := auth.WithFolderSetup(s)
	setup := httptest.NewRequest("POST", "http://127.0.0.1:9766/api/v1/setup", strings.NewReader(`{"name":"Fixture","email":"watch@example.invalid","password":"disposable folder watcher password","workspaceName":"Folder"}`))
	setup.Header.Set("Origin", "http://127.0.0.1:9766")
	setup.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	cfg.ServeHTTP(response, setup)
	if response.Code != 201 {
		t.Fatalf("setup: %d %s", response.Code, response.Body.String())
	}
	cookie := response.Result().Cookies()[0]
	activity := auth.RequireSession(Activity(db))
	readActivity := func(note string) string {
		t.Helper()
		path := "/api/v1/notes-folder/activity"
		if note != "" {
			path += "?noteId=" + note + "&revision=1"
		}
		r := httptest.NewRequest("GET", "http://127.0.0.1:9766"+path, nil)
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		activity.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("activity: %d", w.Code)
		}
		return w.Body.String()
	}
	var withoutID string
	if err := db.QueryRow(ctx, `SELECT id FROM mindmax_notes WHERE title='Without ID'`).Scan(&withoutID); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	report := make(chan error, 16)
	go func() {
		defer close(done)
		s.Watch(ctx, db, func(err error) {
			select {
			case report <- err:
			default:
			}
		})
	}()
	defer func() { cancel(); <-done }()

	// Observe an incomplete write, then finish it before the quiet period.
	put(t, root, "Original.md", heading+"Incomplete")
	time.Sleep(350 * time.Millisecond)
	if body := readActivity(id); strings.Contains(body, "Incomplete") {
		t.Fatal(body)
	}
	put(t, root, "Original.md", heading+"Complete outside edit\n")
	awaitFolder(t, func() bool { return strings.Contains(readActivity(id), "Complete outside edit") })
	assertFile(t, root, "Original.md", heading+"Complete outside edit\n")
	var previous string
	if err := db.QueryRow(ctx, `SELECT content FROM mindmax_note_versions WHERE note_id=? AND revision=1`, id).Scan(&previous); err != nil || !strings.Contains(previous, "Before") {
		t.Fatalf("previous watched version: %q %v", previous, err)
	}
	// A rewrite with a different Markdown spelling and generated block IDs keeps the same history.
	put(t, root, "Original.md", heading+"Complete outside edit\n\n")
	awaitFolder(t, func() bool { return strings.Contains(readActivity(id), `"revision":3`) })
	var duplicate int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM mindmax_note_versions WHERE note_id=?`, id).Scan(&duplicate); err != nil || duplicate != 1 {
		t.Fatalf("formatting-only rewrite added a snapshot: %d %v", duplicate, err)
	}

	// A conflict copy that sorts before the original keeps an independent ID.
	put(t, root, "A (conflicted copy).md", heading+"Sync conflict body\n")
	awaitFolder(t, func() bool {
		var copyID, kind string
		if err := db.QueryRow(ctx, `SELECT note_id,disk_conflict FROM mindmax_vault_notes WHERE path='A (conflicted copy).md'`).Scan(&copyID, &kind); err != nil {
			return false
		}
		return copyID != id && kind == "copy"
	})
	put(t, root, ".git/Never.md", "ignored\n")
	put(t, root, "File.md.tmp", "ignored\n")
	if err := os.Mkdir(filepath.Join(root, "New project"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "Original.md"), filepath.Join(root, "New project", "Moved.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "Without ID.md"), filepath.Join(root, "New project", "Plain.md")); err != nil {
		t.Fatal(err)
	}
	awaitFolder(t, func() bool {
		var moved, plain string
		err := db.QueryRow(ctx, `SELECT coalesce((SELECT path FROM mindmax_vault_notes WHERE note_id=?),''),
			coalesce((SELECT path FROM mindmax_vault_notes WHERE note_id=?),'')`, id, withoutID).Scan(&moved, &plain)
		return err == nil && moved == "New project/Moved.md" && plain == "New project/Plain.md"
	})
	if err := os.Remove(filepath.Join(root, "New project", "Moved.md")); err != nil {
		t.Fatal(err)
	}
	awaitFolder(t, func() bool { return strings.Contains(readActivity(id), `"removed":true`) })
	put(t, root, "New project/Moved.md", heading+"Back from sync\n")
	awaitFolder(t, func() bool { return strings.Contains(readActivity(id), "Back from sync") })
	put(t, root, "Git.md", "<<<<<<< HEAD\nFirst choice\n=======\nSecond choice\n>>>>>>> incoming\n")
	awaitFolder(t, func() bool {
		var readOnly bool
		var kind string
		return db.QueryRow(ctx, `SELECT is_read_only,disk_conflict FROM mindmax_vault_notes WHERE path='Git.md'`).Scan(&readOnly, &kind) == nil && readOnly && kind == "merge"
	})
	var ignored int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM mindmax_notes WHERE title IN ('Never','File.md')`).Scan(&ignored); err != nil || ignored != 0 {
		t.Fatalf("temporary files: %d %v", ignored, err)
	}
	select {
	case err := <-report:
		t.Fatal(err)
	default:
	}
}

func awaitFolder(t *testing.T, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		if ready() {
			return
		}
		time.Sleep(80 * time.Millisecond)
	}
	t.Fatal("folder change did not arrive")
}

func TestReconcileRejectsChangedObservation(t *testing.T) {
	ctx := context.Background()
	v, root := fixture(t)
	db := database.OpenTest(t)
	for _, query := range []string{
		"INSERT INTO mindmax_users(id,name,email,password_salt,password_hash) VALUES('owner','Owner','owner@example.invalid',x'01',x'01')",
		"INSERT INTO mindmax_workspaces(id,name) VALUES('workspace','Workspace')",
		"INSERT INTO mindmax_memberships VALUES('owner','workspace','owner')",
	} {
		if _, err := db.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	put(t, root, "Note.md", "First\n")
	s, err := NewService(t.TempDir(), root)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Write(ctx, func(tx *database.Tx) error { return s.Configure(ctx, tx, "owner", "workspace", root) }); err != nil {
		t.Fatal(err)
	}
	stable, err := v.manifest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	put(t, root, "Note.md", "Second\n")
	configured, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.reconcile(ctx, db, configured, stable, nil); !errors.Is(err, ErrOutsideChange) {
		t.Fatalf("stale scan: %v", err)
	}
	var rev int
	if err := db.QueryRow(ctx, `SELECT revision FROM mindmax_notes`).Scan(&rev); err != nil || rev != 1 {
		t.Fatalf("stale scan committed: %d %v", rev, err)
	}
	if mergeConflict([]byte("```text\n<<<<<<< HEAD\n=======\n>>>>>>> upstream\n```\n")) {
		t.Fatal("a fenced example is not a merge conflict")
	}
}
