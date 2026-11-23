package syncfeed

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
)

func TestFeedIntegration(t *testing.T) {
	u := os.Getenv("MINDMAX_SYNC_TEST_DATABASE_URL")
	if u == "" {
		t.Skip("set MINDMAX_SYNC_TEST_DATABASE_URL to a disposable empty database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store, err := database.Open(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	pool := store.IdentityPool()
	var count int
	err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public')+(SELECT count(*) FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public')+(SELECT count(*) FROM pg_catalog.pg_type t JOIN pg_catalog.pg_namespace n ON n.oid=t.typnamespace WHERE n.nspname='public')`).Scan(&count)
	if err != nil || count != 0 {
		t.Fatal("refusing nonempty public schema", err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, e := pool.Exec(cleanup, `DROP FUNCTION IF EXISTS public.mindmax_record_note_change() CASCADE; DROP TABLE IF EXISTS public.mindmax_meeting_jobs,public.mindmax_meeting_chunks,public.mindmax_meetings,public.mindmax_meeting_settings,public.mindmax_sync_changes,public.mindmax_sync_counters,public.mindmax_note_versions,public.mindmax_attachments,public.mindmax_notes,public.mindmax_sessions,public.mindmax_auth_limits,public.mindmax_memberships,public.mindmax_workspaces,public.mindmax_users,public.mindmax_installation,public.mindmax_metadata,public.mindmax_schema_migrations`); e != nil {
			t.Error(e)
		}
	}()
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	tokens := []string{strings.Repeat("a", 43), strings.Repeat("b", 43)}
	for i, token := range tokens {
		user, space := fmt.Sprintf("user%d", i), fmt.Sprintf("space%d", i)
		sum := sha256.Sum256([]byte(token))
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO public.mindmax_users(id,name,email,password_salt,password_hash) VALUES($1,$1,$2,'x','x')`, []any{user, user + "@example.invalid"}},
			{`INSERT INTO public.mindmax_workspaces(id,name) VALUES($1,$1)`, []any{space}},
			{`INSERT INTO public.mindmax_memberships VALUES($1,$2,'owner')`, []any{user, space}},
			{`INSERT INTO public.mindmax_sessions VALUES($1,$2,$3,CURRENT_TIMESTAMP+INTERVAL '1 day')`, []any{sum[:], user, space}},
		} {
			if _, err = pool.Exec(ctx, q.sql, q.args...); err != nil {
				t.Fatal(err)
			}
		}
	}
	auth, err := identity.New(pool, "")
	if err != nil {
		t.Fatal(err)
	}
	handler := auth.RequireSession(New(pool))
	get := func(query string, account int) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://127.0.0.1:9766/api/v1/sync/changes"+query, nil)
		if account >= 0 {
			r.AddCookie(&http.Cookie{Name: "mindmax_session", Value: tokens[account]})
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	if w := get("", -1); w.Code != 401 {
		t.Fatalf("anonymous %d", w.Code)
	}
	for i := 1; i <= 3; i++ {
		id := fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
		if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_notes(id,owner_id,workspace_id,title,schema_version,content,revision,latest_mutation_id,latest_payload_hash) VALUES($1,'user0','space0','Note',1,'{"type":"doc","content":[]}',1,$1,decode(repeat('aa',32),'hex'))`, id); err != nil {
			t.Fatal(err)
		}
	}
	type page struct {
		Changes []change `json:"changes"`
		Next    string   `json:"nextCursor"`
		More    bool     `json:"hasMore"`
	}
	first := get("?limit=2", 0)
	var a page
	if first.Code != 200 || json.Unmarshal(first.Body.Bytes(), &a) != nil || len(a.Changes) != 2 || !a.More {
		t.Fatalf("first page: %d %s", first.Code, first.Body.String())
	}
	second := get("?after="+a.Next, 0)
	var b page
	if second.Code != 200 || json.Unmarshal(second.Body.Bytes(), &b) != nil || len(b.Changes) != 1 || b.More {
		t.Fatalf("second page: %d %s", second.Code, second.Body.String())
	}
	if w := get("?after="+a.Next, 1); w.Code != 400 {
		t.Fatalf("cross scope cursor %d", w.Code)
	}
	if w := get("?after="+cursor(tag("user0", "space0"), 99), 0); w.Code != 410 || !strings.Contains(w.Body.String(), `"code":"resync-required"`) || !strings.Contains(w.Body.String(), `"reason":"ahead"`) || !strings.Contains(w.Body.String(), `"resumeCursor":"`+cursor(tag("user0", "space0"), 3)+`"`) {
		t.Fatalf("future cursor %d %s", w.Code, w.Body.String())
	}
	empty := get("", 1)
	var c page
	if empty.Code != 200 || json.Unmarshal(empty.Body.Bytes(), &c) != nil || len(c.Changes) != 0 {
		t.Fatalf("owner isolation: %d %s", empty.Code, empty.Body.String())
	}
	if _, err = pool.Exec(ctx, `UPDATE public.mindmax_notes SET last_viewed_at=clock_timestamp() WHERE id='00000000-0000-4000-8000-000000000001'`); err != nil {
		t.Fatal(err)
	}
	if w := get("?after="+b.Next, 0); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &c) != nil || len(c.Changes) != 0 || c.Next != b.Next {
		t.Fatalf("view generated event: %d %s", w.Code, w.Body.String())
	}

	stateHandler := auth.RequireSession(http.HandlerFunc(New(pool).State))
	getState := func(id string, account int) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://127.0.0.1:9766/api/v1/sync/state/"+id, nil)
		if account >= 0 {
			r.AddCookie(&http.Cookie{Name: "mindmax_session", Value: tokens[account]})
		}
		w := httptest.NewRecorder()
		stateHandler.ServeHTTP(w, r)
		return w
	}
	id := "00000000-0000-4000-8000-000000000001"
	if w := getState(id, -1); w.Code != 401 {
		t.Fatalf("anonymous state: %d", w.Code)
	}
	if w := getState(id, 1); w.Code != 404 {
		t.Fatalf("other owner state: %d", w.Code)
	}
	if w := getState("invalid", 0); w.Code != 400 {
		t.Fatalf("invalid state id: %d", w.Code)
	}
	active := getState(id, 0)
	var state struct {
		Kind string `json:"kind"`
		Note struct {
			ID       string `json:"id"`
			Revision int64  `json:"revision"`
		} `json:"note"`
	}
	if active.Code != 200 || json.Unmarshal(active.Body.Bytes(), &state) != nil || state.Kind != "upsert" || state.Note.ID != id || state.Note.Revision != 1 {
		t.Fatalf("active state: %d %s", active.Code, active.Body.String())
	}
	if _, err = pool.Exec(ctx, `UPDATE public.mindmax_notes SET deleted_at=clock_timestamp(),revision=2 WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	trashed := getState(id, 0)
	var tombstone map[string]any
	if trashed.Code != 200 || json.Unmarshal(trashed.Body.Bytes(), &tombstone) != nil || tombstone["kind"] != "trash" || tombstone["noteId"] != id || tombstone["revision"] != float64(2) || len(tombstone) != 3 {
		t.Fatalf("trash state: %d %s", trashed.Code, trashed.Body.String())
	}
	if _, err = pool.Exec(ctx, `UPDATE public.mindmax_notes SET deleted_at=NULL,revision=3 WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	restored := getState(id, 0)
	if restored.Code != 200 || json.Unmarshal(restored.Body.Bytes(), &state) != nil || state.Kind != "upsert" || state.Note.Revision != 3 {
		t.Fatalf("restored state: %d %s", restored.Code, restored.Body.String())
	}
}
