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
	"sort"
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

func TestTasksFiltersIntegration(t *testing.T) {
	ctx, pool := disposableDB(t)
	tokens := []string{strings.Repeat("a", 43), strings.Repeat("b", 43)}
	for i, tok := range tokens {
		sum := sha256.Sum256([]byte(tok))
		if _, err := pool.Exec(ctx, `INSERT INTO public.mindmax_sessions VALUES($1,$2,$3,CURRENT_TIMESTAMP+INTERVAL '1 day')`, sum[:], []string{"user0", "user1"}[i], []string{"workspace0", "workspace1"}[i]); err != nil {
			t.Fatal(err)
		}
	}
	auth, err := identity.New(pool, "")
	if err != nil {
		t.Fatal(err)
	}
	routes := auth.RequireSession(New(pool))
	get := func(path string, account int) (int, map[string]any) {
		t.Helper()
		r := httptest.NewRequest("GET", "http://127.0.0.1:9766"+path, nil)
		if account >= 0 {
			r.AddCookie(&http.Cookie{Name: "mindmax_session", Value: tokens[account]})
		}
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	// texts lists the task texts the query returns, sorted so the order of notes does not matter.
	texts := func(query string, account int) string {
		t.Helper()
		code, out := get("/api/v1/tasks"+query, account)
		if code != 200 {
			t.Fatalf("%s: %d %v", query, code, out)
		}
		var names []string
		for _, v := range out["tasks"].([]any) {
			names = append(names, v.(map[string]any)["text"].(string))
		}
		sort.Strings(names)
		return strings.Join(names, ",")
	}
	item := func(id, text string, checked bool, owner, due any) map[string]any {
		a := map[string]any{"id": id, "checked": checked}
		if owner != nil {
			a["owner"] = owner
		}
		if due != nil {
			a["due"] = due
		}
		return map[string]any{"type": "taskItem", "attrs": a, "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": text}}}}}
	}
	insertNote := func(id, owner, workspace, title string, project any, items ...any) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"type": "doc", "content": []any{map[string]any{"type": "taskList", "content": items}}})
		if _, err := pool.Exec(ctx, `INSERT INTO public.mindmax_notes(id,owner_id,workspace_id,project_id,title,schema_version,content,revision,latest_mutation_id,latest_payload_hash) VALUES($1,$2,$3,$4,$5,5,$6,1,'dddddddd-dddd-4ddd-8ddd-dddddddddddd',$7)`,
			id, owner, workspace, project, title, body, make([]byte, 32)); err != nil {
			t.Fatal(err)
		}
	}
	const (
		parent = "11111111-1111-4111-8111-111111111111" // project Payments
		child  = "22222222-2222-4222-8222-222222222222" // sub-project Retries
		noteA  = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" // in Payments
		noteB  = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb" // in Retries
		noteC  = "cccccccc-cccc-4ccc-8ccc-cccccccccccc" // no project
		noteO  = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee" // another account
		other  = "99999999-9999-4999-8999-999999999999" // a project of another account
	)
	for _, q := range []string{
		`INSERT INTO public.mindmax_projects(id,owner_id,workspace_id,name) VALUES('` + parent + `','user0','workspace0','Payments')`,
		`INSERT INTO public.mindmax_projects(id,owner_id,workspace_id,name,parent_id) VALUES('` + child + `','user0','workspace0','Retries','` + parent + `')`,
		`INSERT INTO public.mindmax_projects(id,owner_id,workspace_id,name) VALUES('` + other + `','user1','workspace1','Secret')`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	// 2026-12-07 is a Monday, so "this week" ends on Sunday 2026-12-13.
	insertNote(noteA, "user0", "workspace0", "Payments plan", parent,
		item("a1", "overdue", false, "Priya", "2026-12-06"),
		item("a2", "closed-late", true, "Priya", "2026-12-06"),
		item("a3", "today", false, " priya ", "2026-12-07"))
	insertNote(noteB, "user0", "workspace0", "Retries", child,
		item("b1", "sunday", false, "Sam", "2026-12-13"),
		item("b2", "next-monday", false, nil, "2026-12-14"))
	insertNote(noteC, "user0", "workspace0", "Roadmap", nil,
		item("c1", "undated", false, nil, nil),
		item("c2", "undated-done", true, "GJ", nil))
	insertNote(noteO, "user1", "workspace1", "Other", other, item("o1", "secret", false, "Priya", "2026-12-06"))

	all := "closed-late,next-monday,overdue,sunday,today,undated,undated-done"
	if got := texts("", 0); got != all {
		t.Fatalf("no parameters is today's list, got %q", got)
	}
	// Project: the whole branch, the sub-project alone, and none.
	for query, want := range map[string]string{
		"?project=" + parent:                   "closed-late,next-monday,overdue,sunday,today",
		"?project=" + strings.ToUpper(parent):  "closed-late,next-monday,overdue,sunday,today",
		"?project=" + child:                    "next-monday,sunday",
		"?project=none":                        "undated,undated-done",
		"?project=" + other:                    "", // another account's project: empty, not an error
		"?project=" + parent + "&closed=0":     "next-monday,overdue,sunday,today",
		"?owner=PRIYA":                         "closed-late,overdue,today",
		"?owner=%20priya%20":                   "closed-late,overdue,today",
		"?owner=gj":                            "undated-done",
		"?owner=Pri":                           "",
		"?ownerless=1":                         "next-monday,undated",
		"?closed=0":                            "next-monday,overdue,sunday,today,undated",
		"?closed=1":                            all,
		"?due=overdue&today=2026-12-07":        "overdue",
		"?due=today&today=2026-12-07":          "today",
		"?due=week&today=2026-12-07":           "sunday,today",
		"?due=week&today=2026-12-13":           "sunday",
		"?due=week&today=2026-12-14":           "next-monday",
		"?due=none":                            "undated,undated-done",
		"?due=overdue&today=2026-12-08":        "overdue,today",
		"?due=overdue&today=2026-12-06":        "",
		"?project=" + parent + "&owner=Priya&due=today&today=2026-12-07": "today",
	} {
		if got := texts(query, 0); got != want {
			t.Errorf("%s: got %q, want %q", query, got, want)
		}
	}
	// Every task carries its note's project.
	_, out := get("/api/v1/tasks?project=none", 0)
	if p := out["tasks"].([]any)[0].(map[string]any)["projectId"]; p != nil {
		t.Fatalf("a note without a project has projectId null, got %v", p)
	}
	_, out = get("/api/v1/tasks?project="+child, 0)
	if p := out["tasks"].([]any)[0].(map[string]any)["projectId"]; p != child {
		t.Fatalf("projectId: %v", p)
	}
	// Bad values are refused.
	for _, q := range []string{"?project=nope", "?due=soon&today=2026-12-07", "?due=week", "?due=overdue&today=2026-13-40", "?today=yesterday", "?closed=yes", "?ownerless=2", "?ownerless=1&owner=Sam", "?owner=" + strings.Repeat("x", 101)} {
		if code, _ := get("/api/v1/tasks"+q, 0); code != 400 {
			t.Errorf("%s: want 400, got %d", q, code)
		}
	}
	// Cross-account: the other account sees only its own task, with its own project filter, never ours.
	if got := texts("", 1); got != "secret" {
		t.Fatalf("other account: %q", got)
	}
	if got := texts("?project="+parent, 1); got != "" {
		t.Fatalf("another account's project id must match nothing, got %q", got)
	}
	if got := texts("?project=none", 1); got != "" {
		t.Fatalf("other account has no project-less task: %q", got)
	}
	// The cap applies after filtering: the filter finds a task that a truncated unfiltered list would hide.
	var many []any
	for i := 0; i < maxTasks+5; i++ {
		many = append(many, item(fmt.Sprintf("m%d", i), "filler", false, nil, nil))
	}
	many = append(many, item("z1", "needle", false, "Zed", "2026-12-07"))
	insertNote("dddddddd-dddd-4ddd-8ddd-dddddddddddd", "user0", "workspace0", "Big", nil, many...)
	if got := texts("?owner=Zed", 0); got != "needle" {
		t.Fatalf("filter before the cap: %q", got)
	}
	_, out = get("/api/v1/tasks?due=today&today=2026-12-07", 0)
	if out["truncated"] != false {
		t.Fatalf("truncated means more than 2000 matching tasks: %v", out["truncated"])
	}
	if _, out = get("/api/v1/tasks", 0); out["truncated"] != true {
		t.Fatal("the unfiltered list is truncated")
	}
}

// D4: the Templates note and everything below it never list their checklists as real tasks.
func TestTasksLeaveOutTemplatesIntegration(t *testing.T) {
	ctx, pool := disposableDB(t)
	sum := sha256.Sum256([]byte(strings.Repeat("a", 43)))
	if _, err := pool.Exec(ctx, `INSERT INTO public.mindmax_sessions VALUES($1,'user0','workspace0',CURRENT_TIMESTAMP+INTERVAL '1 day')`, sum[:]); err != nil {
		t.Fatal(err)
	}
	auth, err := identity.New(pool, "")
	if err != nil {
		t.Fatal(err)
	}
	routes := auth.RequireSession(New(pool))
	const (
		tpl   = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1"
		kid   = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2"
		grand = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa3"
		plain = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa4"
	)
	list := func() string {
		r := httptest.NewRequest("GET", "http://127.0.0.1:9766/api/v1/tasks", nil)
		r.AddCookie(&http.Cookie{Name: "mindmax_session", Value: strings.Repeat("a", 43)})
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, r)
		var out struct {
			Tasks []struct{ Text string } `json:"tasks"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		var names []string
		for _, v := range out.Tasks {
			names = append(names, v.Text)
		}
		sort.Strings(names)
		return strings.Join(names, ",")
	}
	body := func(text string) []byte {
		b, _ := json.Marshal(map[string]any{"type": "doc", "content": []any{map[string]any{"type": "taskList", "content": []any{map[string]any{"type": "taskItem", "attrs": map[string]any{"id": "t-" + text, "checked": false}, "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": text}}}}}}}}})
		return b
	}
	insert := func(id, parent any, text string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO public.mindmax_notes(id,owner_id,workspace_id,parent_id,title,schema_version,content,revision,latest_mutation_id,latest_payload_hash) VALUES($1,'user0','workspace0',$2,$3,1,$4,1,'dddddddd-dddd-4ddd-8ddd-dddddddddddd',$5)`, id, parent, text, body(text), make([]byte, 32)); err != nil {
			t.Fatal(err)
		}
	}
	insert(tpl, nil, "in-templates")
	insert(kid, tpl, "template-child")
	insert(grand, kid, "template-grandchild")
	insert(plain, nil, "ordinary")
	if got := list(); got != "in-templates,ordinary,template-child,template-grandchild" {
		t.Fatalf("before marking, everything is listed: %q", got)
	}
	if _, err := pool.Exec(ctx, `UPDATE public.mindmax_notes SET is_templates=true WHERE id=$1`, tpl); err != nil {
		t.Fatal(err)
	}
	if got := list(); got != "ordinary" {
		t.Fatalf("the Templates subtree must be left out, got %q", got)
	}
	// A copy is an ordinary note: moving it out brings its tasks back.
	if _, err := pool.Exec(ctx, `UPDATE public.mindmax_notes SET parent_id=NULL WHERE id=$1`, kid); err != nil {
		t.Fatal(err)
	}
	if got := list(); got != "ordinary,template-child,template-grandchild" {
		t.Fatalf("a note moved out of Templates is listed again, got %q", got)
	}
}
