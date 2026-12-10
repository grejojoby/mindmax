//go:build darwin || linux

package vault

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/grejojoby/mindmax/internal/attachments"
	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/navigation"
	"github.com/grejojoby/mindmax/internal/notes"
	"github.com/grejojoby/mindmax/internal/recovery"
)

func TestLiveFolderSetupAndWrites(t *testing.T) {
	ctx := context.Background()
	data, root := t.TempDir(), t.TempDir()
	put(t, root, "Trail.md", "---\ntags: [personal]\n---\n\n__Preserve this__\n\nFirst draft\n")
	db := database.OpenTest(t)
	service, err := NewService(data, root)
	if err != nil {
		t.Fatal(err)
	}
	db.SetCommitHook(service.Commit)
	auth, err := identity.New(db, "")
	if err != nil {
		t.Fatal(err)
	}
	auth.WithFolderSetup(service)
	nt := notes.New(db).WithFileConflicts(func(ctx context.Context, p identity.Principal, c *notes.FileConflict) (notes.Note, error) {
		return service.AcceptConflict(ctx, db, p, c)
	})
	mux := http.NewServeMux()
	mux.Handle("/api/v1/notes/", auth.RequireSession(nt))
	mux.Handle("/api/v1/navigation/", auth.RequireSession(navigation.New(db)))
	mux.Handle("/api/v1/recovery/", auth.RequireSession(recovery.New(db)))
	files, err := attachments.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	mux.Handle("/api/v1/attachments/", auth.RequireFileSession(attachments.New(db, files).WithFolderFiles(func(key string) (*os.File, error) {
		return service.OpenAttachment(ctx, db, key)
	})))
	mux.Handle("/", auth)
	var cookie *http.Cookie
	call := func(method, path string, body any, code int) *httptest.ResponseRecorder {
		t.Helper()
		payload := ""
		if body != nil {
			if raw, ok := body.(string); ok {
				payload = raw
			} else {
				raw, err := json.Marshal(body)
				if err != nil {
					t.Fatal(err)
				}
				payload = string(raw)
			}
		}
		req := httptest.NewRequest(method, "http://127.0.0.1:9766"+path, strings.NewReader(payload))
		req.Header.Set("Origin", "http://127.0.0.1:9766")
		req.Header.Set("Content-Type", "application/json")
		if method == "PUT" && strings.HasPrefix(path, "/api/v1/attachments/") {
			req.Header.Set("Content-Type", "application/octet-stream")
			req.Header.Set("X-Filename", "Agenda.txt")
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, code, w.Body.String())
		}
		return w
	}
	setup := map[string]string{"name": "Fixture", "email": "fixture@example.invalid", "password": "disposable password for vault tests", "workspaceName": "Folder", "notesFolder": "/"}
	call("POST", "/api/v1/setup", setup, 422)
	setup["notesFolder"] = root
	created := call("POST", "/api/v1/setup", setup, 201)
	cookie = created.Result().Cookies()[0]

	var imported string
	if err := db.QueryRow(ctx, `SELECT id FROM mindmax_notes WHERE title='Trail'`).Scan(&imported); err != nil {
		t.Fatal(err)
	}
	extract := func(rec *httptest.ResponseRecorder) notes.Note {
		t.Helper()
		var out struct{ Note notes.Note }
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.Note
	}
	update := func(id string, rev int64, title string, doc json.RawMessage, status int) notes.Note {
		t.Helper()
		return extract(call("PUT", "/api/v1/notes/"+id, map[string]any{"expectedRevision": rev, "mutationId": notes.NewID(),
			"title": title, "schemaVersion": 1, "content": doc}, status))
	}
	textDoc := func(text string) json.RawMessage {
		raw, err := json.Marshal(map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "attrs": map[string]string{"id": notes.NewID()},
			"content": []any{map[string]string{"type": "text", "text": text}}}}})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	note := extract(call("GET", "/api/v1/notes/"+imported, nil, 200))
	note = update(imported, note.Revision, "Trail", json.RawMessage(strings.Replace(string(note.Content), "First draft", "Edited draft", 1)), 200)
	raw, err := os.ReadFile(filepath.Join(root, "Trail.md"))
	if err != nil || !strings.Contains(string(raw), "tags: [personal]") || !strings.Contains(string(raw), "__Preserve this__\n\nEdited draft") {
		t.Fatalf("rewrite: %q, %v", raw, err)
	}
	put(t, root, "Trail.md", "This is from another editor.\n")
	call("POST", "/api/v1/recovery/"+imported+"/restore-version", map[string]any{
		"mutationId": notes.NewID(), "expectedRevision": note.Revision, "revision": 1,
	}, 409)
	assertFile(t, root, "Trail.md", "This is from another editor.\n")
	outside := update(imported, note.Revision, "Trail", textDoc("Mindmax draft"), 409)
	if outside.FileConflictDraft == "" || !strings.Contains(string(outside.Content), "another editor") {
		t.Fatalf("outside conflict: %+v", outside)
	}
	assertFile(t, root, "Trail.md", "This is from another editor.\n")
	markdownContains(t, root, outside.FileConflictDraft, "Mindmax draft")

	history := "/api/v1/recovery/" + imported + "/history"
	if got := call("GET", history, nil, 200).Body.String(); !strings.Contains(got, `"revision":1`) || !strings.Contains(got, `"revision":2`) {
		t.Fatalf("editor and rejected-save baseline: %s", got)
	}
	call("POST", "/api/v1/recovery/"+imported+"/restore-version", map[string]any{
		"mutationId": notes.NewID(), "expectedRevision": outside.Revision, "revision": 2,
		"block": map[string]any{"from": 0, "at": 1, "replace": false},
	}, 200)
	markdownContains(t, root, "Trail.md", "another editor")
	markdownContains(t, root, "Trail.md", "Preserve this")
	if got := call("GET", history, nil, 200).Body.String(); !strings.Contains(got, `"source":"outside"`) {
		t.Fatalf("missing outside version: %s", got)
	}

	child := notes.NewID()
	update(child, 0, "Child", textDoc("Child text"), 200)
	call("PATCH", "/api/v1/navigation/"+child, map[string]any{"expectedParentId": nil, "parentId": imported}, 200)
	markdownContains(t, root, "Trail/index.md", "another editor")
	markdownContains(t, root, "Trail/Child.md", "Child text")

	linkID := notes.NewID()
	linkDoc := json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","attrs":{"id":"` + notes.NewID() + `"},"content":[{"type":"text","text":"child","marks":[{"type":"link","attrs":{"href":"#note=` + child + `"}}]}]}]}`)
	update(linkID, 0, "Reference", linkDoc, 200)
	markdownContains(t, root, "Reference.md", "[child](Trail/Child.md)")
	childNote := extract(call("GET", "/api/v1/notes/"+child, nil, 200))
	update(child, childNote.Revision, "New child", childNote.Content, 200)
	markdownContains(t, root, "Reference.md", "[child](Trail/New%20child.md)")
	markdownContains(t, root, "Trail/New child.md", "Child text")

	assetID := notes.NewID()
	call("PUT", "/api/v1/attachments/"+assetID+"?noteId="+child, "Agenda for the week\n", 200)
	assertFile(t, root, "Trail/_attachments/Agenda.txt", "Agenda for the week\n")
	markdownContains(t, root, "Trail/New child.md", "_attachments/Agenda.txt")

	meeting := notes.NewID()
	if _, err := db.Exec(ctx, `INSERT INTO mindmax_meetings(id,owner_id,workspace_id,title,source,note_id)
		SELECT ?,owner_id,workspace_id,'Weekly sync','upload',? FROM mindmax_notes WHERE id=?`, meeting, child, child); err != nil {
		t.Fatal(err)
	}
	current := extract(call("GET", "/api/v1/notes/"+child, nil, 200))
	var meetingDoc struct {
		Type    string            `json:"type"`
		Content []json.RawMessage `json:"content"`
	}
	if err := json.Unmarshal(current.Content, &meetingDoc); err != nil {
		t.Fatal(err)
	}
	meetingDoc.Content = append(meetingDoc.Content, json.RawMessage(`{"type":"meetingBlock","attrs":{"meetingId":"`+meeting+`"}}`))
	call("PUT", "/api/v1/notes/"+child, map[string]any{"expectedRevision": current.Revision, "mutationId": notes.NewID(),
		"title": current.Title, "schemaVersion": 2, "content": meetingDoc}, 200)
	markdownContains(t, root, "Trail/New child.md", "files: _attachments/Weekly sync")
	audio := "example audio bytes"
	sum := sha256.Sum256([]byte(audio))
	put(t, data, "meetings/c-"+meeting+"-0-0", audio)
	if _, err := db.Exec(ctx, `INSERT INTO mindmax_meeting_chunks(meeting_id,part,idx,size,sha256) VALUES(?,0,0,?,?)`, meeting, len(audio), sum[:]); err != nil {
		t.Fatal(err)
	}
	audioStore, err := service.OpenMeetingAudio(ctx, db, meeting)
	if err != nil {
		t.Fatal(err)
	}
	got, err := audioStore.ReadFile("c-" + meeting + "-0-0")
	audioStore.Close()
	if err != nil || string(got) != audio {
		t.Fatalf("meeting audio: %q, %v", got, err)
	}

	parent := extract(call("GET", "/api/v1/notes/"+imported, nil, 200))
	trash := call("POST", "/api/v1/recovery/"+imported+"/trash", map[string]any{"mutationId": notes.NewID(), "expectedRevision": parent.Revision}, 200)
	trashed := extract(trash)
	markdownContains(t, root, ".mindmax/trash/"+imported+"/note/New child.md", "Child text")
	assertFile(t, root, ".mindmax/trash/"+imported+"/note/_attachments/Agenda.txt", "Agenda for the week\n")
	rebuild := database.OpenTest(t)
	for _, query := range []string{
		"INSERT INTO mindmax_users(id,name,email,password_salt,password_hash) VALUES('owner','Owner','owner@example.invalid',x'01',x'01')",
		"INSERT INTO mindmax_workspaces(id,name) VALUES('workspace','Workspace')",
		"INSERT INTO mindmax_memberships VALUES('owner','workspace','owner')",
	} {
		if _, err := rebuild.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	v, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	if err := v.BuildIndex(ctx, rebuild, "owner", "workspace"); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := rebuild.QueryRow(ctx, `SELECT count(*) FROM mindmax_notes n JOIN mindmax_vault_attachments a
		ON a.path LIKE '%/Agenda.txt' JOIN mindmax_meeting_chunks c ON c.meeting_id=?
		WHERE n.id=? AND n.parent_id=? AND n.deleted_at IS NOT NULL`, meeting, child, imported).Scan(&count); err != nil || count != 1 {
		t.Fatalf("rebuilt subtree and assets: %d, %v", count, err)
	}

	call("POST", "/api/v1/recovery/"+imported+"/restore-trash", map[string]any{"mutationId": notes.NewID(), "expectedRevision": trashed.Revision}, 200)
	markdownContains(t, root, "Trail/New child.md", "Child text")
	if download := call("GET", "/api/v1/attachments/"+assetID, nil, 200); download.Body.String() != "Agenda for the week\n" {
		t.Fatal(download.Body.String())
	}
}

func markdownContains(t *testing.T, root, path, text string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, path))
	if err != nil || !strings.Contains(string(raw), text) {
		t.Fatalf("%s: %q (%v), want %q", path, raw, err, text)
	}
}

func TestRecoverUncommittedFolderOperation(t *testing.T) {
	v, root := fixture(t)
	put(t, root, "Before.md", "Old bytes\n")
	j, err := v.startJournal("fixture-namespace", "")
	if err != nil {
		t.Fatal(err)
	}
	before, err := digest(v.root, "Before.md")
	if err != nil {
		t.Fatal(err)
	}
	if err := j.rename("Before.md", "After.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := j.save("After.md", &before, []byte("Old bytes\n"), []byte("Proposed bytes\n")); err != nil {
		t.Fatal(err)
	}
	// The filesystem operations finished before the process lost its
	// transaction. The committed SQLite marker will still be empty.
	if err := v.recoverJournals(filepath.Join(operations, "fixture-namespace"), ""); err != nil {
		t.Fatal(err)
	}
	assertFile(t, root, "Before.md", "Old bytes\n")
	if _, err := os.Stat(filepath.Join(root, "After.md")); !os.IsNotExist(err) {
		t.Fatalf("unexpected published path: %v", err)
	}
}
