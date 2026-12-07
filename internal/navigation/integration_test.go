package navigation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/grejojoby/mindmax/db"
	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
)

func TestNavigationIntegration(t *testing.T) {
	databaseURL := os.Getenv("MINDMAX_NAVIGATION_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set MINDMAX_NAVIGATION_TEST_DATABASE_URL to a disposable empty database")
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
		if _, err := pool.Exec(cleanup, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
			t.Error(err)
		}
	}()
	if _, err = pool.Exec(ctx, `CREATE TABLE public.mindmax_schema_migrations(version integer PRIMARY KEY,checksum text NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"0001_foundation.sql", "0002_identity.sql", "0003_remove_setup_key.sql", "0004_notes.sql"} {
		raw, err := db.Migrations.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, string(raw)); err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(raw)
		if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_schema_migrations VALUES($1,$2)`, i+1, hex.EncodeToString(digest[:])); err != nil {
			t.Fatal(err)
		}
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
	create := func(id string, account int, parent *string) {
		t.Helper()
		user := fmt.Sprintf("user%d", account)
		workspace := fmt.Sprintf("workspace%d", account)
		_, err := pool.Exec(ctx, `INSERT INTO public.mindmax_notes(id,owner_id,workspace_id,title,schema_version,content,revision,latest_mutation_id,latest_payload_hash) VALUES($1,$2,$3,'Test',1,'{"type":"doc","content":[{"type":"paragraph","attrs":{"id":"11111111-1111-4111-8111-111111111111"}}]}',1,$1,decode(repeat('ab',32),'hex'))`, id, user, workspace)
		if err != nil {
			t.Fatal(err)
		}
		if parent != nil {
			if _, err = pool.Exec(ctx, `UPDATE public.mindmax_notes SET parent_id=$2 WHERE id=$1`, id, parent); err != nil {
				t.Fatal(err)
			}
		}
	}
	root := "11111111-1111-4111-8111-111111111111"
	create(root, 0, nil)
	snapshot := func() string {
		var snapshot string
		if err := pool.QueryRow(ctx, `SELECT json_build_array(title,schema_version,content,revision,updated_at,latest_mutation_id,encode(latest_payload_hash,'hex'))::text FROM public.mindmax_notes WHERE id=$1`, root).Scan(&snapshot); err != nil {
			t.Fatal(err)
		}
		return snapshot
	}
	before := snapshot()
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if snapshot() != before {
		t.Fatal("navigation migration changed saved note content or receipt")
	}
	var parent *string
	var favorite bool
	var viewed *time.Time
	if err = pool.QueryRow(ctx, `SELECT parent_id::text,favorite,last_viewed_at FROM public.mindmax_notes WHERE id=$1`, root).Scan(&parent, &favorite, &viewed); err != nil || parent != nil || favorite || viewed != nil {
		t.Fatal("existing note did not migrate as unvisited unfavorited root")
	}
	auth, err := identity.New(pool, "")
	if err != nil {
		t.Fatal(err)
	}
	handler := auth.RequireSession(New(pool))
	request := func(method, path, body string, account int) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:9766/api/v1/navigation"+path, strings.NewReader(body))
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
	readDetail := func(w *httptest.ResponseRecorder) detail {
		t.Helper()
		assert(w, 200)
		var d detail
		if json.Unmarshal(w.Body.Bytes(), &d) != nil {
			t.Fatal("invalid detail")
		}
		return d
	}
	readItems := func(w *httptest.ResponseRecorder) ([]Item, *string) {
		t.Helper()
		assert(w, 200)
		var page struct {
			Items      []Item  `json:"items"`
			NextCursor *string `json:"nextCursor"`
		}
		if json.Unmarshal(w.Body.Bytes(), &page) != nil {
			t.Fatal("invalid list")
		}
		return page.Items, page.NextCursor
	}
	ptr := func(s string) *string { return &s }
	move := func(id string, expected, destination *string) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(map[string]any{"expectedParentId": expected, "parentId": destination})
		return request("PATCH", "/"+id, string(raw), 0)
	}
	assert(request("GET", "", "", -1), 401)
	assert(request("GET", "/"+root, "", 1), 404)
	assert(request("GET", "?parentId="+root, "", 1), 404)
	assert(request("PUT", "/"+root+"/favorite", `{"favorite":true}`, 1), 404)
	assert(request("POST", "/"+root+"/view", `{}`, 1), 404)
	items, _ := readItems(request("GET", "?view=recent", "", 0))
	if len(items) != 0 {
		t.Fatal("listing existing note marked it recent")
	}
	for _, body := range []string{`{}`, `{"favorite":null}`, `{"favorite":1}`, `{"favorite":false,"unknown":true}`, `null`, strings.Repeat("x", 4097)} {
		assert(request("PUT", "/"+root+"/favorite", body, 0), 422)
	}
	for _, query := range []string{"?parentId=bad", "?view=unknown", "?cursor=bad", "?view=favorites&parentId=root", "?view=recent&cursor=" + root, "?view=favorites&view=recent", "?extra=1", "?broken=%zz"} {
		assert(request("GET", query, "", 0), 400)
	}
	d := readDetail(request("PUT", "/"+root+"/favorite", `{"favorite":true}`, 0))
	if !d.Item.Favorite || len(d.Ancestors) != 0 {
		t.Fatal("favorite result incorrect")
	}
	assert(request("PUT", "/"+root+"/favorite", `{"favorite":true}`, 0), 200)
	items, _ = readItems(request("GET", "?view=favorites", "", 0))
	if len(items) != 1 || items[0].ID != root {
		t.Fatal("favorite listing incorrect")
	}
	items, _ = readItems(request("GET", "?view=recent", "", 0))
	if len(items) != 0 {
		t.Fatal("favorite changed recent")
	}
	// Icons (UI refresh 7): personal metadata; set, shown in lists and detail, cleared with null.
	d = readDetail(request("PUT", "/"+root+"/icon", `{"icon":"📓"}`, 0))
	if d.Item.Icon == nil || *d.Item.Icon != "📓" {
		t.Fatalf("icon not set: %+v", d.Item)
	}
	assert(request("PUT", "/"+root+"/icon", `{"icon":"a b"}`, 0), 422)
	assert(request("PUT", "/"+root+"/icon", `{"icon":"📓"}`, 1), 404)
	assert(request("PATCH", "/"+root+"/icon", `{"icon":"📓"}`, 0), 405)
	items, _ = readItems(request("GET", "?view=favorites", "", 0))
	if len(items) != 1 || items[0].Icon == nil || *items[0].Icon != "📓" {
		t.Fatal("icon missing from list")
	}
	if d = readDetail(request("PUT", "/"+root+"/icon", `{"icon":null}`, 0)); d.Item.Icon != nil {
		t.Fatal("icon not cleared")
	}
	// Templates (D4): a marker like the icon, revision-checked, one per member, top level only.
	const tplTwo = "11111111-1111-4111-8111-1111111111f2"
	create(tplTwo, 0, nil)
	child := "11111111-1111-4111-8111-1111111111f3"
	create(child, 0, ptr(root))
	for _, body := range []string{`{}`, `{"templates":true}`, `{"templates":null,"expectedRevision":1}`, `{"templates":true,"expectedRevision":0}`, `{"templates":true,"expectedRevision":1,"x":1}`} {
		assert(request("PUT", "/"+root+"/templates", body, 0), 422)
	}
	assert(request("PUT", "/"+root+"/templates", `{"templates":true,"expectedRevision":2}`, 0), 409)
	assert(request("PUT", "/"+root+"/templates", `{"templates":true,"expectedRevision":1}`, 1), 404)
	assert(request("PUT", "/"+child+"/templates", `{"templates":true,"expectedRevision":1}`, 0), 422)
	if d = readDetail(request("PUT", "/"+root+"/templates", `{"templates":true,"expectedRevision":1}`, 0)); !d.Item.Templates || d.Item.Revision != 1 {
		t.Fatalf("templates not set or revision changed: %+v", d.Item)
	}
	assert(request("PUT", "/"+root+"/templates", `{"templates":true,"expectedRevision":1}`, 0), 200)
	items, _ = readItems(request("GET", "?view=templates", "", 0))
	if len(items) != 1 || items[0].ID != root {
		t.Fatal("templates view incorrect")
	}
	items, _ = readItems(request("GET", "?view=templates", "", 1))
	if len(items) != 0 {
		t.Fatal("another account saw the Templates note")
	}
	assert(move(root, nil, ptr(tplTwo)), 422)
	if d = readDetail(request("PUT", "/"+tplTwo+"/templates", `{"templates":true,"expectedRevision":1}`, 0)); !d.Item.Templates {
		t.Fatal("marker did not move")
	}
	if d = readDetail(request("GET", "/"+root, "", 0)); d.Item.Templates {
		t.Fatal("two Templates notes for one member")
	}
	assert(move(root, nil, ptr(tplTwo)), 200)
	assert(move(root, ptr(tplTwo), nil), 200)
	if d = readDetail(request("PUT", "/"+tplTwo+"/templates", `{"templates":false,"expectedRevision":1}`, 0)); d.Item.Templates {
		t.Fatal("marker not cleared")
	}
	if _, err = pool.Exec(ctx, `DELETE FROM public.mindmax_notes WHERE id IN ($1,$2)`, child, tplTwo); err != nil {
		t.Fatal(err)
	}
	assert(request("POST", "/"+root+"/view", `{"extra":true}`, 0), 422)
	assert(request("POST", "/"+root+"/view", `{}`, 0), 200)
	items, _ = readItems(request("GET", "?view=recent", "", 0))
	if len(items) != 1 || items[0].ID != root {
		t.Fatal("view did not record recent")
	}
	if snapshot() != before {
		t.Fatal("metadata changed content revision, timestamp or latest receipt")
	}
	a := "22222222-2222-4222-8222-222222222222"
	b := "33333333-3333-4333-8333-333333333333"
	foreign := "44444444-4444-4444-8444-444444444444"
	create(a, 0, nil)
	create(b, 0, nil)
	create(foreign, 1, nil)
	assert(move(root, nil, ptr(foreign)), 404)
	assert(move(root, nil, ptr(root)), 422)
	d = readDetail(move(root, nil, ptr(a)))
	if len(d.Ancestors) != 1 || d.Ancestors[0].ID != a {
		t.Fatal("move ancestors incorrect")
	}
	// List rows say whether a note has sub-notes (UI refresh 4); detail responses leave it out.
	hasChildren := map[string]bool{}
	items, _ = readItems(request("GET", "?parentId=root", "", 0))
	for _, item := range items {
		if item.HasChildren == nil {
			t.Fatalf("list row without hasChildren: %+v", item)
		}
		hasChildren[item.ID] = *item.HasChildren
	}
	if !hasChildren[a] || hasChildren[b] {
		t.Fatalf("hasChildren incorrect: %v", hasChildren)
	}
	if d.Item.HasChildren != nil {
		t.Fatal("detail must not carry hasChildren")
	}
	assert(move(root, nil, ptr(a)), 200) // Exact destination is idempotent despite old expected parent.
	assert(move(root, nil, ptr(b)), 409)
	assert(move(a, nil, ptr(root)), 422)
	assert(request("PATCH", "/"+root, `{"parentId":null}`, 0), 422)
	assert(request("PATCH", "/"+root, `{"expectedParentId":null,"parentId":null,"unknown":true}`, 0), 422)
	assert(move(root, ptr(a), nil), 200)
	// Opposite simultaneous moves cannot both succeed or introduce a cycle.
	var responses [2]*httptest.ResponseRecorder
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); responses[0] = move(a, nil, ptr(b)) }()
	go func() { defer wg.Done(); responses[1] = move(b, nil, ptr(a)) }()
	wg.Wait()
	codes := map[int]int{}
	for _, response := range responses {
		codes[response.Code]++
	}
	if codes[200] != 1 || codes[422] != 1 {
		t.Fatalf("opposite move outcomes %v", codes)
	}
	// A 32-level branch is readable; subtree height also counts when moving it.
	var previous *string
	var deepest string
	for i := 1; i <= 32; i++ {
		id := fmt.Sprintf("55555555-5555-4555-8555-%012d", i)
		create(id, 0, previous)
		previous = ptr(id)
		deepest = id
	}
	d = readDetail(request("GET", "/"+deepest, "", 0))
	if len(d.Ancestors) != 31 {
		t.Fatal("maximum-depth ancestors incorrect")
	}
	branchRoot := "55555555-5555-4555-8555-000000000001"
	assert(move(branchRoot, nil, ptr(root)), 422)
	assert(move(root, nil, ptr(deepest)), 422)
	// Moving a single node below depth 31 succeeds, but its child cannot follow.
	parent31 := "55555555-5555-4555-8555-000000000031"
	assert(move(root, nil, ptr(parent31)), 200)
	assert(move(branchRoot, nil, nil), 200)
	// UUID pagination is bounded and excludes other owners.
	for i := 0; i < 55; i++ {
		id := fmt.Sprintf("66666666-6666-4666-8666-%012d", i)
		create(id, 0, nil)
		assert(request("POST", "/"+id+"/view", `{}`, 0), 200)
	}
	items, next := readItems(request("GET", "?parentId=root", "", 0))
	if len(items) != 50 || next == nil {
		t.Fatal("root page not bounded")
	}
	second, last := readItems(request("GET", "?parentId=root&cursor="+*next, "", 0))
	if len(second) == 0 || last != nil {
		t.Fatal("continuation incorrect")
	}
	for _, item := range append(items, second...) {
		if item.ID == foreign || item.ParentID != nil {
			t.Fatal("list leaked foreign note or descendants")
		}
	}
	items, recentCursor := readItems(request("GET", "?view=recent", "", 0))
	if len(items) != 50 || recentCursor != nil || items[0].ID != "66666666-6666-4666-8666-000000000054" {
		t.Fatal("recent list order or bound incorrect")
	}
	if snapshot() != before {
		t.Fatal("moves or recents changed saved content/revision/receipt")
	}
	// Trashed notes cannot appear in any mode or act as move destinations.
	trashed := "77777777-7777-4777-8777-777777777777"
	create(trashed, 0, nil)
	if _, err = pool.Exec(ctx, `UPDATE public.mindmax_notes SET deleted_at=clock_timestamp(),favorite=true,last_viewed_at=clock_timestamp() WHERE id=$1`, trashed); err != nil {
		t.Fatal(err)
	}
	assert(request("GET", "/"+trashed, "", 0), 404)
	assert(request("GET", "?parentId="+trashed, "", 0), 404)
	assert(request("PUT", "/"+trashed+"/favorite", `{"favorite":true}`, 0), 404)
	assert(request("POST", "/"+trashed+"/view", `{}`, 0), 404)
	assert(move(trashed, nil, nil), 404)
	assert(move(branchRoot, nil, ptr(trashed)), 404)
	for _, query := range []string{"?parentId=root&cursor=77777777-7777-4777-8777-777777777776", "?view=favorites", "?view=recent"} {
		visible, _ := readItems(request("GET", query, "", 0))
		for _, item := range visible {
			if item.ID == trashed {
				t.Fatal("navigation exposed trashed note")
			}
		}
	}
	// Backlinks (UI refresh 10): own notes outside Trash that link to the note with #note=<id>.
	linkTo := func(id, target string) {
		t.Helper()
		body := `{"type":"doc","content":[{"type":"paragraph","attrs":{"id":"11111111-1111-4111-8111-111111111111"},"content":[{"type":"text","text":"see","marks":[{"type":"link","attrs":{"href":"#note=` + target + `"}}]}]}]}`
		if _, err := pool.Exec(ctx, `UPDATE public.mindmax_notes SET content=$2 WHERE id=$1`, id, body); err != nil {
			t.Fatal(err)
		}
	}
	linker, unrelated := "88888888-8888-4888-8888-888888888881", "88888888-8888-4888-8888-888888888882"
	create(linker, 0, nil)
	create(unrelated, 0, nil)
	linkTo(linker, root)
	linkTo(trashed, root) // in Trash: not listed
	linkTo(foreign, root) // another account: not listed
	linkTo(unrelated, a)  // links elsewhere
	backlinks := func(id string, account int) []Item {
		t.Helper()
		w := request("GET", "/"+id+"/backlinks", "", account)
		assert(w, 200)
		var page struct{ Items []Item }
		if json.Unmarshal(w.Body.Bytes(), &page) != nil {
			t.Fatal("invalid backlinks")
		}
		return page.Items
	}
	if got := backlinks(root, 0); len(got) != 1 || got[0].ID != linker {
		t.Fatalf("backlinks incorrect: %+v", got)
	}
	assert(request("GET", "/"+root+"/backlinks", "", 1), 404)
	assert(request("POST", "/"+root+"/backlinks", "", 0), 405)
	assert(request("GET", "/"+root+"/backlinks?x=1", "", 0), 400)
	if _, err = pool.Exec(ctx, `DELETE FROM public.mindmax_sessions WHERE user_id='user0';DELETE FROM public.mindmax_memberships WHERE user_id='user0'`); err != nil {
		t.Fatal(err)
	}
	assert(request("GET", "/"+root, "", 0), 401)
	assert(move(root, nil, nil), 401)
}
