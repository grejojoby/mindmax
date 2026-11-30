package recovery

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/notes"
)

func TestRecoveryIntegration(t *testing.T) {
	url := os.Getenv("MINDMAX_RECOVERY_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set MINDMAX_RECOVERY_TEST_DATABASE_URL to a disposable empty database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	store, err := database.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	pool := store.IdentityPool()
	var count int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("refusing nonempty public schema")
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err := pool.Exec(cleanup, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
			t.Error(err)
		}
	}()
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	tokens := []string{strings.Repeat("a", 43), strings.Repeat("b", 43)}
	for i, token := range tokens {
		u := fmt.Sprintf("recovery-user%d", i)
		ws := fmt.Sprintf("recovery-workspace%d", i)

		if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_users(id,name,email,password_salt,password_hash) VALUES($1,$1,$1||'@example.invalid','x','x')`, u); err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_workspaces(id,name) VALUES($1,$1)`, ws); err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_memberships VALUES($1,$2,'owner')`, u, ws); err != nil {
			t.Fatal(err)
		}

		sum := sha256.Sum256([]byte(token))
		if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_sessions VALUES($1,$2,$3,CURRENT_TIMESTAMP+INTERVAL '1 day')`, sum[:], u, ws); err != nil {
			t.Fatal(err)
		}
	}
	auth, err := identity.New(pool, "")
	if err != nil {
		t.Fatal(err)
	}
	recovery := auth.RequireSession(New(pool))
	ordinary := auth.RequireSession(notes.New(pool))
	req := func(method, path, body string, account int) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:9766/api/v1/"+path, strings.NewReader(body))
		r.Header.Set("Origin", "http://127.0.0.1:9766")
		r.Header.Set("Content-Type", "application/json")
		if account >= 0 {
			r.AddCookie(&http.Cookie{Name: "mindmax_session", Value: tokens[account]})
		}
		w := httptest.NewRecorder()
		h := recovery
		if strings.HasPrefix(path, "notes") {
			h = ordinary
		}
		h.ServeHTTP(w, r)
		return w
	}
	check := func(w *httptest.ResponseRecorder, status int) {
		t.Helper()
		if w.Code != status {
			t.Fatalf("status %d want %d: %s", w.Code, status, w.Body.String())
		}
	}
	id := "11111111-1111-4111-8111-111111111111"
	base := "recovery/" + id
	save := func(m, rev int, title string) string {
		return fmt.Sprintf(`{"mutationId":"22222222-2222-4222-8222-%012d","expectedRevision":%d,"title":%q,"schemaVersion":1,"content":{"type":"doc","content":[{"type":"paragraph","attrs":{"id":"77777777-7777-4777-8777-777777777777"}}]}}`, m, rev, title)
	}
	mutation := func(m, rev int) string {
		return fmt.Sprintf(`{"mutationId":"33333333-3333-4333-8333-%012d","expectedRevision":%d}`, m, rev)
	}
	check(req("PUT", "notes/"+id, save(1, 0, "first"), 0), 200)
	check(req("GET", base+"/history", "", 1), 404)
	check(req("POST", base+"/trash", mutation(1, 1), 1), 404)
	check(req("POST", base+"/restore-version", strings.TrimSuffix(mutation(1, 1), "}")+`,"revision":1}`, 1), 404)
	check(req("GET", base+"/history/1", "", 1), 404)
	check(req("GET", base+"/history/1", "", 0), 404)
	for i := 2; i <= 23; i++ {
		check(req("PUT", "notes/"+id, save(i, i-1, fmt.Sprint(i)), 0), 200)
	}
	check(req("PUT", "notes/"+id, save(23, 22, "23"), 0), 200)
	var history struct {
		Versions []notes.Summary
		Limit    int
	}
	w := req("GET", base+"/history", "", 0)
	check(w, 200)
	if json.Unmarshal(w.Body.Bytes(), &history) != nil || len(history.Versions) != 20 || history.Versions[0].Revision != 22 || history.Versions[19].Revision != 3 {
		t.Fatalf("bad history %s", w.Body.String())
	}
	check(req("GET", base+"/history/2", "", 0), 404)
	restore := strings.TrimSuffix(mutation(1, 23), "}") + `,"revision":3}`
	w = req("POST", base+"/restore-version", restore, 0)
	check(w, 200)
	check(req("POST", base+"/restore-version", restore, 0), 200)
	var response struct{ Note notes.Note }
	_ = json.Unmarshal(w.Body.Bytes(), &response)
	if response.Note.Title != "3" || response.Note.Revision != 24 {
		t.Fatal(w.Body.String())
	}
	// Corrupt retained content must never replace current valid content.
	if _, err = pool.Exec(ctx, `UPDATE public.mindmax_note_versions SET content='{"type":"unsupported"}' WHERE note_id=$1 AND revision=4`, id); err != nil {
		t.Fatal(err)
	}
	check(req("POST", base+"/restore-version", strings.TrimSuffix(mutation(2, 24), "}")+`,"revision":4}`, 0), 422)
	child := "44444444-4444-4444-8444-444444444444"
	grand := "55555555-5555-4555-8555-555555555555"
	check(req("PUT", "notes/"+child, save(1, 0, "child"), 0), 200)
	check(req("PUT", "notes/"+grand, save(1, 0, "grand"), 0), 200)
	if _, err = pool.Exec(ctx, `UPDATE public.mindmax_notes SET parent_id=$1 WHERE id=$2`, id, child); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE public.mindmax_notes SET parent_id=$1 WHERE id=$2`, child, grand); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_attachments(id,owner_id,workspace_id,note_id,name,media_type,size,storage_key,content_hash) VALUES('66666666-6666-4666-8666-666666666666','recovery-user0','recovery-workspace0',$1,'kept.txt','text/plain',1,$2,$3)`, id, "blob-"+strings.Repeat("a", 64), make([]byte, 32)); err != nil {
		t.Fatal(err)
	}
	trash := mutation(3, 24)
	w = req("POST", base+"/trash", trash, 0)
	check(w, 200)
	again := req("POST", base+"/trash", trash, 0)
	check(again, 200)
	if w.Body.String() != again.Body.String() {
		t.Fatal("trash replay differs")
	}
	check(req("GET", "notes/"+id, "", 0), 404)
	check(req("PUT", "notes/"+id, save(23, 22, "23"), 0), 404)
	check(req("GET", base+"/history", "", 0), 404)
	page := req("GET", "recovery/trash", "", 0)
	check(page, 200)
	var trashed struct {
		Notes []struct {
			notes.Summary
			DeletedAt time.Time `json:"deletedAt"`
		}
		NextCursor *string `json:"nextCursor"`
	}
	if json.Unmarshal(page.Body.Bytes(), &trashed) != nil || len(trashed.Notes) != 1 || trashed.Notes[0].ID != id || trashed.Notes[0].Revision != 25 || trashed.Notes[0].DeletedAt.IsZero() || strings.Contains(page.Body.String(), `"content"`) {
		t.Fatal("invalid trash page " + page.Body.String())
	}
	otherPage := req("GET", "recovery/trash", "", 1)
	check(otherPage, 200)
	if strings.Contains(otherPage.Body.String(), id) {
		t.Fatal("trash leaked owner")
	}

	// Sub-notes go to the trash with the note and keep their place under it (30 November 2026); only the top note is
	// listed. Before, direct sub-notes moved to the top level.
	var parent *string
	var revision int
	var gone bool
	if err = pool.QueryRow(ctx, `SELECT parent_id::text,revision,deleted_at IS NOT NULL FROM public.mindmax_notes WHERE id=$1`, child).Scan(&parent, &revision, &gone); err != nil || parent == nil || *parent != id || revision != 2 || !gone {
		t.Fatalf("child trashed in place %v %v %d %v", err, parent, revision, gone)
	}
	if err = pool.QueryRow(ctx, `SELECT parent_id::text,deleted_at IS NOT NULL FROM public.mindmax_notes WHERE id=$1`, grand).Scan(&parent, &gone); err != nil || parent == nil || *parent != child || !gone {
		t.Fatal("grandchild must go to the trash under its parent")
	}
	if strings.Contains(page.Body.String(), child) || !strings.Contains(page.Body.String(), `"subNotes":2`) {
		t.Fatal("trash lists only the top note, with its sub-note count: " + page.Body.String())
	}
	check(req("POST", base+"/restore-trash", mutation(3, 25), 0), 409)
	untrash := mutation(4, 25)
	check(req("POST", base+"/restore-trash", untrash, 0), 200)
	check(req("POST", base+"/restore-trash", untrash, 0), 200)
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_notes WHERE id = ANY($1::uuid[]) AND deleted_at IS NULL`, []string{child, grand}).Scan(&count); err != nil || count != 2 {
		t.Fatal("restoring the note brings its sub-notes back")
	}
	if err = pool.QueryRow(ctx, `SELECT parent_id::text FROM public.mindmax_notes WHERE id=$1`, child).Scan(&parent); err != nil || parent == nil || *parent != id {
		t.Fatal("restored sub-notes keep their place")
	}
	check(req("POST", base+"/trash", trash, 0), 409)
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_attachments WHERE note_id=$1`, id).Scan(&count); err != nil || count != 1 {
		t.Fatal("recovery changed file references")
	}
	var race [2]int
	var wg sync.WaitGroup
	for i := range race {
		wg.Add(1)
		go func(i int) { defer wg.Done(); race[i] = req("POST", base+"/trash", mutation(10+i, 26), 0).Code }(i)
	}
	wg.Wait()
	if !((race[0] == 200 && race[1] == 409) || (race[1] == 200 && race[0] == 409)) {
		t.Fatalf("race %v", race)
	}
	check(req("GET", "recovery/trash?unknown=x", "", 0), 400)
	check(req("GET", base+"/history?cursor=x", "", 0), 400)
	check(req("POST", base+"/trash", strings.Repeat("x", 4097), 0), 422)
	raceID := "88888888-8888-4888-8888-888888888888"
	check(req("PUT", "notes/"+raceID, save(40, 0, "race"), 0), 200)
	wg.Add(2)
	go func() { defer wg.Done(); race[0] = req("PUT", "notes/"+raceID, save(41, 1, "save winner"), 0).Code }()
	go func() { defer wg.Done(); race[1] = req("POST", "recovery/"+raceID+"/trash", mutation(42, 1), 0).Code }()
	wg.Wait()
	if !((race[0] == 200 && race[1] == 409) || (race[1] == 200 && (race[0] == 404 || race[0] == 409))) {
		t.Fatalf("save/trash race %v", race)
	}

}
