package notes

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
)

func TestNotesIntegration(t *testing.T) {
	databaseURL := os.Getenv("MINDMAX_NOTES_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set MINDMAX_NOTES_TEST_DATABASE_URL to a disposable empty database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	store, err := database.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	pool := store.IdentityPool()
	var count int
	if err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public')+(SELECT count(*) FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public')+(SELECT count(*) FROM pg_catalog.pg_type t JOIN pg_catalog.pg_namespace n ON n.oid=t.typnamespace WHERE n.nspname='public')`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("refusing nonempty public schema")
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err := pool.Exec(cleanup, `DROP FUNCTION IF EXISTS public.mindmax_record_note_change() CASCADE; DROP TABLE IF EXISTS public.mindmax_meeting_jobs,public.mindmax_meeting_chunks,public.mindmax_meetings,public.mindmax_meeting_settings,public.mindmax_sync_changes,public.mindmax_sync_counters,public.mindmax_note_versions,public.mindmax_attachments,public.mindmax_notes,public.mindmax_sessions,public.mindmax_auth_limits,public.mindmax_memberships,public.mindmax_workspaces,public.mindmax_users,public.mindmax_installation,public.mindmax_metadata,public.mindmax_schema_migrations`); err != nil {
			t.Error(err)
		}
	}()
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	tokens := []string{strings.Repeat("a", 43), strings.Repeat("b", 43)}
	for i, token := range tokens {
		u := fmt.Sprintf("user%d", i)
		ws := fmt.Sprintf("workspace%d", i)
		if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_users(id,name,email,password_salt,password_hash) VALUES($1,$1,$2,'x','x')`, u, u+"@example.invalid"); err != nil {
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
	handler := auth.RequireSession(New(pool))
	request := func(method, path, body string, account int) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:9766/api/v1/notes"+path, strings.NewReader(body))
		r.Header.Set("Origin", "http://127.0.0.1:9766")
		r.Header.Set("Content-Type", "application/json")
		if account >= 0 {
			r.AddCookie(&http.Cookie{Name: "mindmax_session", Value: tokens[account]})
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	assert := func(w *httptest.ResponseRecorder, status int) {
		t.Helper()
		if w.Code != status {
			t.Fatalf("status %d want %d: %s", w.Code, status, w.Body.String())
		}
	}
	id := "11111111-1111-4111-8111-111111111111"
	payload := func(mutation int, revision int, title string) string {
		return fmt.Sprintf(`{"mutationId":"22222222-2222-4222-8222-%012d","expectedRevision":%d,"title":%q,"schemaVersion":1,"content":{"type":"doc","content":[{"type":"paragraph","attrs":{"id":"33333333-3333-4333-8333-333333333333"},"content":[{"type":"text","text":"हिन्दी"}]}]}}`, mutation, revision, title)
	}
	assert(request("GET", "", "", -1), 401)
	created := request("PUT", "/"+id, payload(1, 0, "First"), 0)
	assert(created, 200)
	retry := request("PUT", "/"+id, payload(1, 0, "First"), 0)
	assert(retry, 200)
	if retry.Body.String() != created.Body.String() {
		t.Fatal("latest retry changed accepted result")
	}
	assert(request("PUT", "/"+id, payload(1, 0, "Different"), 0), 409)
	assert(request("GET", "/"+id, "", 1), 404)
	assert(request("PUT", "/"+id, payload(4, 0, "Theft"), 1), 404)
	var outcomes [2]*httptest.ResponseRecorder
	var wg sync.WaitGroup
	for i := range outcomes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			outcomes[i] = request("PUT", "/"+id, payload(i+2, 1, fmt.Sprintf("Update %d", i)), 0)
		}(i)
	}
	wg.Wait()
	codes := map[int]int{}
	for _, w := range outcomes {
		codes[w.Code]++
	}
	if codes[200] != 1 || codes[409] != 1 {
		t.Fatalf("race outcomes %v", codes)
	}
	stale := request("PUT", "/"+id, payload(1, 0, "First"), 0)
	assert(stale, 409)
	var conflict struct {
		Note Note `json:"note"`
	}
	if json.Unmarshal(stale.Body.Bytes(), &conflict) != nil || conflict.Note.Revision != 2 {
		t.Fatal("stale request did not include current owned note")
	}
	assert(request("PUT", "/"+id, strings.Replace(payload(8, 2, "ok"), `"title":"ok"`, `"title":null`, 1), 0), 422)
	assert(request("PUT", "/"+id, strings.Replace(payload(8, 2, "ok"), `"expectedRevision":2,`, "", 1), 0), 422)
	assert(request("PUT", "/"+id, strings.Replace(payload(8, 2, "ok"), `"title":"ok"`, `"title":"before\u0000after"`, 1), 0), 422)
	assert(request("GET", "?cursor=invalid", "", 0), 400)
	assert(request("PUT", "/"+id, strings.Repeat("x", (4<<20)+1), 0), 413)
	for i := 0; i < 51; i++ {
		noteID := fmt.Sprintf("44444444-4444-4444-8444-%012d", i)
		assert(request("PUT", "/"+noteID, payload(1, 0, "Page"), 0), 200)
	}
	page := request("GET", "", "", 0)
	assert(page, 200)
	var list struct {
		Notes      []Summary `json:"notes"`
		NextCursor *string   `json:"nextCursor"`
	}
	if json.Unmarshal(page.Body.Bytes(), &list) != nil || len(list.Notes) != 50 || list.NextCursor == nil {
		t.Fatal("first page invalid")
	}
	page = request("GET", "?cursor="+*list.NextCursor, "", 0)
	assert(page, 200)
	if json.Unmarshal(page.Body.Bytes(), &list) != nil || len(list.Notes) != 2 || list.NextCursor != nil {
		t.Fatal("second page invalid")
	}
	if _, err = pool.Exec(ctx, `DELETE FROM public.mindmax_sessions WHERE user_id='user0';DELETE FROM public.mindmax_memberships WHERE user_id='user0'`); err != nil {
		t.Fatal(err)
	}
	assert(request("GET", "/"+id, "", 0), 401)
	assert(request("PUT", "/"+id, payload(9, 2, "Revoked"), 0), 401)
	// Schema version 2 (tables): the stated version must match the content.
	tid := "66666666-6666-4666-8666-666666666666"
	cellDoc := `{"type":"doc","content":[{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableCell","attrs":{"colspan":1,"rowspan":1,"colwidth":null},"content":[{"type":"paragraph","attrs":{"id":"55555555-5555-4555-8555-555555555555"}}]}]}]}]}`
	plainDoc := `{"type":"doc","content":[{"type":"paragraph","attrs":{"id":"77777777-7777-4777-8777-777777777777"}}]}`
	versioned := func(mutation, revision, version int, content string) string {
		return fmt.Sprintf(`{"mutationId":"88888888-8888-4888-8888-%012d","expectedRevision":%d,"title":"Table","schemaVersion":%d,"content":%s}`, mutation, revision, version, content)
	}
	assert(request("PUT", "/"+tid, versioned(1, 0, 1, cellDoc), 1), 422) // a version-1 client cannot write a table
	assert(request("PUT", "/"+tid, versioned(1, 0, 2, plainDoc), 1), 422)
	assert(request("PUT", "/"+tid, versioned(1, 0, 3, cellDoc), 1), 422)
	withTable := request("PUT", "/"+tid, versioned(2, 0, 2, cellDoc), 1)
	assert(withTable, 200)
	if got := request("GET", "/"+tid, "", 1); !strings.Contains(got.Body.String(), `"schemaVersion":2`) || !strings.Contains(got.Body.String(), "tableCell") {
		t.Fatalf("table note not stored as version 2: %s", got.Body.String())
	}
	assert(request("PUT", "/"+tid, versioned(3, 1, 1, plainDoc), 1), 200) // dropping the last table returns to version 1
	if got := request("GET", "/"+tid, "", 1); !strings.Contains(got.Body.String(), `"schemaVersion":1`) {
		t.Fatalf("expected version 1 after the table was removed: %s", got.Body.String())
	}
	// Schema version 3 (task owner and due date) is stored by the widened database check.
	taskDoc := `{"type":"doc","content":[{"type":"taskList","attrs":{"id":"99999999-9999-4999-8999-999999999991"},"content":[{"type":"taskItem","attrs":{"id":"99999999-9999-4999-8999-999999999992","checked":false,"owner":"Asha K","due":"2026-12-01"},"content":[{"type":"paragraph","attrs":{"id":"99999999-9999-4999-8999-999999999993"}}]}]}]}`
	assert(request("PUT", "/"+tid, versioned(4, 2, 1, taskDoc), 1), 422)
	assert(request("PUT", "/"+tid, versioned(4, 2, 2, taskDoc), 1), 422)
	assert(request("PUT", "/"+tid, versioned(4, 2, 3, taskDoc), 1), 200)
	if got := request("GET", "/"+tid, "", 1); !strings.Contains(got.Body.String(), `"schemaVersion":3`) || !strings.Contains(got.Body.String(), `"due":"2026-12-01"`) {
		t.Fatalf("task note not stored as version 3: %s", got.Body.String())
	}
}
