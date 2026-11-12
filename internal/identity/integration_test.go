package identity

import (
	"context"
	"encoding/json"
	"errors"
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
	databaseURL := os.Getenv("MINDMAX_IDENTITY_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set MINDMAX_IDENTITY_TEST_DATABASE_URL to a disposable empty database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store, err := database.Open(ctx, databaseURL)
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
		if _, err := pool.Exec(context.Background(), `DROP TABLE IF EXISTS public.mindmax_sessions,public.mindmax_auth_limits,public.mindmax_memberships,public.mindmax_workspaces,public.mindmax_users,public.mindmax_installation,public.mindmax_metadata,public.mindmax_schema_migrations`); err != nil {
			t.Error(err)
		}
	}()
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
	oldKey, err := RotateSetupKey(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	key, err := RotateSetupKey(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	input := credentials{SetupKey: oldKey, Name: "Owner", Email: "OWNER@example.com", Password: "correct horse battery staple", WorkspaceName: "My workspace"}
	payload := func() string { b, _ := json.Marshal(input); return string(b) }
	if got := request("POST", "/api/v1/setup", payload(), nil); got.Code != 401 {
		t.Fatalf("rotated key accepted: %d", got.Code)
	}
	input.SetupKey = key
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
	if _, err = RotateSetupKey(ctx, pool); !errors.Is(err, ErrConfigured) {
		t.Fatal("setup key can be recreated after setup")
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
