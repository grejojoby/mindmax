package projects

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/navigation"
	"github.com/grejojoby/mindmax/internal/notes"
)

func TestProjectsIntegration(t *testing.T) {
	url := os.Getenv("MINDMAX_PROJECTS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set MINDMAX_PROJECTS_TEST_DATABASE_URL to a disposable empty database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	store, err := database.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	pool := store.IdentityPool()
	var count int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("refusing a nonempty public schema (%d, %v)", count, err)
	}
	defer func() {
		c, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if _, err := pool.Exec(c, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
			t.Error(err)
		}
	}()
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	tokens := []string{strings.Repeat("a", 43), strings.Repeat("b", 43)}
	for i, token := range tokens {
		u, ws := fmt.Sprintf("user%d", i), fmt.Sprintf("workspace%d", i)
		sum := sha256.Sum256([]byte(token))
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO public.mindmax_users(id,name,email,password_salt,password_hash) VALUES($1,$1,$2,'x','x')`, []any{u, u + "@example.invalid"}},
			{`INSERT INTO public.mindmax_workspaces(id,name) VALUES($1,$1)`, []any{ws}},
			{`INSERT INTO public.mindmax_memberships VALUES($1,$2,'owner')`, []any{u, ws}},
			{`INSERT INTO public.mindmax_sessions VALUES($1,$2,$3,CURRENT_TIMESTAMP+INTERVAL '1 day')`, []any{sum[:], u, ws}},
		} {
			if _, err = pool.Exec(ctx, q.sql, q.args...); err != nil {
				t.Fatal(err)
			}
		}
	}
	auth, err := identity.New(pool, "")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	projectRoutes := (&Handler{Pool: pool}).Routes(auth.RequireSession)
	mux.Handle("/api/v1/projects", projectRoutes)
	mux.Handle("/api/v1/projects/", projectRoutes)
	mux.Handle("/api/v1/notes/", auth.RequireSession(notes.New(pool)))
	nav := auth.RequireSession(navigation.New(pool))
	mux.Handle("/api/v1/navigation", nav)
	mux.Handle("/api/v1/navigation/", nav)
	call := func(account int, method, path, body string, out any) int {
		t.Helper()
		r := httptest.NewRequest(method, "http://127.0.0.1:9766"+path, strings.NewReader(body))
		r.Header.Set("Origin", "http://127.0.0.1:9766")
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: "mindmax_session", Value: tokens[account]})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
			}
		}
		return w.Code
	}
	newNote := func(account int, parent, title string) string {
		t.Helper()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		id, _, err := notes.CreateChild(ctx, tx, fmt.Sprintf("user%d", account), fmt.Sprintf("workspace%d", account), parent, title, json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","attrs":{"id":"`+notes.NewID()+`"}}]}`))
		if err != nil || tx.Commit(ctx) != nil {
			t.Fatal(err)
		}
		return id
	}
	projectOf := func(id string) string {
		t.Helper()
		var project *string
		if err := pool.QueryRow(ctx, `SELECT project_id::text FROM public.mindmax_notes WHERE id=$1`, id).Scan(&project); err != nil {
			t.Fatal(err)
		}
		if project == nil {
			return ""
		}
		return *project
	}

	// Create is idempotent on the id; a different name for the same id conflicts; names are checked.
	alpha := notes.NewID()
	var pr Project
	if code := call(0, "POST", "/api/v1/projects", `{"id":"`+alpha+`","name":"  Alpha  "}`, &pr); code != 200 || pr.Name != "Alpha" || pr.Revision != 1 || pr.Archived {
		t.Fatalf("create: %d %+v", code, pr)
	}
	if code := call(0, "POST", "/api/v1/projects", `{"id":"`+alpha+`","name":"Alpha"}`, &pr); code != 200 || pr.ID != alpha {
		t.Fatalf("repeated create must return the project: %d", code)
	}
	if code := call(0, "POST", "/api/v1/projects", `{"id":"`+alpha+`","name":"Other"}`, nil); code != 409 {
		t.Fatalf("same id, other name: %d", code)
	}
	if code := call(1, "POST", "/api/v1/projects", `{"id":"`+alpha+`","name":"Alpha"}`, nil); code != 409 {
		t.Fatalf("another account reusing the id must conflict without seeing it: %d", code)
	}
	for _, name := range []string{`""`, `"   "`, `"` + strings.Repeat("x", 201) + `"`, `"a\u0007b"`} {
		if code := call(0, "POST", "/api/v1/projects", `{"id":"`+notes.NewID()+`","name":`+name+`}`, nil); code != 400 {
			t.Fatalf("name %s: %d", name, code)
		}
	}
	beta := notes.NewID()
	call(0, "POST", "/api/v1/projects", `{"id":"`+beta+`","name":"beta"}`, nil)

	// Notes: a new note can start in a project; sub-notes follow their top-level note.
	content := `{"type":"doc","content":[{"type":"paragraph","attrs":{"id":"` + notes.NewID() + `"}}]}`
	created := notes.NewID()
	var saved map[string]any
	if code := call(0, "PUT", "/api/v1/notes/"+created, `{"mutationId":"`+notes.NewID()+`","expectedRevision":0,"title":"In alpha","schemaVersion":1,"content":`+content+`,"projectId":"`+alpha+`"}`, &saved); code != 200 && code != 201 {
		t.Fatalf("create note in project: %d %v", code, saved)
	}
	if projectOf(created) != alpha {
		t.Fatal("a note created with projectId must be in the project")
	}
	other := notes.NewID()
	call(1, "PUT", "/api/v1/notes/"+other, `{"mutationId":"`+notes.NewID()+`","expectedRevision":0,"title":"Theirs","schemaVersion":1,"content":`+content+`,"projectId":"`+alpha+`"}`, nil)
	if projectOf(other) != "" {
		t.Fatal("another person's project must not be usable")
	}
	child := newNote(0, created, "Child")
	grandchild := newNote(0, child, "Grandchild")
	if projectOf(child) != alpha || projectOf(grandchild) != alpha {
		t.Fatal("sub-notes must inherit the project")
	}
	loose := newNote(0, "", "Loose")
	if code := call(0, "POST", "/api/v1/projects/assign", `{"noteId":"`+child+`","projectId":"`+beta+`"}`, nil); code != 409 {
		t.Fatalf("a sub-note cannot change project alone: %d", code)
	}
	if code := call(0, "POST", "/api/v1/projects/assign", `{"noteId":"`+loose+`","projectId":"`+beta+`"}`, nil); code != 200 || projectOf(loose) != beta {
		t.Fatalf("assign: %d", code)
	}
	if code := call(1, "POST", "/api/v1/projects/assign", `{"noteId":"`+loose+`","projectId":null}`, nil); code != 404 || projectOf(loose) != beta {
		t.Fatalf("another account must not move the note: %d", code)
	}
	if code := call(1, "POST", "/api/v1/projects/assign", `{"noteId":"`+other+`","projectId":"`+alpha+`"}`, nil); code != 404 {
		t.Fatalf("another account must not use the project: %d", code)
	}
	// Moving a note under another note puts it (and its sub-notes) in that note's project.
	var moved map[string]any
	if code := call(0, "PATCH", "/api/v1/navigation/"+loose, `{"expectedParentId":null,"parentId":"`+created+`"}`, &moved); code != 200 {
		t.Fatalf("move: %d %v", code, moved)
	}
	if projectOf(loose) != alpha {
		t.Fatal("a moved note must follow its new parent's project")
	}
	if code := call(0, "PATCH", "/api/v1/navigation/"+loose, `{"expectedParentId":"`+created+`","parentId":null}`, nil); code != 200 || projectOf(loose) != alpha {
		t.Fatalf("a note moved to the top level keeps its project: %d", code)
	}

	// The navigation tree filters top-level notes by project.
	var tree struct {
		Items []struct {
			ID        string  `json:"id"`
			ProjectID *string `json:"projectId"`
		} `json:"items"`
	}
	top := newNote(0, "", "No project note")
	if code := call(0, "GET", "/api/v1/navigation?project="+alpha, "", &tree); code != 200 {
		t.Fatalf("tree: %d", code)
	}
	ids := map[string]bool{}
	for _, it := range tree.Items {
		ids[it.ID] = true
	}
	if !ids[created] || !ids[loose] || ids[top] {
		t.Fatalf("project filter: %v", ids)
	}
	tree.Items = nil
	call(0, "GET", "/api/v1/navigation?project=none", "", &tree)
	ids = map[string]bool{}
	for _, it := range tree.Items {
		ids[it.ID] = true
	}
	if !ids[top] || ids[created] {
		t.Fatalf("no-project filter: %v", ids)
	}

	// Update needs the current revision; archive hides a project from new notes.
	if code := call(0, "PATCH", "/api/v1/projects/"+alpha, `{"expectedRevision":1,"name":"Alpha 2"}`, &pr); code != 200 || pr.Revision != 2 || pr.Name != "Alpha 2" {
		t.Fatalf("rename: %d %+v", code, pr)
	}
	var conflict struct {
		Code    string  `json:"code"`
		Project Project `json:"project"`
	}
	if code := call(0, "PATCH", "/api/v1/projects/"+alpha, `{"expectedRevision":1,"archived":true}`, &conflict); code != 409 || conflict.Code != "changed" || conflict.Project.Revision != 2 {
		t.Fatalf("stale update: %d %+v", code, conflict)
	}
	if code := call(1, "PATCH", "/api/v1/projects/"+alpha, `{"expectedRevision":2,"name":"Stolen"}`, nil); code != 404 {
		t.Fatalf("another account must not rename: %d", code)
	}
	call(0, "PATCH", "/api/v1/projects/"+beta, `{"expectedRevision":1,"archived":true}`, &pr)
	if !pr.Archived {
		t.Fatal("archive")
	}
	if code := call(0, "POST", "/api/v1/projects/assign", `{"noteId":"`+top+`","projectId":"`+beta+`"}`, nil); code != 409 {
		t.Fatalf("an archived project takes no notes: %d", code)
	}
	archivedNote := notes.NewID()
	call(0, "PUT", "/api/v1/notes/"+archivedNote, `{"mutationId":"`+notes.NewID()+`","expectedRevision":0,"title":"x","schemaVersion":1,"content":`+content+`,"projectId":"`+beta+`"}`, nil)
	if projectOf(archivedNote) != "" {
		t.Fatal("a new note must not land in an archived project")
	}
	var list struct {
		Projects []Project `json:"projects"`
	}
	call(0, "GET", "/api/v1/projects", "", &list)
	if len(list.Projects) != 2 || list.Projects[0].Name != "Alpha 2" || list.Projects[0].NoteCount != 4 {
		t.Fatalf("list: %+v", list.Projects)
	}
	list.Projects = nil
	call(1, "GET", "/api/v1/projects", "", &list)
	if len(list.Projects) != 0 {
		t.Fatal("projects are personal")
	}

	// Delete: preview, then keep the notes (unassign) or trash them deepest first.
	var preview Preview
	if code := call(0, "GET", "/api/v1/projects/"+alpha+"/delete-preview", "", &preview); code != 200 || preview.Project.NoteCount != 4 || len(preview.Titles) != 2 {
		t.Fatalf("preview: %d %+v", code, preview)
	}
	if code := call(1, "GET", "/api/v1/projects/"+alpha+"/delete-preview", "", nil); code != 404 {
		t.Fatalf("another account must not preview: %d", code)
	}
	if code := call(0, "POST", "/api/v1/projects/"+alpha+"/delete", `{"expectedRevision":2}`, nil); code != 400 {
		t.Fatalf("delete needs a choice: %d", code)
	}
	if code := call(0, "POST", "/api/v1/projects/"+alpha+"/delete", `{"expectedRevision":1,"contents":"trash"}`, nil); code != 409 {
		t.Fatalf("stale delete: %d", code)
	}
	if code := call(1, "POST", "/api/v1/projects/"+alpha+"/delete", `{"expectedRevision":2,"contents":"trash"}`, nil); code != 404 {
		t.Fatalf("another account must not delete: %d", code)
	}
	var deleted struct {
		Notes int `json:"notes"`
	}
	if code := call(0, "POST", "/api/v1/projects/"+alpha+"/delete", `{"expectedRevision":2,"contents":"trash"}`, &deleted); code != 200 || deleted.Notes != 4 {
		t.Fatalf("delete with trash: %d %+v", code, deleted)
	}
	var trashed int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_notes WHERE id = ANY($1::uuid[]) AND deleted_at IS NOT NULL AND project_id IS NULL`, []string{created, child, grandchild, loose}).Scan(&trashed)
	if trashed != 4 {
		t.Fatalf("every note of the project must be in the Trash, found %d", trashed)
	}
	if code := call(0, "POST", "/api/v1/projects/"+alpha+"/delete", `{"expectedRevision":2,"contents":"trash"}`, nil); code != 404 {
		t.Fatalf("a deleted project is gone: %d", code)
	}
	call(0, "PATCH", "/api/v1/projects/"+beta, `{"expectedRevision":2,"archived":false}`, &pr)
	call(0, "POST", "/api/v1/projects/assign", `{"noteId":"`+top+`","projectId":"`+beta+`"}`, nil)
	if code := call(0, "POST", "/api/v1/projects/"+beta+"/delete", `{"expectedRevision":3,"contents":"unassign"}`, &deleted); code != 200 || deleted.Notes != 1 {
		t.Fatalf("delete keeping notes: %d %+v", code, deleted)
	}
	var alive bool
	_ = pool.QueryRow(ctx, `SELECT deleted_at IS NULL AND project_id IS NULL FROM public.mindmax_notes WHERE id=$1`, top).Scan(&alive)
	if !alive {
		t.Fatal("kept notes must stay, in no project")
	}
}
