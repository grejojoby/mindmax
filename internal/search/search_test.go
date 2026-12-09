package search

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/notes"
)

func TestWords(t *testing.T) {
	cases := map[string][]string{
		"Budget  MEETING!":         {"budget", "meeting"},
		"बैठक में चर्चा":           {"बैठक", "में", "चर्चा"},
		"a & b | !c:* (d) <e> 'f'": {"a", "b", "c", "d", "e", "f"},
		"   ":                      nil,
		"kal meeting mein discuss": {"kal", "meeting", "mein", "discuss"},
	}
	for in, want := range cases {
		if got := Words(in); !reflect.DeepEqual(got, want) {
			t.Fatalf("Words(%q) = %q, want %q", in, got, want)
		}
	}
	if len(Words(strings.Repeat("w ", 20))) != maxWords {
		t.Fatal("the number of words must be bounded")
	}
	if prefixQuery([]string{"a", "बैठ"}) != `"a"* AND "बैठ"*` {
		t.Fatal("prefixQuery")
	}
}

func disposableDB(t *testing.T) (context.Context, *database.DB) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	pool := database.OpenTest(t)
	var err error
	for _, u := range []string{"user0", "user1", "user2"} {
		ws := strings.Replace(u, "user", "workspace", 1)
		for _, q := range []string{
			`INSERT INTO mindmax_users(id,name,email,password_salt,password_hash) VALUES('` + u + `','Name ` + u + `','` + u + `@example.invalid',x'01',x'01')`,
			`INSERT INTO mindmax_workspaces(id,name) VALUES('` + ws + `','` + ws + `')`,
			`INSERT INTO mindmax_memberships VALUES('` + u + `','` + ws + `','owner')`,
		} {
			if _, err = pool.Exec(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
	}
	return ctx, pool
}

func TestSearchIntegration(t *testing.T) {
	ctx, pool := disposableDB(t)
	h := &Handler{Pool: pool}
	p0 := identity.Principal{UserID: "user0", WorkspaceID: "workspace0"}
	p1 := identity.Principal{UserID: "user1", WorkspaceID: "workspace1"}
	p2 := identity.Principal{UserID: "user2", WorkspaceID: "workspace2"}
	doc := func(texts ...string) json.RawMessage {
		var blocks []any
		for _, s := range texts {
			blocks = append(blocks, map[string]any{"type": "paragraph", "attrs": map[string]any{"id": notes.NewID()}, "content": []any{map[string]any{"type": "text", "text": s}}})
		}
		b, _ := json.Marshal(map[string]any{"type": "doc", "content": blocks})
		return b
	}
	create := func(p identity.Principal, parent, title string, texts ...string) string {
		tx, _ := pool.Begin(ctx)
		defer tx.Rollback()
		id, _, err := notes.CreateChild(ctx, tx, p.UserID, p.WorkspaceID, parent, title, doc(texts...))
		if err != nil {
			t.Fatal(err)
		}
		_ = tx.Commit()
		return id
	}
	find := func(p identity.Principal, q string) []Result {
		t.Helper()
		r, err := h.Search(ctx, p, q, 20)
		if err != nil {
			t.Fatalf("search %q: %v", q, err)
		}
		return r
	}
	ids := func(rs []Result) []string {
		var out []string
		for _, r := range rs {
			out = append(out, r.NoteID)
		}
		return out
	}

	budget := create(p0, "", "Budget review", "We discussed the marketing budget for next quarter.")
	hindi := create(p0, "", "कल की बैठक", "कल की बैठक में बजट पर चर्चा हुई।")
	hinglish := create(p0, "", "Standup notes", "Kal meeting mein budget discuss kiya, sab log the.")
	meetings := create(p0, "", "Notes", "Three meetings were held this week.")
	other := create(p1, "", "Budget secrets", "Another account's budget.")

	// English: exact words, prefixes while typing, and stemmed forms.
	if got := ids(find(p0, "marketing budget")); !reflect.DeepEqual(got, []string{budget}) {
		t.Fatalf("English words: %v", got)
	}
	if got := ids(find(p0, "market")); len(got) != 1 || got[0] != budget {
		t.Fatalf("prefix while typing: %v", got)
	}
	if got := ids(find(p0, "meeting")); !contains(got, meetings) || !contains(got, hinglish) {
		t.Fatalf("'meeting' must find 'meetings' (stem) and the Hinglish note: %v", got)
	}
	// Hindi in Devanagari, whole words and prefixes; Hinglish in Roman script.
	if got := ids(find(p0, "चर्चा")); !reflect.DeepEqual(got, []string{hindi}) {
		t.Fatalf("Hindi word: %v", got)
	}
	if got := ids(find(p0, "बैठ")); !reflect.DeepEqual(got, []string{hindi}) {
		t.Fatalf("Hindi prefix: %v", got)
	}
	if got := ids(find(p0, "kal mein")); !reflect.DeepEqual(got, []string{hinglish}) {
		t.Fatalf("Hinglish: %v", got)
	}
	// A title match ranks above a body match.
	if got := ids(find(p0, "budget")); len(got) < 2 || got[0] != budget {
		t.Fatalf("the title match must come first: %v", got)
	}
	// Snippets mark the matched words and carry no markup.
	rs := find(p0, "marketing")
	if !strings.Contains(rs[0].Snippet, MarkStart+"marketing"+MarkEnd) || strings.Contains(rs[0].Snippet, "<b>") {
		t.Fatalf("snippet %q", rs[0].Snippet)
	}
	// Query syntax is never interpreted.
	if _, err := h.Search(ctx, p0, `budget & !:* | ') ;--`, 20); err != nil {
		t.Fatalf("operators in a query must be plain text: %v", err)
	}
	if got := find(p0, "  !!  "); len(got) != 0 {
		t.Fatalf("a query without words finds nothing: %v", got)
	}
	// Another account's notes never appear.
	if contains(ids(find(p0, "secrets")), other) || contains(ids(find(p1, "marketing")), budget) {
		t.Fatal("search must not cross accounts")
	}

	// Edits are searchable at once; old text is not.
	tx, _ := pool.Begin(ctx)
	var rev int64
	_ = tx.QueryRow(ctx, `SELECT revision FROM mindmax_notes WHERE id=$1`, budget).Scan(&rev)
	if _, ok, err := notes.ReplaceIfRevision(ctx, tx, p0.UserID, p0.WorkspaceID, budget, rev, "Budget review", doc("Sales forecast only.")); err != nil || !ok {
		t.Fatal(err)
	}
	_ = tx.Commit()
	if got := ids(find(p0, "marketing")); len(got) != 0 {
		t.Fatalf("outdated text must not match: %v", got)
	}
	if got := ids(find(p0, "forecast")); !reflect.DeepEqual(got, []string{budget}) {
		t.Fatalf("new text must match: %v", got)
	}
	// Trashed notes are excluded.
	if _, err := pool.Exec(ctx, `UPDATE mindmax_notes SET deleted_at=mm_now() WHERE id=$1`, meetings); err != nil {
		t.Fatal(err)
	}
	if contains(ids(find(p0, "meetings")), meetings) {
		t.Fatal("trashed notes must not match")
	}

	// Shared notes: visible to the recipient while shared, with sub-notes only when included.
	child := create(p0, hindi, "Follow-up", "Vendor quotes are due Friday.")
	shareID := notes.NewID()
	if _, err := pool.Exec(ctx, `INSERT INTO mindmax_shares(id,owner_id,workspace_id,note_id,recipient_id,include_children) VALUES($1,'user0','workspace0',$2,'user2',false)`, shareID, hindi); err != nil {
		t.Fatal(err)
	}
	r := find(p2, "चर्चा")
	if len(r) != 1 || r[0].NoteID != hindi || r[0].ShareID != shareID || r[0].OwnerName != "Name user0" {
		t.Fatalf("shared note for the recipient: %+v", r)
	}
	if len(find(p2, "vendor")) != 0 {
		t.Fatal("a sub-note must not match unless the share includes sub-notes")
	}
	if len(find(p1, "चर्चा")) != 0 {
		t.Fatal("a third account must not see shared notes")
	}
	if _, err := pool.Exec(ctx, `UPDATE mindmax_shares SET include_children=true WHERE id=$1`, shareID); err != nil {
		t.Fatal(err)
	}
	if got := find(p2, "vendor"); len(got) != 1 || got[0].NoteID != child {
		t.Fatalf("an included sub-note must match: %+v", got)
	}
	if _, err := pool.Exec(ctx, `UPDATE mindmax_shares SET revoked_at=mm_now() WHERE id=$1`, shareID); err != nil {
		t.Fatal(err)
	}
	if len(find(p2, "चर्चा")) != 0 || len(find(p2, "vendor")) != 0 {
		t.Fatal("revoking a share must remove its notes from search at once")
	}

	// Project scope (P7.4): only the project's notes; "none" only notes outside every project; no shared notes.
	project := notes.NewID()
	if _, err := pool.Exec(ctx, `INSERT INTO mindmax_projects(id,owner_id,workspace_id,name) VALUES($1,'user0','workspace0','Launch')`, project); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE mindmax_notes SET project_id=$1 WHERE id=$2`, project, hinglish); err != nil {
		t.Fatal(err)
	}
	scoped := func(p identity.Principal, q, project string) []string {
		t.Helper()
		r, err := h.SearchIn(ctx, p, q, 20, Scope{Project: project})
		if err != nil {
			t.Fatalf("scoped search %q: %v", q, err)
		}
		return ids(r)
	}
	if got := scoped(p0, "budget", project); !reflect.DeepEqual(got, []string{hinglish}) {
		t.Fatalf("project scope: %v", got)
	}
	if got := scoped(p0, "budget", "none"); contains(got, hinglish) || !contains(got, budget) {
		t.Fatalf("no-project scope: %v", got)
	}
	if got := scoped(p1, "budget", project); len(got) != 0 {
		t.Fatalf("another account's project must find nothing: %v", got)
	}
	again := notes.NewID()
	if _, err := pool.Exec(ctx, `INSERT INTO mindmax_shares(id,owner_id,workspace_id,note_id,recipient_id,include_children) VALUES($1,'user0','workspace0',$2,'user2',true)`, again, hindi); err != nil {
		t.Fatal(err)
	}
	if len(find(p2, "चर्चा")) != 1 || len(scoped(p2, "चर्चा", "none")) != 0 {
		t.Fatal("a scoped search must leave out notes shared with the person")
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func TestSearchDevanagariStemmingAndTrashLifecycle(t *testing.T) {
	ctx, pool := disposableDB(t)
	h := &Handler{Pool: pool}
	p0 := identity.Principal{UserID: "user0", WorkspaceID: "workspace0"}
	mk := func(title, text string) string {
		tx, _ := pool.Begin(ctx)
		defer tx.Rollback()
		b, _ := json.Marshal(map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "attrs": map[string]any{"id": notes.NewID()}, "content": []any{map[string]any{"type": "text", "text": text}}}}})
		id, _, err := notes.CreateChild(ctx, tx, p0.UserID, p0.WorkspaceID, "", title, b)
		if err != nil {
			t.Fatal(err)
		}
		_ = tx.Commit()
		return id
	}
	has := func(q, id string) bool {
		t.Helper()
		r, err := h.Search(ctx, p0, q, 20)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range r {
			if x.NoteID == id {
				return true
			}
		}
		return false
	}
	dev := mk("Hindi", "मीटिंग में बजट पर चर्चा")
	for _, q := range []string{"बजट", "मीटि", "चर्चा"} {
		if !has(q, dev) {
			t.Fatalf("Devanagari query %q must find the note", q)
		}
	}
	hing := mk("Roman", "Kal meeting mein budget discuss kiya")
	if !has("budget", hing) || has("budget", dev) {
		t.Fatal("Hinglish query budget finds the Roman note only")
	}
	run := mk("Exercise", "We run every morning")
	if !has("running", run) {
		t.Fatal("english stemming: running must find run")
	}
	if _, err := pool.Exec(ctx, `UPDATE mindmax_notes SET deleted_at=mm_now() WHERE id=$1`, dev); err != nil {
		t.Fatal(err)
	}
	if has("बजट", dev) {
		t.Fatal("a trashed note leaves the index")
	}
	if _, err := pool.Exec(ctx, `UPDATE mindmax_notes SET deleted_at=NULL WHERE id=$1`, dev); err != nil {
		t.Fatal(err)
	}
	if !has("बजट", dev) {
		t.Fatal("a restored note returns to the index")
	}
}
