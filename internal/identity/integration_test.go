package identity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"reflect"

	"encoding/json"
	"errors"
	"github.com/grejojoby/mindmax/db"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
)

// Separate from migration test's URL so go test ./... cannot race two fixtures.
// This test requires a disposable empty public schema and removes only its tables.
func TestAccountLifecycleIntegration(t *testing.T) {
	ctx, store := identityTestStore(t)
	pool := store.IdentityPool()
	var count int
	var err error
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	h, err := New(pool, "")
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:9766"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "http://127.0.0.1:9766")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	assertState := func(w *httptest.ResponseRecorder, setup, signedIn bool) {
		t.Helper()
		var state State
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &state) != nil || state.SetupRequired != setup || (state.User != nil) != signedIn || (state.Workspace != nil) != signedIn {
			t.Fatalf("unexpected session: status=%d body=%s", w.Code, w.Body.String())
		}
	}
	assertState(request("GET", "/api/v1/session", "", nil), true, false)
	input := credentials{Name: "Owner", Email: "OWNER@example.com", Password: "correct horse battery staple", WorkspaceName: "My workspace"}
	payload := func() string { b, _ := json.Marshal(input); return string(b) }
	var responses [2]*httptest.ResponseRecorder
	var wg sync.WaitGroup
	for i := range responses {
		wg.Add(1)
		go func(i int) { defer wg.Done(); responses[i] = request("POST", "/api/v1/setup", payload(), nil) }(i)
	}
	wg.Wait()
	var cookie *http.Cookie
	for _, w := range responses {
		if w.Code == 201 {
			cookie = w.Result().Cookies()[0]
		} else if w.Code != 409 {
			t.Fatalf("setup race status %d: %s", w.Code, w.Body.String())
		}
	}
	if cookie == nil {
		t.Fatal("no setup succeeded")
	}
	if w := request("POST", "/api/v1/setup", payload(), nil); w.Code != 409 {
		t.Fatalf("repeated setup: %d", w.Code)
	}
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_users`).Scan(&count); err != nil || count != 1 {
		t.Fatal("bootstrap created multiple owners")
	}
	assertState(request("GET", "/api/v1/session", "", cookie), false, true)
	assertState(request("GET", "/api/v1/session", "", nil), false, false)
	if w := request("POST", "/api/v1/logout", `{}`, cookie); w.Code != 200 {
		t.Fatalf("logout: %d", w.Code)
	}
	assertState(request("GET", "/api/v1/session", "", cookie), false, false)
	login := `{"email":" OWNER@example.com ","password":"correct horse battery staple"}`
	w := request("POST", "/api/v1/login", login, nil)
	if w.Code != 200 {
		t.Fatalf("login: %d %s", w.Code, w.Body.String())
	}
	cookie = w.Result().Cookies()[0]
	if _, err = pool.Exec(ctx, `UPDATE public.mindmax_sessions SET expires_at=CURRENT_TIMESTAMP-INTERVAL '1 second'`); err != nil {
		t.Fatal(err)
	}
	assertState(request("GET", "/api/v1/session", "", cookie), false, false)
	if w = request("POST", "/api/v1/login", `{"email":"owner@example.com","password":"wrong password long enough"}`, nil); w.Code != 401 {
		t.Fatalf("wrong credentials: %d", w.Code)
	}
	// Server-side recovery (P6.5): the administrator gets a one-time password, old sessions end, the old password
	// stops working, and the next sign-in must choose a new password.
	if _, err = ResetPassword(ctx, pool, "nobody@example.com"); !errors.Is(err, ErrNoAccount) {
		t.Fatalf("an unknown address: %v", err)
	}
	oneTime, err := ResetPassword(ctx, pool, " Owner@Example.com ")
	if err != nil || len(oneTime) < 15 {
		t.Fatalf("reset: %v", err)
	}
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_sessions`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("a reset must end the account's sessions: %d", count)
	}
	if w = request("POST", "/api/v1/login", `{"email":"owner@example.com","password":"correct horse battery staple"}`, nil); w.Code != 401 {
		t.Fatalf("the old password must stop working: %d", w.Code)
	}
	loginBody, _ := json.Marshal(map[string]string{"email": "owner@example.com", "password": oneTime})
	if w = request("POST", "/api/v1/login", string(loginBody), nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"mustChangePassword":true`) {
		t.Fatalf("sign-in with the one-time password: %d %s", w.Code, w.Body.String())
	}
	// The fixed buckets remain bounded under arbitrary repeated attempts.
	for i := 0; i < 12; i++ {
		if _, err = h.allowAttempt(ctx, "setup"); err != nil {
			t.Fatal(err)
		}
	}
	if allowed, err := h.allowAttempt(ctx, "setup"); err != nil || allowed {
		t.Fatal("rate limit not enforced")
	}
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_auth_limits`).Scan(&count); err != nil || count > 2 {
		t.Fatal("rate buckets unbounded")
	}
}

func identityTestStore(t *testing.T) (context.Context, *database.Store) {
	t.Helper()
	databaseURL := os.Getenv("MINDMAX_IDENTITY_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set MINDMAX_IDENTITY_TEST_DATABASE_URL to a disposable empty database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	store, err := database.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	var count int
	if err = store.IdentityPool().QueryRow(ctx, `SELECT (SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public')+(SELECT count(*) FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public')+(SELECT count(*) FROM pg_catalog.pg_type t JOIN pg_catalog.pg_namespace n ON n.oid=t.typnamespace WHERE n.nspname='public')`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("refusing nonempty public schema")
	}
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err := store.IdentityPool().Exec(cleanup, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
			t.Error(err)
		}
	})
	return ctx, store
}

func TestBrowserSetupMigrationPreservesExistingAccountIntegration(t *testing.T) {
	ctx, store := identityTestStore(t)
	pool := store.IdentityPool()
	// Install the immutable, already shipped migrations and their actual checksums.
	// This represents an existing version-2 database, rather than replaying a new
	// schema and merely deleting a ledger entry.
	if _, err := pool.Exec(ctx, `CREATE TABLE public.mindmax_schema_migrations(version integer PRIMARY KEY,checksum text NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"0001_foundation.sql", "0002_identity.sql"} {
		sql, err := db.Migrations.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, string(sql)); err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(sql)
		if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_schema_migrations VALUES($1,$2)`, i+1, hex.EncodeToString(digest[:])); err != nil {
			t.Fatal(err)
		}
	}
	salt, hash, err := hashPassword("existing account password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_users(id,name,email,password_salt,password_hash) VALUES('existing-user','Existing Owner','existing@example.invalid',$1,$2)`, salt, hash); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_workspaces(id,name) VALUES('existing-workspace','Existing Workspace');INSERT INTO public.mindmax_memberships(user_id,workspace_id,role) VALUES('existing-user','existing-workspace','owner');UPDATE public.mindmax_installation SET configured=true,setup_key_hash=decode(repeat('ab',32),'hex'),setup_key_expires_at=CURRENT_TIMESTAMP+INTERVAL '1 day' WHERE singleton`); err != nil {
		t.Fatal(err)
	}
	token, err := randomToken()
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte(token))
	if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_sessions(token_hash,user_id,workspace_id,expires_at) VALUES($1,'existing-user','existing-workspace',CURRENT_TIMESTAMP+INTERVAL '1 day')`, digest[:]); err != nil {
		t.Fatal(err)
	}
	snapshot := func() string {
		t.Helper()
		var rows string
		// Capture every retained field, including credential bytes and expiry times.
		err := pool.QueryRow(ctx, `SELECT json_build_array((SELECT json_agg(json_build_array(u.id,u.name,u.email,u.password_salt,u.password_hash,u.password_iterations,u.created_at)) FROM public.mindmax_users u),(SELECT json_agg(w) FROM public.mindmax_workspaces w),(SELECT json_agg(m) FROM public.mindmax_memberships m),(SELECT json_agg(s) FROM public.mindmax_sessions s),(SELECT configured FROM public.mindmax_installation))::text`).Scan(&rows)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	before := snapshot()
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err = store.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	if after := snapshot(); after != before {
		t.Fatal("migration changed account, membership, credentials or session data")
	}
	// Migration 0017 makes the installation's existing owner its administrator, and nothing else.
	var admin, mustChange bool
	if err = pool.QueryRow(ctx, `SELECT admin,must_change_password FROM public.mindmax_users WHERE id='existing-user'`).Scan(&admin, &mustChange); err != nil || !admin || mustChange {
		t.Fatalf("the existing owner must become administrator without a password change: %v %v %v", admin, mustChange, err)
	}
	var columns int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_schema='public' AND table_name='mindmax_installation' AND column_name LIKE 'setup_key%'`).Scan(&columns); err != nil || columns != 0 {
		t.Fatal("setup key columns remain")
	}
	h, err := New(pool, "")
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "http://127.0.0.1:9766/api/v1/session", nil)
	r.AddCookie(&http.Cookie{Name: cookieName, Value: token})
	state, err := h.state(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	expected := State{User: &User{ID: "existing-user", Name: "Existing Owner", Email: "existing@example.invalid", Admin: true}, Workspace: &Workspace{ID: "existing-workspace", Name: "Existing Workspace"}}
	if !reflect.DeepEqual(state, expected) {
		t.Fatalf("existing session identity changed: %+v", state)
	}
	for _, transfer := range []bool{false, true} {
		media := "application/json"
		if transfer {
			media = "application/octet-stream"
		}
		req := httptest.NewRequest("PUT", "http://127.0.0.1:9766/api/v1/attachments/test", nil)
		req.Header.Set("Origin", "http://127.0.0.1:9766")
		req.Header.Set("Content-Type", media)
		req.AddCookie(&http.Cookie{Name: cookieName, Value: token})
		w := &transferRecorder{ResponseRecorder: httptest.NewRecorder()}
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := PrincipalFromContext(r.Context())
			if !ok || p.UserID != "existing-user" {
				t.Error("missing session principal")
			}
			deadline, ok := r.Context().Deadline()
			remaining := time.Until(deadline)
			if !ok || (transfer && (remaining < 110*time.Second || remaining > 2*time.Minute)) || (!transfer && remaining > 8*time.Second) {
				t.Error("request timeout escaped its route boundary")
			}
			w.WriteHeader(204)
		})
		handler := h.RequireSession(next)
		if transfer {
			handler = h.RequireFileSession(next)
		}
		handler.ServeHTTP(w, req)
		if w.Code != 204 {
			t.Fatalf("protected handler status %d", w.Code)
		}
		if transfer && (w.read.IsZero() || w.write.IsZero()) {
			t.Error("transfer deadlines not extended")
		}
		if !transfer && (!w.read.IsZero() || !w.write.IsZero()) {
			t.Error("ordinary request deadlines changed")
		}
	}
	// Device requests bind their cached scope to the live cookie. A cookie change
	// between verification and PUT must not create an offline draft for a new owner.
	for _, test := range []struct {
		user, workspace string
		duplicate       bool
		status          int
	}{
		{"", "", false, 204},
		{"existing-user", "existing-workspace", false, 204},
		{"another-user", "existing-workspace", false, 401},
		{"existing-user", "another-workspace", false, 401},
		{"existing-user", "", false, 401},
		{"", "existing-workspace", false, 401},
		{"existing-user", "existing-workspace", true, 401},
	} {
		req := httptest.NewRequest("PUT", "http://127.0.0.1:9766/api/v1/notes/test", nil)
		req.Header.Set("Origin", "http://127.0.0.1:9766")
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: cookieName, Value: token})
		if test.user != "" {
			req.Header.Set("X-Mindmax-User", test.user)
		}
		if test.workspace != "" {
			req.Header.Set("X-Mindmax-Workspace", test.workspace)
		}
		if test.duplicate {
			req.Header.Add("X-Mindmax-User", test.user)
		}
		w := httptest.NewRecorder()
		h.RequireSession(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })).ServeHTTP(w, req)
		if w.Code != test.status {
			t.Fatalf("bound device request status %d want %d", w.Code, test.status)
		}
	}
	loggedIn, _, err := h.login(ctx, credentials{Email: "existing@example.invalid", Password: "existing account password"})
	if err != nil || !reflect.DeepEqual(loggedIn, expected) {
		t.Fatal("existing account cannot sign in after upgrade")
	}
	input := credentials{Name: "Another Owner", Email: "another@example.invalid", Password: "another long password", WorkspaceName: "Another Workspace"}
	body, _ := json.Marshal(input)
	req := httptest.NewRequest("POST", "http://127.0.0.1:9766/api/v1/setup", strings.NewReader(string(body)))
	req.Header.Set("Origin", "http://127.0.0.1:9766")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 409 {
		t.Fatal(fmt.Sprintf("configured upgraded installation accepted setup: %d", w.Code))
	}
}

type transferRecorder struct {
	*httptest.ResponseRecorder
	read, write time.Time
}

func (r *transferRecorder) SetReadDeadline(deadline time.Time) error  { r.read = deadline; return nil }
func (r *transferRecorder) SetWriteDeadline(deadline time.Time) error { r.write = deadline; return nil }
