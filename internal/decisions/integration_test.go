package decisions

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/jackc/pgx/v5/pgxpool"
)

// disposableDB migrates an empty database and returns a pool with two accounts (user0/workspace0, user1/workspace1).
func disposableDB(t *testing.T) (context.Context, *pgxpool.Pool) {
	t.Helper()
	databaseURL := os.Getenv("MINDMAX_DECISIONS_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set MINDMAX_DECISIONS_TEST_DATABASE_URL to a disposable empty database")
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

func block(id, kind, text string, extra map[string]any) map[string]any {
	a := map[string]any{"id": id, "kind": kind}
	for k, v := range extra {
		a[k] = v
	}
	return map[string]any{"type": "decision", "attrs": a, "content": []any{map[string]any{"type": "text", "text": text}}}
}

func TestDecisionsAPIIntegration(t *testing.T) {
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
	list := func(path string, account int) []map[string]any {
		t.Helper()
		code, out := get(path, account)
		if code != 200 {
			t.Fatalf("%s: %d %v", path, code, out)
		}
		var rows []map[string]any
		for _, r := range out["decisions"].([]any) {
			rows = append(rows, r.(map[string]any))
		}
		return rows
	}
	byText := func(rows []map[string]any, text string) map[string]any {
		for _, r := range rows {
			if r["text"] == text {
				return r
			}
		}
		return nil
	}
	insertNote := func(id, owner, workspace, title string, parent, project any, content any) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"type": "doc", "content": content})
		if _, err := pool.Exec(ctx, `INSERT INTO public.mindmax_notes(id,owner_id,workspace_id,parent_id,project_id,title,schema_version,content,revision,latest_mutation_id,latest_payload_hash) VALUES($1,$2,$3,$4,$5,$6,5,$7,1,'dddddddd-dddd-4ddd-8ddd-dddddddddddd',$8)`,
			id, owner, workspace, parent, project, title, body, make([]byte, 32)); err != nil {
			t.Fatal(err)
		}
	}
	const (
		noteA   = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" // in project Payments, holds the meeting
		noteB   = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb" // child of a sub-project's note
		noteC   = "cccccccc-cccc-4ccc-8ccc-cccccccccccc" // no project
		minutes = "dddddddd-dddd-4ddd-8ddd-ddddddddddd1"
		other   = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee" // another account
		parent  = "11111111-1111-4111-8111-111111111111" // project Payments
		child   = "22222222-2222-4222-8222-222222222222" // sub-project Retries
		meeting = "33333333-3333-4333-8333-333333333333"
	)
	if code, _ := get("/api/v1/decisions", -1); code != 401 {
		t.Fatalf("anonymous: %d", code)
	}
	if n := len(list("/api/v1/decisions?kind=decision,conditional,rejected,proposal,open", 0)); n != 0 {
		t.Fatalf("a new workspace has no decisions, got %d", n)
	}
	for _, q := range []string{
		`INSERT INTO public.mindmax_projects(id,owner_id,workspace_id,name) VALUES('` + parent + `','user0','workspace0','Payments')`,
		`INSERT INTO public.mindmax_projects(id,owner_id,workspace_id,name,parent_id) VALUES('` + child + `','user0','workspace0','Retries','` + parent + `')`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	d := func(v string) map[string]any { return map[string]any{"date": v} }
	insertNote(noteA, "user0", "workspace0", "Payments sync", nil, parent, []any{
		block("a1", "decision", "Retry only on 503.", d("2026-11-12")),
		block("a2", "conditional", "Ship the retry change", map[string]any{"date": "2026-12-03", "replaces": " retry only on 503. ", "condition": "load test passes"}),
	})
	insertNote(noteB, "user0", "workspace0", "Retry details", noteA, child, []any{block("b1", "rejected", "No board view", map[string]any{"date": nil})})
	insertNote(noteC, "user0", "workspace0", "Roadmap", nil, nil, []any{block("c1", "proposal", "Try a calendar", d("2026-12-01"))})
	insertNote(minutes, "user0", "workspace0", "Payments sync minutes", noteA, parent, []any{block("m1", "decision", "Use advisory locks", d("2026-12-02"))})
	insertNote(other, "user1", "workspace1", "Other", nil, nil, []any{block("o1", "decision", "Secret decision", d("2026-12-01"))})
	conclusions := `{"conclusions":[{"kind":"decision","text":"  use ADVISORY locks","evidence":[]},{"kind":"rejected","text":"Never retry payments","evidence":[]},{"kind":"conditional","text":"Roll out Monday","condition":"QA signs off","replaces":"the old schedule","evidence":[]}]}`
	if _, err := pool.Exec(ctx, `INSERT INTO public.mindmax_meetings(id,owner_id,workspace_id,title,source,note_id,minutes_note_id,timezone,minutes,created_at) VALUES($1,'user0','workspace0','Payments sync','native',$2,$3,'Asia/Kolkata',$4,'2026-12-03T20:00:00Z')`, meeting, noteA, minutes, conclusions); err != nil {
		t.Fatal(err)
	}
	all := "/api/v1/decisions?kind=decision&kind=conditional,rejected,proposal,open"
	rows := list(all, 0)
	if len(rows) != 7 {
		t.Fatalf("want 7 rows (5 blocks and 2 meeting conclusions, 1 conclusion deduplicated), got %d: %v", len(rows), rows)
	}
	// Dedup: the hand-written block in the minutes note wins and is marked.
	if r := byText(rows, "Use advisory locks"); r == nil || r["alsoInMinutes"] != true || !strings.HasPrefix(r["id"].(string), "note:"+minutes+":") {
		t.Fatalf("dedup: %v", r)
	}
	if byText(rows, "use ADVISORY locks") != nil {
		t.Fatal("the meeting duplicate must not be listed")
	}
	// Meeting conclusions: id, source, date in the meeting's own zone (4 December in Kolkata).
	mr := byText(rows, "Roll out Monday")
	if mr == nil || mr["id"] != "meeting:"+meeting+":2" || mr["date"] != "2026-12-04" || mr["condition"] != "QA signs off" {
		t.Fatalf("meeting row: %v", mr)
	}
	if s := mr["source"].(map[string]any); s["type"] != "meeting" || s["noteId"] != minutes || s["meetingId"] != meeting || s["meetingTitle"] != "Payments sync" {
		t.Fatalf("meeting source: %v", s)
	}
	// A block without a date takes the note's creation date.
	if r := byText(rows, "No board view"); r == nil || r["date"] == "" || r["date"] == nil {
		t.Fatalf("date fallback: %v", r)
	}
	// Chain: a1 is replaced by a2 (exact after normalising).
	if r := byText(rows, "Retry only on 503."); r["replacedBy"] == nil || r["replacedBy"].(map[string]any)["id"] != "note:"+noteA+":a2" {
		t.Fatalf("chain: %v", r)
	}
	if byText(rows, "Ship the retry change")["replacedBy"] != nil {
		t.Fatal("current row must not be replaced")
	}
	// Newest first (the undated block takes the note's creation day, which is today in the test database).
	for i := 1; i < len(rows); i++ {
		if rows[i-1]["date"].(string) < rows[i]["date"].(string) {
			t.Fatalf("not newest first at %d: %v", i, rows)
		}
	}
	// Kind filter.
	if n := len(list("/api/v1/decisions?kind=rejected", 0)); n != 2 {
		t.Fatalf("rejected rows: %d", n)
	}
	// Date filter.
	if n := len(list("/api/v1/decisions?from=2026-12-03&to=2026-12-03", 0)); n != 1 {
		t.Fatalf("date window: %d", n)
	}
	// Project filter: the whole branch (sub-project's note included), none, and the sub-project alone.
	if got := list("/api/v1/decisions?project="+parent, 0); byText(got, "No board view") == nil || byText(got, "Try a calendar") != nil || byText(got, "Roll out Monday") == nil {
		t.Fatalf("branch scope: %v", got)
	}
	if got := list("/api/v1/decisions?project="+child, 0); len(got) != 1 || got[0]["text"] != "No board view" {
		t.Fatalf("sub-project scope: %v", got)
	}
	if got := list("/api/v1/decisions?project=none", 0); len(got) != 1 || got[0]["text"] != "Try a calendar" {
		t.Fatalf("no project: %v", got)
	}
	// Invalid input.
	for _, q := range []string{"kind=bogus", "from=2026-13-01", "project=nope"} {
		if code, _ := get("/api/v1/decisions?"+q, 0); code != 400 {
			t.Fatalf("%s: %d", q, code)
		}
	}
	// Cross-account isolation: each account sees only its own.
	if got := list(all, 1); len(got) != 1 || got[0]["text"] != "Secret decision" {
		t.Fatalf("account 1: %v", got)
	}
	if byText(rows, "Secret decision") != nil {
		t.Fatal("account 0 saw account 1's decision")
	}
	// Edit: a changed block shows its new text.
	if _, err := pool.Exec(ctx, `UPDATE public.mindmax_notes SET content=replace(content::text,'Try a calendar','Try a timeline')::jsonb WHERE id=$1`, noteC); err != nil {
		t.Fatal(err)
	}
	if got := list(all, 0); byText(got, "Try a timeline") == nil || byText(got, "Try a calendar") != nil {
		t.Fatal("edit must show")
	}
	// Trash and restore a source note.
	if _, err := pool.Exec(ctx, `UPDATE public.mindmax_notes SET deleted_at=CURRENT_TIMESTAMP WHERE id=$1`, noteC); err != nil {
		t.Fatal(err)
	}
	if got := list(all, 0); byText(got, "Try a timeline") != nil || len(got) != 6 {
		t.Fatalf("trashed note's decision must leave: %d", len(got))
	}
	if _, err := pool.Exec(ctx, `UPDATE public.mindmax_notes SET deleted_at=NULL WHERE id=$1`, noteC); err != nil {
		t.Fatal(err)
	}
	if got := list(all, 0); byText(got, "Try a timeline") == nil {
		t.Fatal("a restored note's decision must return")
	}
	// Trashing the host note removes the meeting's conclusions (and its blocks) together.
	if _, err := pool.Exec(ctx, `UPDATE public.mindmax_notes SET deleted_at=CURRENT_TIMESTAMP WHERE id=$1`, noteA); err != nil {
		t.Fatal(err)
	}
	if got := list(all, 0); byText(got, "Roll out Monday") != nil || byText(got, "Never retry payments") != nil {
		t.Fatalf("meeting rows must leave with the host note: %v", got)
	}
	if _, err := pool.Exec(ctx, `UPDATE public.mindmax_notes SET deleted_at=NULL WHERE id=$1`, noteA); err != nil {
		t.Fatal(err)
	}
	if got := list(all, 0); byText(got, "Roll out Monday") == nil {
		t.Fatal("meeting rows must return with the host note")
	}
}

// D4: decision blocks under the Templates note are not real decisions.
func TestDecisionsLeaveOutTemplatesIntegration(t *testing.T) {
	ctx, pool := disposableDB(t)
	tok := strings.Repeat("a", 43)
	sum := sha256.Sum256([]byte(tok))
	if _, err := pool.Exec(ctx, `INSERT INTO public.mindmax_sessions VALUES($1,'user0','workspace0',CURRENT_TIMESTAMP+INTERVAL '1 day')`, sum[:]); err != nil {
		t.Fatal(err)
	}
	auth, err := identity.New(pool, "")
	if err != nil {
		t.Fatal(err)
	}
	routes := auth.RequireSession(New(pool))
	insert := func(id string, parent any, title string, b map[string]any) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"type": "doc", "content": []any{b}})
		if _, err := pool.Exec(ctx, `INSERT INTO public.mindmax_notes(id,owner_id,workspace_id,parent_id,title,schema_version,content,revision,latest_mutation_id,latest_payload_hash) VALUES($1,'user0','workspace0',$2,$3,5,$4,1,'dddddddd-dddd-4ddd-8ddd-dddddddddddd',$5)`, id, parent, title, body, make([]byte, 32)); err != nil {
			t.Fatal(err)
		}
	}
	const tpl, kid, plain = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb1", "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb2", "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb3"
	insert(tpl, nil, "Templates", block("d1", "decision", "in the Templates note", map[string]any{"date": nil}))
	insert(kid, tpl, "ADR", block("d2", "decision", "in a template", map[string]any{"date": nil}))
	insert(plain, nil, "Real", block("d3", "decision", "a real decision", map[string]any{"date": nil}))
	texts := func() string {
		r := httptest.NewRequest("GET", "http://127.0.0.1:9766/api/v1/decisions", nil)
		r.AddCookie(&http.Cookie{Name: "mindmax_session", Value: tok})
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, r)
		var out struct {
			Decisions []struct{ Text string } `json:"decisions"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		var names []string
		for _, d := range out.Decisions {
			names = append(names, d.Text)
		}
		sort.Strings(names)
		return strings.Join(names, ",")
	}
	if got := texts(); got != "a real decision,in a template,in the Templates note" {
		t.Fatalf("before marking: %q", got)
	}
	if _, err := pool.Exec(ctx, `UPDATE public.mindmax_notes SET is_templates=true WHERE id=$1`, tpl); err != nil {
		t.Fatal(err)
	}
	if got := texts(); got != "a real decision" {
		t.Fatalf("the Templates subtree must be left out: %q", got)
	}
}
