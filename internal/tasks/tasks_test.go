package tasks

import (
	"bytes"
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
	"github.com/jackc/pgx/v5/pgxpool"
)

// disposableDB migrates an empty database and returns a pool with two accounts (user0/workspace0,
// user1/workspace1). The schema was empty when the test began, so dropping it restores that.
func disposableDB(t *testing.T) (context.Context, *pgxpool.Pool) {
	t.Helper()
	databaseURL := os.Getenv("MINDMAX_TASKS_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set MINDMAX_TASKS_TEST_DATABASE_URL to a disposable empty database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	store, err := database.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	pool := store.IdentityPool()
	var count int
	if err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public')`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("refusing a nonempty public schema (%d, %v)", count, err)
	}
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if _, err := pool.Exec(cleanup, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
			t.Error(err)
		}
	})
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"user0", "user1"} {
		ws := strings.Replace(u, "user", "workspace", 1)
		for _, q := range []string{
			`INSERT INTO public.mindmax_users(id,name,email,password_salt,password_hash) VALUES('` + u + `','` + u + `','` + u + `@example.invalid','x','x')`,
			`INSERT INTO public.mindmax_workspaces(id,name) VALUES('` + ws + `','` + ws + `')`,
			`INSERT INTO public.mindmax_memberships VALUES('` + u + `','` + ws + `','owner')`,
		} {
			if _, err = pool.Exec(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
	}
	return ctx, pool
}

func TestTasksAPIIntegration(t *testing.T) {
	ctx, pool := disposableDB(t)
	tokens := []string{strings.Repeat("a", 43), strings.Repeat("b", 43)}
	for i, tok := range tokens {
		sum := sha256.Sum256([]byte(tok))
		u, ws := []string{"user0", "user1"}[i], []string{"workspace0", "workspace1"}[i]
		if _, err := pool.Exec(ctx, `INSERT INTO public.mindmax_sessions VALUES($1,$2,$3,CURRENT_TIMESTAMP+INTERVAL '1 day')`, sum[:], u, ws); err != nil {
			t.Fatal(err)
		}
	}
	auth, err := identity.New(pool, "")
	if err != nil {
		t.Fatal(err)
	}
	routes := auth.RequireSession(New(pool))
	do := func(method, path string, body any, account int) (int, map[string]any) {
		t.Helper()
		var rd bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&rd).Encode(body)
		}
		r := httptest.NewRequest(method, "http://127.0.0.1:9766"+path, &rd)
		r.Header.Set("Origin", "http://127.0.0.1:9766")
		r.Header.Set("Content-Type", "application/json")
		if account >= 0 {
			r.AddCookie(&http.Cookie{Name: "mindmax_session", Value: tokens[account]})
		}
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	list := func(account int) []any {
		t.Helper()
		code, out := do("GET", "/api/v1/tasks", nil, account)
		if code != 200 {
			t.Fatalf("list %d %v", code, out)
		}
		return out["tasks"].([]any)
	}

	if code, _ := do("GET", "/api/v1/tasks", nil, -1); code != 401 {
		t.Fatalf("anonymous list: %d", code)
	}
	if n := len(list(0)); n != 0 {
		t.Fatalf("a new workspace has no tasks, got %d", n)
	}

	// Quick-add creates the shared Tasks note, then appends to it.
	code, first := do("POST", "/api/v1/tasks", map[string]any{"text": "  buy   milk "}, 0)
	if code != 201 {
		t.Fatalf("add: %d %v", code, first)
	}
	if code, _ = do("POST", "/api/v1/tasks", map[string]any{"text": "call Sam"}, 0); code != 201 {
		t.Fatalf("second add: %d", code)
	}
	tasks := list(0)
	if len(tasks) != 2 {
		t.Fatalf("want 2 tasks, got %v", tasks)
	}
	var notesCount int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_notes WHERE title='Tasks' AND owner_id='user0'`).Scan(&notesCount)
	if notesCount != 1 {
		t.Fatalf("one shared Tasks note, got %d", notesCount)
	}
	milk := tasks[0].(map[string]any)
	if milk["text"] == "call Sam" {
		milk = tasks[1].(map[string]any)
	}
	if milk["text"] != "buy milk" {
		t.Fatalf("text should be normalised: %v", milk)
	}

	// A per-day note is a child of the shared note.
	if code, out := do("POST", "/api/v1/tasks", map[string]any{"text": "stand-up", "destination": "today", "date": "2026-11-25"}, 0); code != 201 {
		t.Fatalf("today add: %d %v", code, out)
	}
	var parentTitle string
	if err := pool.QueryRow(ctx, `SELECT p.title FROM public.mindmax_notes c JOIN public.mindmax_notes p ON p.id=c.parent_id WHERE c.title='Tasks · 25 Nov 2026'`).Scan(&parentTitle); err != nil || parentTitle != "Tasks" {
		t.Fatalf("day note must sit under Tasks: %q %v", parentTitle, err)
	}
	if n := len(list(0)); n != 3 {
		t.Fatalf("want 3 tasks, got %d", n)
	}

	// Toggle, owner and due. A second account sees nothing and cannot change them.
	path := "/api/v1/tasks/" + milk["noteId"].(string) + "/" + milk["itemId"].(string)
	rev := int64(milk["noteRevision"].(float64))
	if code, _ = do("PATCH", path, map[string]any{"revision": rev, "checked": true}, 1); code != 404 {
		t.Fatalf("cross-account patch must 404, got %d", code)
	}
	if n := len(list(1)); n != 0 {
		t.Fatalf("other account sees %d tasks", n)
	}
	code, out := do("PATCH", path, map[string]any{"revision": rev, "checked": true, "owner": "Sam", "due": "2026-12-01"}, 0)
	if code != 200 {
		t.Fatalf("patch: %d %v", code, out)
	}
	done := out["task"].(map[string]any)
	if done["checked"] != true || done["owner"] != "Sam" || done["due"] != "2026-12-01" {
		t.Fatalf("patch result: %v", done)
	}
	var schema int
	_ = pool.QueryRow(ctx, `SELECT schema_version FROM public.mindmax_notes WHERE id=$1`, milk["noteId"]).Scan(&schema)
	if schema != 3 {
		t.Fatalf("owner/due need schema 3, got %d", schema)
	}
	// A stale revision is refused and nothing changes.
	if code, _ = do("PATCH", path, map[string]any{"revision": rev, "checked": false}, 0); code != 409 {
		t.Fatalf("stale revision: %d", code)
	}
	// Invalid values are refused; null clears.
	rev = int64(done["noteRevision"].(float64))
	if code, _ = do("PATCH", path, map[string]any{"revision": rev, "due": "2026-02-31"}, 0); code != 422 {
		t.Fatalf("bad date: %d", code)
	}
	code, out = do("PATCH", path, map[string]any{"revision": rev, "owner": nil, "due": nil}, 0)
	if code != 200 {
		t.Fatalf("clear: %d %v", code, out)
	}
	if c := out["task"].(map[string]any); c["owner"] != nil || c["due"] != nil || c["checked"] != true {
		t.Fatalf("cleared: %v", c)
	}

	// A trashed note's tasks leave the list.
	if _, err := pool.Exec(ctx, `UPDATE public.mindmax_notes SET deleted_at=CURRENT_TIMESTAMP WHERE title LIKE 'Tasks · %'`); err != nil {
		t.Fatal(err)
	}
	if n := len(list(0)); n != 2 {
		t.Fatalf("trashed note's task must disappear, got %d", n)
	}
	// Bad input.
	if code, _ = do("POST", "/api/v1/tasks", map[string]any{"text": "   "}, 0); code != 422 {
		t.Fatalf("empty text: %d", code)
	}
	if code, _ = do("POST", "/api/v1/tasks", map[string]any{"text": "x", "destination": "today", "date": "nope"}, 0); code != 422 {
		t.Fatalf("bad date: %d", code)
	}
	// Concurrent first adds to a day note must make exactly one Tasks note and one day note.
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			do("POST", "/api/v1/tasks", map[string]any{"text": fmt.Sprintf("race %d", i), "destination": "today", "date": "2027-01-02"}, 1)
		}(i)
	}
	wg.Wait()
	var shared, day int
	_ = pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE title='Tasks' AND parent_id IS NULL), count(*) FILTER (WHERE title LIKE 'Tasks · 2 Jan 2027') FROM public.mindmax_notes WHERE owner_id='user1' AND deleted_at IS NULL`).Scan(&shared, &day)
	if shared != 1 || day != 1 {
		t.Fatalf("concurrent adds made %d Tasks notes and %d day notes", shared, day)
	}
	// A client-chosen id makes a replayed add (a lost reply) return the same task, not a second one.
	const queued = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee"
	before := len(list(0))
	if code, out := do("POST", "/api/v1/tasks", map[string]any{"text": "queued offline", "id": queued}, 0); code != 201 {
		t.Fatalf("add with id: %d %v", code, out)
	}
	code, out = do("POST", "/api/v1/tasks", map[string]any{"text": "queued offline", "id": queued}, 0)
	if code != 200 || out["task"].(map[string]any)["itemId"] != queued || len(list(0)) != before+1 {
		t.Fatalf("replayed add: %d %v (tasks %d, want %d)", code, out, len(list(0)), before+1)
	}
	if code, _ = do("POST", "/api/v1/tasks", map[string]any{"text": "x", "id": "not-a-uuid"}, 0); code != 422 {
		t.Fatalf("bad id: %d", code)
	}
}
