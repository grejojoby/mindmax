package sharing

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/notes"
)

// TestEditSharesIntegration covers L3 stage 1: a person share that allows editing, the revision-checked save, the
// last editor, and every way the permission is refused.
func TestEditSharesIntegration(t *testing.T) {
	ctx, pool := disposableDB(t)
	tokens := []string{strings.Repeat("a", 43), strings.Repeat("b", 43), strings.Repeat("c", 43)}
	for i, u := range []string{"user0", "user1", "user2"} {
		ws := strings.Replace(u, "user", "workspace", 1)
		for _, q := range []string{
			`INSERT INTO mindmax_users(id,name,email,password_salt,password_hash) VALUES('` + u + `','Name ` + u + `','` + u + `@example.invalid',x'78',x'78')`,
			`INSERT INTO mindmax_workspaces(id,name) VALUES('` + ws + `','` + ws + `')`,
			`INSERT INTO mindmax_memberships VALUES('` + u + `','` + ws + `','owner')`,
		} {
			if _, err := pool.Exec(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
		sum := sha256.Sum256([]byte(tokens[i]))
		if _, err := pool.Exec(ctx, `INSERT INTO mindmax_sessions VALUES($1,$2,$3,$4)`, sum[:], u, ws, database.TS(time.Now().Add(24*time.Hour))); err != nil {
			t.Fatal(err)
		}
	}
	auth, err := identity.New(pool, "")
	if err != nil {
		t.Fatal(err)
	}
	h := &Handler{Pool: pool}
	mux := http.NewServeMux()
	mux.Handle("/api/v1/shares", auth.RequireSession(h))
	mux.Handle("/api/v1/shared/", auth.RequireFileSession(h))
	mux.Handle("/api/v1/notes/", auth.RequireSession(notes.New(pool)))
	do := func(method, path string, body any, account int) (int, map[string]any) {
		t.Helper()
		var rd bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&rd).Encode(body)
		}
		r := httptest.NewRequest(method, "http://127.0.0.1:9766"+path, &rd)
		r.Header.Set("Origin", "http://127.0.0.1:9766")
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: "mindmax_session", Value: tokens[account]})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	doc := func(text string) map[string]any {
		return map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "attrs": map[string]any{"id": "11111111-1111-4111-8111-111111111111"}, "content": []any{map[string]any{"type": "text", "text": text}}}}}
	}
	create := func(parent, title string) string {
		raw, _ := json.Marshal(doc("original"))
		tx, _ := pool.Begin(ctx)
		defer tx.Rollback()
		id, _, err := notes.CreateChild(ctx, tx, "user0", "workspace0", parent, title, raw)
		if err != nil {
			t.Fatal(err)
		}
		_ = tx.Commit()
		return id
	}
	top := create("", "Plan")
	child := create(top, "Details")
	other := create("", "Private")
	save := func(account int, share, note string, rev float64, text, mutation string) (int, map[string]any) {
		return do("POST", "/api/v1/shared/"+share+"/notes/"+note, map[string]any{"mutationId": mutation, "expectedRevision": rev, "title": "Plan v2", "schemaVersion": 1, "content": doc(text)}, account)
	}

	// Links can never edit; a read-only person share refuses saves.
	if c, _ := do("POST", "/api/v1/shares", map[string]any{"noteId": top, "link": true, "canEdit": true}, 0); c != 400 {
		t.Fatalf("an editable link must be refused: %d", c)
	}
	c, out := do("POST", "/api/v1/shares", map[string]any{"noteId": top, "recipientId": "user1", "includeChildren": true}, 0)
	if c != 201 || out["share"].(map[string]any)["canEdit"] != false {
		t.Fatalf("read-only share %d %v", c, out)
	}
	share := out["share"].(map[string]any)["id"].(string)
	if c, out := save(1, share, top, 1, "edited", "22222222-2222-4222-8222-222222222222"); c != 403 || out["code"] != "read_only" {
		t.Fatalf("a read-only share must refuse saves: %d %v", c, out)
	}

	// Allow editing: sharing again updates the same share.
	if c, out = do("POST", "/api/v1/shares", map[string]any{"noteId": top, "recipientId": "user1", "includeChildren": true, "canEdit": true}, 0); c != 201 || out["share"].(map[string]any)["id"] != share {
		t.Fatalf("allow editing %d %v", c, out)
	}
	c, out = do("GET", "/api/v1/shared/"+share+"/notes/"+child, nil, 1)
	if note := out["note"].(map[string]any); c != 200 || note["canEdit"] != true || note["revision"] != float64(1) {
		t.Fatalf("an editable shared note shows its revision: %d %v", c, out)
	}
	c, out = save(1, share, child, 1, "edited by user1", "33333333-3333-4333-8333-333333333333")
	if c != 200 || out["note"].(map[string]any)["revision"] != float64(2) {
		t.Fatalf("save %d %v", c, out)
	}
	// A lost acknowledgement replays exactly; the same identifier with other content is refused.
	if c, out = save(1, share, child, 1, "edited by user1", "33333333-3333-4333-8333-333333333333"); c != 200 || out["note"].(map[string]any)["revision"] != float64(2) {
		t.Fatalf("replay %d %v", c, out)
	}
	if c, _ = save(1, share, child, 1, "something else", "33333333-3333-4333-8333-333333333333"); c != 409 {
		t.Fatalf("a reused identifier must be refused: %d", c)
	}
	// A stale revision keeps both versions: 409 with the server copy, nothing overwritten.
	c, out = save(1, share, child, 1, "stale", "44444444-4444-4444-8444-444444444444")
	if c != 409 || out["code"] != "conflict" || !strings.Contains(string(mustJSON(out)), "edited by user1") {
		t.Fatalf("conflict %d %v", c, out)
	}

	// The note stays the owner's; the owner sees who saved it last, until the owner saves.
	var owner, editor string
	if err := pool.QueryRow(ctx, `SELECT owner_id,coalesce(edited_by,'') FROM mindmax_notes WHERE id=$1`, child).Scan(&owner, &editor); err != nil || owner != "user0" || editor != "user1" {
		t.Fatalf("owner %q editor %q %v", owner, editor, err)
	}
	if c, out = do("GET", "/api/v1/notes/"+child, nil, 0); c != 200 || out["lastEditedBy"] != "Name user1" {
		t.Fatalf("owner view %d %v", c, out)
	}
	if c, out = do("PUT", "/api/v1/notes/"+child, map[string]any{"mutationId": "55555555-5555-4555-8555-555555555555", "expectedRevision": 2, "title": "Mine", "schemaVersion": 1, "content": doc("owner again")}, 0); c != 200 {
		t.Fatalf("owner save %d %v", c, out)
	}
	if _, out = do("GET", "/api/v1/notes/"+child, nil, 0); out["lastEditedBy"] != nil {
		t.Fatalf("the owner's save clears the last editor: %v", out)
	}
	var versions int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM mindmax_note_versions WHERE note_id=$1`, child).Scan(&versions); err != nil || versions != 2 {
		t.Fatalf("each save keeps the previous version in history: %d %v", versions, err)
	}

	// Outside the share, another account, or a trashed note: nothing is saved.
	if c, _ = save(1, share, other, 1, "x", "66666666-6666-4666-8666-666666666666"); c != 404 {
		t.Fatalf("a note outside the share: %d", c)
	}
	if c, _ = save(2, share, top, 1, "x", "77777777-7777-4777-8777-777777777777"); c != 404 {
		t.Fatalf("another account: %d", c)
	}
	if c, _ = do("POST", "/api/v1/shared/"+share+"/notes/"+top, map[string]any{"mutationId": "88888888-8888-4888-8888-888888888888", "expectedRevision": 1, "title": "x", "schemaVersion": 1, "content": map[string]any{"type": "doc", "content": []any{map[string]any{"type": "script"}}}}, 1); c != 422 {
		t.Fatalf("invalid content: %d", c)
	}

	// Making it read-only again, or stopping it, refuses the next save.
	if c, _ = do("POST", "/api/v1/shares", map[string]any{"noteId": top, "recipientId": "user1", "includeChildren": true}, 0); c != 201 {
		t.Fatal("make read-only")
	}
	if c, _ = save(1, share, top, 1, "late", "99999999-9999-4999-8999-999999999999"); c != 403 {
		t.Fatalf("read-only again: %d", c)
	}
	var text string
	if err := pool.QueryRow(ctx, `SELECT content FROM mindmax_notes WHERE id=$1`, top).Scan(&text); err != nil || !strings.Contains(text, "original") {
		t.Fatalf("the note must be unchanged: %s %v", text, err)
	}
}
