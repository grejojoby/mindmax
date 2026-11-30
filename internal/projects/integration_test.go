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
	"github.com/grejojoby/mindmax/internal/search"
	"github.com/grejojoby/mindmax/internal/sharing"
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
	shares := auth.RequireSession(&sharing.Handler{Pool: pool})
	mux.Handle("/api/v1/shares", shares)
	mux.Handle("/api/v1/shared", shares)
	mux.Handle("/api/v1/shared/", shares)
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

	// The note-to-project map for offline use (P7.5): every live note in a project, sub-notes included; personal.
	var noteMap struct {
		Notes     map[string]string `json:"notes"`
		Truncated bool              `json:"truncated"`
	}
	if code := call(0, "GET", "/api/v1/projects/note-map", "", &noteMap); code != 200 || noteMap.Truncated || noteMap.Notes[created] != alpha || noteMap.Notes[grandchild] != alpha || noteMap.Notes[loose] != alpha {
		t.Fatalf("note map: %d %+v", code, noteMap)
	}
	noteMap.Notes = nil
	call(1, "GET", "/api/v1/projects/note-map", "", &noteMap)
	if len(noteMap.Notes) != 0 {
		t.Fatalf("another account's map must be empty: %+v", noteMap.Notes)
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

	// Move mp (P7.2): the project change and who gains or loses read-only access; nothing changes.
	folder := newNote(0, "", "Shared folder")
	if _, err := pool.Exec(ctx, `INSERT INTO public.mindmax_shares(id,owner_id,workspace_id,note_id,recipient_id,include_children) VALUES($1,'user0','workspace0',$2,'user1',true)`, notes.NewID(), folder); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO public.mindmax_shares(id,owner_id,workspace_id,note_id,link_hash,include_children) VALUES($1,'user0','workspace0',$2,decode(repeat('12',32),'hex'),false)`, notes.NewID(), folder); err != nil {
		t.Fatal(err)
	}
	var mp struct {
		ProjectFrom *struct{ ID, Name string } `json:"projectFrom"`
		ProjectTo   *struct{ ID, Name string } `json:"projectTo"`
		Lost        []string                   `json:"lost"`
		Gained      []string                   `json:"gained"`
	}
	if code := call(0, "GET", "/api/v1/navigation/"+top+"/move-preview?parentId="+folder, "", &mp); code != 200 || len(mp.Gained) != 1 || mp.Gained[0] != "user1" || len(mp.Lost) != 0 || mp.ProjectTo != nil {
		t.Fatalf("preview into a shared folder (a link without sub-notes gives nothing): %d %+v", code, mp)
	}
	mp.Gained = nil
	if code := call(0, "GET", "/api/v1/navigation/"+top+"/move-preview?parentId="+created, "", &mp); code != 200 || mp.ProjectFrom != nil || mp.ProjectTo == nil || mp.ProjectTo.ID != alpha || len(mp.Gained) != 0 {
		t.Fatalf("mp into a project: %d %+v", code, mp)
	}
	if code := call(0, "GET", "/api/v1/navigation/"+created+"/move-preview?parentId="+grandchild, "", nil); code != 422 {
		t.Fatalf("mp inside itself: %d", code)
	}
	if code := call(1, "GET", "/api/v1/navigation/"+top+"/move-preview?parentId=root", "", nil); code != 404 {
		t.Fatalf("another account must not mp: %d", code)
	}
	if code := call(0, "GET", "/api/v1/navigation/"+top+"/move-preview?parentId=root&x=1", "", nil); code != 400 {
		t.Fatalf("unknown query keys: %d", code)
	}
	// A move across project and share boundaries keeps the note's id, revision and favorite.
	if _, err := pool.Exec(ctx, `UPDATE public.mindmax_notes SET favorite=true WHERE id=$1`, top); err != nil {
		t.Fatal(err)
	}
	var revBefore int64
	_ = pool.QueryRow(ctx, `SELECT revision FROM public.mindmax_notes WHERE id=$1`, top).Scan(&revBefore)
	call(0, "PATCH", "/api/v1/navigation/"+top, `{"expectedParentId":null,"parentId":"`+created+`"}`, nil)
	mp.Lost, mp.Gained = nil, nil
	call(0, "GET", "/api/v1/navigation/"+top+"/move-preview?parentId="+folder, "", &mp)
	if len(mp.Gained) != 1 || mp.ProjectFrom == nil || mp.ProjectTo != nil {
		t.Fatalf("mp out of a project: %+v", mp)
	}
	var fav bool
	var revAfter int64
	_ = pool.QueryRow(ctx, `SELECT favorite, revision FROM public.mindmax_notes WHERE id=$1`, top).Scan(&fav, &revAfter)
	if !fav || revAfter != revBefore || projectOf(top) != alpha {
		t.Fatalf("a move must keep favorite and revision: %v %d %d", fav, revBefore, revAfter)
	}
	call(0, "PATCH", "/api/v1/navigation/"+top, `{"expectedParentId":"`+created+`","parentId":null}`, nil)
	call(0, "POST", "/api/v1/projects/assign", `{"noteId":"`+top+`","projectId":null}`, nil)
	if _, err := pool.Exec(ctx, `UPDATE public.mindmax_notes SET favorite=false WHERE id=$1`, top); err != nil {
		t.Fatal(err)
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

	// Read-only project grants (P7.4).
	var grants struct {
		People []sharing.Grantee `json:"people"`
	}
	if code := call(1, "POST", "/api/v1/projects/"+alpha+"/shares", `{"recipientId":"user0"}`, nil); code != 404 {
		t.Fatalf("another account must not share the project: %d", code)
	}
	var gainPreview struct{ Lost, Gained []string }
	if code := call(0, "GET", "/api/v1/projects/assign-preview?noteId="+top+"&projectId="+alpha, "", &gainPreview); code != 200 || len(gainPreview.Gained) != 0 {
		t.Fatalf("assign preview before sharing: %d %+v", code, gainPreview)
	}
	if code := call(0, "POST", "/api/v1/projects/"+alpha+"/shares", `{"recipientId":"user0"}`, nil); code != 422 {
		t.Fatalf("sharing with yourself: %d", code)
	}
	if code := call(0, "POST", "/api/v1/projects/"+alpha+"/shares", `{"recipientId":"user1"}`, &grants); code != 200 || len(grants.People) != 1 || grants.People[0].ID != "user1" {
		t.Fatalf("grant: %d %+v", code, grants)
	}
	call(0, "POST", "/api/v1/projects/"+alpha+"/shares", `{"recipientId":"user1"}`, &grants)
	if len(grants.People) != 1 {
		t.Fatal("granting twice must keep one grant")
	}
	grantID := grants.People[0].ShareID
	if code := call(0, "GET", "/api/v1/projects/assign-preview?noteId="+top+"&projectId="+alpha, "", &gainPreview); code != 200 || len(gainPreview.Gained) != 1 || gainPreview.Gained[0] != "user1" {
		t.Fatalf("assign preview into a shared project: %d %+v", code, gainPreview)
	}
	var mp2 struct{ Lost, Gained []string }
	call(0, "GET", "/api/v1/navigation/"+top+"/move-preview?parentId="+created, "", &mp2)
	if len(mp2.Gained) != 1 {
		t.Fatalf("move preview into a shared project: %+v", mp2)
	}
	// The recipient: Shared with me, the project's notes, reading a sub-note, search; nothing outside the project.
	var mine struct {
		Shares []sharing.Share `json:"shares"`
	}
	projectEntries := func() []sharing.Share {
		mine.Shares = nil
		call(1, "GET", "/api/v1/shared", "", &mine)
		var out []sharing.Share
		for _, sh := range mine.Shares {
			if sh.Kind == "project" {
				out = append(out, sh)
			}
		}
		return out
	}
	if got := projectEntries(); len(got) != 1 || got[0].ProjectName != "Alpha 2" || got[0].ID != grantID {
		t.Fatalf("shared with me: %+v", got)
	}
	var listing struct {
		Name  string         `json:"name"`
		Notes []sharing.Item `json:"notes"`
	}
	if code := call(1, "GET", "/api/v1/shared/"+grantID+"/project", "", &listing); code != 200 || listing.Name != "Alpha 2" || len(listing.Notes) != 2 {
		t.Fatalf("shared project listing: %d %+v", code, listing)
	}
	if code := call(1, "GET", "/api/v1/shared/"+grantID+"/notes/"+grandchild, "", nil); code != 200 {
		t.Fatalf("reading a sub-note of a shared project: %d", code)
	}
	if code := call(1, "GET", "/api/v1/shared/"+grantID+"/notes/"+top, "", nil); code != 404 {
		t.Fatalf("a note outside the project must stay hidden: %d", code)
	}
	if code := call(0, "GET", "/api/v1/shared/"+grantID+"/project", "", nil); code != 404 {
		t.Fatalf("only the recipient reads through a grant: %d", code)
	}
	finder := &search.Handler{Pool: pool}
	found, err := finder.Search(ctx, identity.Principal{UserID: "user1", WorkspaceID: "workspace1"}, "alpha", 20)
	if err != nil || len(found) != 1 || found[0].NoteID != created || found[0].ShareID != grantID {
		t.Fatalf("search for the recipient: %v %+v", err, found)
	}
	// The owner's Share panel names the inherited grant.
	var panel struct {
		Project *sharing.Inherited `json:"project"`
	}
	call(0, "GET", "/api/v1/shares?noteId="+child, "", &panel)
	if panel.Project == nil || panel.Project.ProjectID != alpha || len(panel.Project.People) != 1 {
		t.Fatalf("inherited grant in the share panel: %+v", panel.Project)
	}
	// Revoking ends access at once.
	if code := call(1, "DELETE", "/api/v1/projects/"+alpha+"/shares/"+grantID, "", nil); code != 404 {
		t.Fatalf("another account must not revoke: %d", code)
	}
	if code := call(0, "DELETE", "/api/v1/projects/"+alpha+"/shares/"+grantID, "", nil); code != 200 {
		t.Fatalf("revoke: %d", code)
	}
	if code := call(1, "GET", "/api/v1/shared/"+grantID+"/notes/"+created, "", nil); code != 404 {
		t.Fatalf("a revoked grant must not read: %d", code)
	}
	if found, _ := finder.Search(ctx, identity.Principal{UserID: "user1", WorkspaceID: "workspace1"}, "alpha", 20); len(found) != 0 {
		t.Fatalf("a revoked grant must leave search: %+v", found)
	}
	// A live grant again, to check that deleting the project ends it.
	call(0, "POST", "/api/v1/projects/"+alpha+"/shares", `{"recipientId":"user1"}`, &grants)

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
	if got := projectEntries(); len(got) != 0 {
		t.Fatalf("deleting a project must end its grants: %+v", got)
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

	// Sidebar order (30 November 2026): listed projects come first in the given order, the rest follow by name;
	// another account's IDs are ignored and duplicates are refused.
	names := func() []string {
		var out struct {
			Projects []Project `json:"projects"`
		}
		call(0, "GET", "/api/v1/projects", "", &out)
		list := []string{}
		for _, pr := range out.Projects {
			list = append(list, pr.Name)
		}
		return list
	}
	order := map[string]string{}
	for _, name := range []string{"Zeta", "Mid", "Apex"} {
		id := strings.ToLower(fmt.Sprintf("%08x-0000-4000-8000-%012d", len(name), len(order)+90))
		order[name] = id
		if code := call(0, "POST", "/api/v1/projects", `{"id":"`+id+`","name":"`+name+`"}`, nil); code != 200 && code != 201 {
			t.Fatalf("create %s: %d", name, code)
		}
	}
	if got := strings.Join(names(), ","); got != "Apex,Mid,Zeta" {
		t.Fatalf("unordered projects sort by name: %s", got)
	}
	if code := call(0, "PUT", "/api/v1/projects/order", `{"ids":["`+order["Zeta"]+`","`+order["Apex"]+`","99999999-0000-4000-8000-000000000001"]}`, nil); code != 200 {
		t.Fatalf("order: %d", code)
	}
	if got := strings.Join(names(), ","); got != "Zeta,Apex,Mid" {
		t.Fatalf("ordered first, the rest by name: %s", got)
	}
	if code := call(0, "PUT", "/api/v1/projects/order", `{"ids":["`+order["Mid"]+`","`+order["Mid"]+`"]}`, nil); code != 400 {
		t.Fatalf("duplicate ids: %d", code)
	}
	if code := call(1, "PUT", "/api/v1/projects/order", `{"ids":["`+order["Mid"]+`"]}`, nil); code != 200 {
		t.Fatalf("another account's order call: %d", code)
	}
	if got := strings.Join(names(), ","); got != "Zeta,Apex,Mid" {
		t.Fatalf("another account cannot reorder these projects: %s", got)
	}

	// Nested projects (30 November 2026): placement rules, shares and archive cover the branch, delete needs a choice.
	mk := func(name string, parent *string) string {
		t.Helper()
		id := notes.NewID()
		body := `{"id":"` + id + `","name":"` + name + `"`
		if parent != nil {
			body += `,"parentId":"` + *parent + `"`
		}
		var pr Project
		if code := call(0, "POST", "/api/v1/projects", body+`}`, &pr); code != 200 || (parent != nil && (pr.ParentID == nil || *pr.ParentID != *parent)) {
			t.Fatalf("create %s: %d %+v", name, code, pr)
		}
		return id
	}
	get := func(id string) Project {
		var out struct {
			Projects []Project `json:"projects"`
		}
		call(0, "GET", "/api/v1/projects", "", &out)
		for _, pr := range out.Projects {
			if pr.ID == id {
				return pr
			}
		}
		t.Fatalf("project %s missing", id)
		return Project{}
	}
	root := mk("Root", nil)
	mid := mk("Mid", &root)
	leaf := mk("Leaf", &mid)
	if code := call(0, "PATCH", "/api/v1/projects/"+root, `{"expectedRevision":1,"parentId":"`+leaf+`"}`, nil); code != 409 {
		t.Fatalf("a project cannot move under its own descendant: %d", code)
	}
	chain := leaf
	for i := 0; i < 3; i++ {
		chain = mk(fmt.Sprintf("Deep%d", i), &chain)
	}
	if code := call(0, "POST", "/api/v1/projects", `{"id":"`+notes.NewID()+`","name":"TooDeep","parentId":"`+chain+`"}`, nil); code != 409 {
		t.Fatalf("seven levels are refused: %d", code)
	}
	if code := call(1, "POST", "/api/v1/projects", `{"id":"`+notes.NewID()+`","name":"Theirs","parentId":"`+root+`"}`, nil); code != 404 {
		t.Fatalf("another account cannot nest under this project: %d", code)
	}
	// Rule 1: a grant on Root reaches a note in Leaf; the note's move preview counts it.
	inLeaf := newNote(0, "", "Leaf note")
	call(0, "POST", "/api/v1/projects/assign", `{"noteId":"`+inLeaf+`","projectId":"`+leaf+`"}`, nil)
	if code := call(0, "POST", "/api/v1/projects/"+root+"/shares", `{"recipientId":"user1"}`, nil); code != 200 {
		t.Fatalf("grant on root: %d", code)
	}
	var change struct {
		Lost []string `json:"lost"`
	}
	if code := call(0, "GET", "/api/v1/projects/assign-preview?noteId="+inLeaf, "", &change); code != 200 || len(change.Lost) != 1 {
		t.Fatalf("leaving Leaf loses the Root grant's reader: %d %+v", code, change)
	}
	var reaches bool
	_ = pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.mindmax_notes n WHERE n.id=$1 AND n.project_id IN (SELECT public.mindmax_project_branch($2::uuid)))`, inLeaf, root).Scan(&reaches)
	if !reaches {
		t.Fatal("Root's branch must include Leaf's notes")
	}
	// Rule 3: archiving Mid archives Leaf; restoring Mid restores it.
	m := get(mid)
	if code := call(0, "PATCH", "/api/v1/projects/"+mid, fmt.Sprintf(`{"expectedRevision":%d,"archived":true}`, m.Revision), nil); code != 200 || !get(leaf).Archived || get(root).Archived {
		t.Fatalf("archive branch: %d leaf=%v root=%v", code, get(leaf).Archived, get(root).Archived)
	}
	m = get(mid)
	if code := call(0, "PATCH", "/api/v1/projects/"+mid, fmt.Sprintf(`{"expectedRevision":%d,"archived":false}`, m.Revision), nil); code != 200 || get(leaf).Archived {
		t.Fatalf("restore branch: %d", code)
	}
	// Rule 4: deleting Mid needs a choice; "lift" moves Leaf up to Root.
	m = get(mid)
	if code := call(0, "POST", "/api/v1/projects/"+mid+"/delete", fmt.Sprintf(`{"expectedRevision":%d,"contents":"unassign"}`, m.Revision), nil); code != 409 {
		t.Fatalf("delete without a sub-project choice: %d", code)
	}
	if code := call(0, "POST", "/api/v1/projects/"+mid+"/delete", fmt.Sprintf(`{"expectedRevision":%d,"contents":"unassign","subprojects":"lift"}`, m.Revision), nil); code != 200 {
		t.Fatalf("delete lifting: %d", code)
	}
	if l := get(leaf); l.ParentID == nil || *l.ParentID != root {
		t.Fatalf("Leaf moves up to Root: %+v", l)
	}
	// "delete" removes the branch: Root, Leaf and the Deep chain; their notes leave the projects.
	r := get(root)
	var gone struct {
		Projects int `json:"projects"`
	}
	if code := call(0, "POST", "/api/v1/projects/"+root+"/delete", fmt.Sprintf(`{"expectedRevision":%d,"contents":"unassign","subprojects":"delete"}`, r.Revision), &gone); code != 200 || gone.Projects != 5 {
		t.Fatalf("delete branch: %d %+v", code, gone)
	}
	var left int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_projects WHERE id = ANY($1::uuid[])`, []string{root, leaf, chain}).Scan(&left)
	var alive2 bool
	_ = pool.QueryRow(ctx, `SELECT deleted_at IS NULL AND project_id IS NULL FROM public.mindmax_notes WHERE id=$1`, inLeaf).Scan(&alive2)
	if left != 0 || !alive2 {
		t.Fatalf("branch deleted, notes kept in no project: %d %v", left, alive2)
	}
}
