package sharing

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/grejojoby/mindmax/internal/attachments"
	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/notes"
	"github.com/jackc/pgx/v5/pgxpool"
)

const png = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89\x00\x00\x00\rIDATx\x9cc\xf8\xff\xff?\x00\x05\xfe\x02\xfe\xa7\x9a\xa0\xa0\x00\x00\x00\x00IEND\xaeB`\x82"

func disposableDB(t *testing.T) (context.Context, *pgxpool.Pool) {
	t.Helper()
	databaseURL := os.Getenv("MINDMAX_SHARING_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set MINDMAX_SHARING_TEST_DATABASE_URL to a disposable empty database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	store, err := database.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	pool := store.IdentityPool()
	var count int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("refusing a nonempty public schema (%d, %v)", count, err)
	}
	t.Cleanup(func() {
		c, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if _, err := pool.Exec(c, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
			t.Error(err)
		}
	})
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	return ctx, pool
}

func TestSharingIntegration(t *testing.T) {
	ctx, pool := disposableDB(t)
	// user0 is the administrator; user1 and user2 are other accounts.
	tokens := []string{strings.Repeat("a", 43), strings.Repeat("b", 43), strings.Repeat("c", 43)}
	for i, u := range []string{"user0", "user1", "user2"} {
		ws := strings.Replace(u, "user", "workspace", 1)
		for _, q := range []string{
			`INSERT INTO public.mindmax_users(id,name,email,password_salt,password_hash,admin) VALUES('` + u + `','Name ` + u + `','` + u + `@example.invalid','x','x',` + map[bool]string{true: "true", false: "false"}[i == 0] + `)`,
			`INSERT INTO public.mindmax_workspaces(id,name) VALUES('` + ws + `','` + ws + `')`,
			`INSERT INTO public.mindmax_memberships VALUES('` + u + `','` + ws + `','owner')`,
		} {
			if _, err := pool.Exec(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
		sum := sha256.Sum256([]byte(tokens[i]))
		if _, err := pool.Exec(ctx, `INSERT INTO public.mindmax_sessions VALUES($1,$2,$3,CURRENT_TIMESTAMP+INTERVAL '1 day')`, sum[:], u, ws); err != nil {
			t.Fatal(err)
		}
	}
	auth, err := identity.New(pool, "")
	if err != nil {
		t.Fatal(err)
	}
	files, err := attachments.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	att := attachments.New(pool, files)
	h := &Handler{Pool: pool, Blob: att.OpenBlob}
	mux := http.NewServeMux()
	mux.Handle("/api/v1/shares", auth.RequireSession(h))
	mux.Handle("/api/v1/shares/", auth.RequireSession(h))
	mux.Handle("/api/v1/shared", auth.RequireSession(h))
	mux.Handle("/api/v1/shared/", auth.RequireFileSession(h))
	mux.Handle("/api/v1/links/", http.HandlerFunc(h.Links))
	mux.Handle("/", auth)

	do := func(method, path string, body any, account int, header ...string) (int, map[string]any, []byte) {
		t.Helper()
		var rd bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&rd).Encode(body)
		}
		r := httptest.NewRequest(method, "http://127.0.0.1:9766"+path, &rd)
		r.Header.Set("Origin", "http://127.0.0.1:9766")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Mindmax-Request", "1")
		for i := 0; i+1 < len(header); i += 2 {
			r.Header.Set(header[i], header[i+1])
		}
		if account >= 0 {
			r.AddCookie(&http.Cookie{Name: "mindmax_session", Value: tokens[account]})
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out, w.Body.Bytes()
	}
	doc := func(text string) json.RawMessage {
		b, _ := json.Marshal(map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "attrs": map[string]any{"id": notes.NewID()}, "content": []any{map[string]any{"type": "text", "text": text}}}}})
		return b
	}
	create := func(owner, ws, parent, title, text string) string {
		tx, _ := pool.Begin(ctx)
		defer tx.Rollback(ctx)
		id, _, err := notes.CreateChild(ctx, tx, owner, ws, parent, title, doc(text))
		if err != nil {
			t.Fatal(err)
		}
		_ = tx.Commit(ctx)
		return id
	}
	top := create("user0", "workspace0", "", "Plan", "top secret plan")
	child := create("user0", "workspace0", top, "Details", "the details")
	grand := create("user0", "workspace0", child, "Deeper", "deeper still")
	other := create("user0", "workspace0", "", "Private", "not shared")
	p0 := identity.Principal{UserID: "user0", WorkspaceID: "workspace0"}
	_, err = att.Ingest(ctx, p0, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", top, "top.png", strings.NewReader(png))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := att.Ingest(ctx, p0, "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", child, "child.png", strings.NewReader(png)); err != nil {
		t.Fatal(err)
	}

	// Preview shows exactly what would be shared.
	code, out, _ := do("GET", "/api/v1/shares/preview?noteId="+top, nil, 0)
	if code != 200 || len(out["notes"].([]any)) != 1 {
		t.Fatalf("preview without sub-notes %d %v", code, out)
	}
	code, out, _ = do("GET", "/api/v1/shares/preview?noteId="+top+"&includeChildren=true", nil, 0)
	if code != 200 || len(out["notes"].([]any)) != 3 {
		t.Fatalf("preview with sub-notes %d %v", code, out)
	}
	if code, _, _ = do("GET", "/api/v1/shares/preview?noteId="+top, nil, 1); code != 404 {
		t.Fatalf("another account must not preview: %d", code)
	}

	// Share the note alone with user1.
	code, out, _ = do("POST", "/api/v1/shares", map[string]any{"noteId": top, "recipientId": "user1"}, 0)
	if code != 201 {
		t.Fatalf("share %d %v", code, out)
	}
	shareID := out["share"].(map[string]any)["id"].(string)
	code, out, _ = do("GET", "/api/v1/shared", nil, 1)
	if code != 200 || len(out["shares"].([]any)) != 1 {
		t.Fatalf("shared with me %d %v", code, out)
	}
	if code, out, _ = do("GET", "/api/v1/shared", nil, 2); len(out["shares"].([]any)) != 0 {
		t.Fatal("a third account must see nothing")
	}
	read := func(account int, id string) int {
		c, _, _ := do("GET", "/api/v1/shared/"+shareID+"/notes/"+id, nil, account)
		return c
	}
	code, out, _ = do("GET", "/api/v1/shared/"+shareID+"/notes/"+top, nil, 1)
	if code != 200 || !strings.Contains(string(mustJSON(out)), "top secret plan") || len(out["note"].(map[string]any)["children"].([]any)) != 0 {
		t.Fatalf("read shared note %d %v", code, out)
	}
	if read(1, child) != 404 || read(1, other) != 404 || read(2, top) != 404 {
		t.Fatal("only the shared note may be read, and only by its recipient")
	}
	if c, _, body := do("GET", "/api/v1/shared/"+shareID+"/files/aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", nil, 1); c != 200 || string(body) != png {
		t.Fatalf("shared file %d", c)
	}
	if c, _, _ := do("GET", "/api/v1/shared/"+shareID+"/files/bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", nil, 1); c != 404 {
		t.Fatal("a sub-note's file must not be readable without sub-notes")
	}
	// Read-only: nothing but GET, and no history or other paths.
	if c, _, _ := do("PUT", "/api/v1/shared/"+shareID+"/notes/"+top, map[string]any{}, 1); c == 200 {
		t.Fatal("a shared note must not be writable")
	}
	if c, _, _ := do("GET", "/api/v1/shared/"+shareID+"/versions/"+top, nil, 1); c != 404 {
		t.Fatal("history must not be reachable through a share")
	}
	// Another account cannot revoke or reshare the owner's note.
	if c, _, _ := do("DELETE", "/api/v1/shares/"+shareID, nil, 1); c != 404 {
		t.Fatal("only the owner may revoke")
	}
	if c, _, _ := do("POST", "/api/v1/shares", map[string]any{"noteId": top, "recipientId": "user2"}, 1); c != 404 {
		t.Fatal("only the owner may share")
	}

	// Sharing again with sub-notes widens the same share.
	code, out, _ = do("POST", "/api/v1/shares", map[string]any{"noteId": top, "recipientId": "user1", "includeChildren": true}, 0)
	if code != 201 || out["share"].(map[string]any)["id"] != shareID {
		t.Fatalf("reshare must update the same share %d %v", code, out)
	}
	if read(1, child) != 200 || read(1, grand) != 200 || read(1, other) != 404 {
		t.Fatal("with sub-notes every descendant, and nothing else, is readable")
	}
	if c, _, _ := do("GET", "/api/v1/shared/"+shareID+"/files/bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", nil, 1); c != 200 {
		t.Fatal("a sub-note's file is readable with sub-notes")
	}
	// A trashed sub-note disappears from the share.
	if _, err := pool.Exec(ctx, `UPDATE public.mindmax_notes SET deleted_at=now() WHERE id=$1`, grand); err != nil {
		t.Fatal(err)
	}
	if read(1, grand) != 404 {
		t.Fatal("a trashed note must not be readable")
	}

	// A secret link: readable without a session, only with the secret, until revoked.
	code, out, _ = do("POST", "/api/v1/shares", map[string]any{"noteId": top, "link": true}, 0)
	if code != 201 {
		t.Fatalf("link %d %v", code, out)
	}
	token := out["linkToken"].(string)
	linkID := out["share"].(map[string]any)["id"].(string)
	var stored []byte
	_ = pool.QueryRow(ctx, `SELECT link_hash FROM public.mindmax_shares WHERE id=$1`, linkID).Scan(&stored)
	if bytes.Contains(stored, []byte(token)) {
		t.Fatal("only the link's hash may be stored")
	}
	if c, info, _ := do("GET", "/api/v1/links/share", nil, -1, LinkHeader, token); c != 200 || info["rootId"] != top {
		t.Fatalf("link info %d %v", c, info)
	}
	if c, _, _ := do("GET", "/api/v1/links/notes/"+top, nil, -1, LinkHeader, token); c != 200 {
		t.Fatal("the link must read its note")
	}
	if c, _, _ := do("GET", "/api/v1/links/notes/"+child, nil, -1, LinkHeader, token); c != 404 {
		t.Fatal("a link without sub-notes must not read a sub-note")
	}
	if c, _, _ := do("GET", "/api/v1/links/notes/"+top, nil, -1, LinkHeader, strings.Repeat("z", 43)); c != 404 {
		t.Fatal("a wrong secret must not work")
	}
	code, out, _ = do("GET", "/api/v1/shares?noteId="+top, nil, 0)
	if code != 200 || len(out["shares"].([]any)) != 2 || strings.Contains(string(mustJSON(out)), token) {
		t.Fatalf("owner's list must show both shares and never the secret: %v", out)
	}
	if c, _, _ := do("DELETE", "/api/v1/shares/"+linkID, nil, 0); c != 200 {
		t.Fatal("revoke link")
	}
	if c, _, _ := do("GET", "/api/v1/links/notes/"+top, nil, -1, LinkHeader, token); c != 404 {
		t.Fatal("a revoked link must stop working at once")
	}
	if c, _, _ := do("DELETE", "/api/v1/shares/"+shareID, nil, 0); c != 200 {
		t.Fatal("revoke person")
	}
	if read(1, top) != 404 {
		t.Fatal("a revoked share must stop working at once")
	}

	// Removing a person ends their sessions and their shares.
	if c, _, _ := do("POST", "/api/v1/shares", map[string]any{"noteId": top, "recipientId": "user2"}, 0); c != 201 {
		t.Fatal("share with user2")
	}
	code, out, _ = do("GET", "/api/v1/shared", nil, 2)
	if len(out["shares"].([]any)) != 1 {
		t.Fatalf("share to user2: %v", out)
	}
	if c, _, _ := do("POST", "/api/v1/people/user2/remove", map[string]any{}, 1); c != 403 {
		t.Fatal("only the administrator may remove people")
	}
	if c, _, _ := do("POST", "/api/v1/people/user2/remove", map[string]any{}, 0); c != 200 {
		t.Fatal("remove person")
	}
	if c, _, _ := do("GET", "/api/v1/shared", nil, 2); c != 401 {
		t.Fatalf("a removed person's session must end: %d", c)
	}
	var live int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_shares WHERE recipient_id='user2' AND revoked_at IS NULL`).Scan(&live)
	if live != 0 {
		t.Fatal("a removed person's shares must be revoked")
	}

	// The administrator adds a person, who must change the one-time password before using Mindmax.
	code, out, _ = do("POST", "/api/v1/people", map[string]any{"name": "New Person", "email": "new@example.invalid"}, 0)
	if code != 201 {
		t.Fatalf("add person %d %v", code, out)
	}
	once := out["oneTimePassword"].(string)
	if len(once) != 20 {
		t.Fatal("one-time password length")
	}
	if c, _, _ := do("POST", "/api/v1/people", map[string]any{"name": "Dup", "email": "new@example.invalid"}, 0); c != 409 {
		t.Fatal("duplicate email must be refused")
	}
	if c, _, _ := do("POST", "/api/v1/people", map[string]any{"name": "X", "email": "x@example.invalid"}, 1); c != 403 {
		t.Fatal("only the administrator may add people")
	}
	r := httptest.NewRequest("POST", "http://127.0.0.1:9766/api/v1/login", strings.NewReader(`{"email":"new@example.invalid","password":"`+once+`"}`))
	r.Header.Set("Origin", "http://127.0.0.1:9766")
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Mindmax-Request", "1")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"mustChangePassword":true`) {
		t.Fatalf("one-time sign-in %d %s", w.Code, w.Body.String())
	}
	var cookie string
	for _, c := range w.Result().Cookies() {
		if c.Name == "mindmax_session" {
			cookie = c.Value
		}
	}
	as := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:9766"+path, strings.NewReader(body))
		r.Header.Set("Origin", "http://127.0.0.1:9766")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Mindmax-Request", "1")
		r.AddCookie(&http.Cookie{Name: "mindmax_session", Value: cookie})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	if w := as("GET", "/api/v1/shared", ""); w.Code != 403 {
		t.Fatalf("features must wait for a new password: %d", w.Code)
	}
	if w := as("POST", "/api/v1/password", `{"currentPassword":"wrong-password-123456","newPassword":"a brand new password"}`); w.Code != 401 {
		t.Fatalf("wrong current password: %d", w.Code)
	}
	if w := as("POST", "/api/v1/password", `{"currentPassword":"`+once+`","newPassword":"a brand new password"}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"mustChangePassword":false`) {
		t.Fatalf("change password: %d %s", w.Code, w.Body.String())
	}
	if w := as("GET", "/api/v1/shared", ""); w.Code != 200 {
		t.Fatalf("features after the change: %d", w.Code)
	}
	if w := as("GET", "/api/v1/people/directory", ""); w.Code != 200 || strings.Contains(w.Body.String(), "user2@") {
		t.Fatalf("directory must list active people only: %s", w.Body.String())
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }
