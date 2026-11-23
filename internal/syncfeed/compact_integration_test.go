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
	"sync"
	"testing"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
)

func TestCompactionIsLosslessAndSafe(t *testing.T) {
	u := os.Getenv("MINDMAX_SYNC_TEST_DATABASE_URL")
	if u == "" {
		t.Skip("set MINDMAX_SYNC_TEST_DATABASE_URL to a disposable empty database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	store, err := database.Open(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	pool := store.IdentityPool()
	var count int
	if err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public')+(SELECT count(*) FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public')+(SELECT count(*) FROM pg_catalog.pg_type t JOIN pg_catalog.pg_namespace n ON n.oid=t.typnamespace WHERE n.nspname='public')`).Scan(&count); err != nil || count != 0 {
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
	token := strings.Repeat("c", 43)
	sum := sha256.Sum256([]byte(token))
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO public.mindmax_users(id,name,email,password_salt,password_hash) VALUES('user0','user0','u0@example.invalid','x','x')`, nil},
		{`INSERT INTO public.mindmax_workspaces(id,name) VALUES('space0','space0')`, nil},
		{`INSERT INTO public.mindmax_memberships VALUES('user0','space0','owner')`, nil},
		{`INSERT INTO public.mindmax_sessions VALUES($1,'user0','space0',CURRENT_TIMESTAMP+INTERVAL '1 day')`, []any{sum[:]}},
	} {
		if _, err = pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	auth, err := identity.New(pool, "")
	if err != nil {
		t.Fatal(err)
	}
	handler := auth.RequireSession(New(pool))
	type page struct {
		Changes []change `json:"changes"`
		Next    string   `json:"nextCursor"`
	}
	get := func(after string) (int, page) {
		q := ""
		if after != "" {
			q = "?after=" + after
		}
		r := httptest.NewRequest("GET", "http://127.0.0.1:9766/api/v1/sync/changes"+q, nil)
		r.AddCookie(&http.Cookie{Name: "mindmax_session", Value: token})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		var p page
		_ = json.Unmarshal(w.Body.Bytes(), &p)
		return w.Code, p
	}
	scope := tag("user0", "space0")
	id := func(i int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", i) }
	for i := 1; i <= 3; i++ {
		if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_notes(id,owner_id,workspace_id,title,schema_version,content,revision,latest_mutation_id,latest_payload_hash) VALUES($1,'user0','space0','Note',1,'{"type":"doc","content":[]}',1,$1,decode(repeat('aa',32),'hex'))`, id(i)); err != nil {
			t.Fatal(err)
		}
	}
	for rev := 2; rev <= 4; rev++ { // events 4, 5, 6 supersede event 1 for note 1
		if _, err = pool.Exec(ctx, `UPDATE public.mindmax_notes SET revision=$1,title='T'||$3::text WHERE id=$2`, rev, id(1), fmt.Sprint(rev)); err != nil {
			t.Fatal(err)
		}
	}
	if _, c := get(""); len(c.Changes) != 6 {
		t.Fatalf("before compaction: %d events", len(c.Changes))
	}
	removed, err := Compact(ctx, pool)
	if err != nil || removed != 3 {
		t.Fatalf("compact removed %d: %v", removed, err)
	}
	if again, err := Compact(ctx, pool); err != nil || again != 0 {
		t.Fatalf("second compaction removed %d: %v", again, err)
	}
	_, all := get("")
	if len(all.Changes) != 3 || all.Changes[2].NoteID != id(1) || all.Changes[2].Revision != 4 {
		t.Fatalf("latest event per note must remain: %+v", all.Changes)
	}
	// A device that had applied events 1-2 still learns about notes 3 and 1.
	_, mid := get(cursor(scope, 2))
	seen := map[string]int64{}
	for _, c := range mid.Changes {
		seen[c.NoteID] = c.Revision
	}
	if len(seen) != 2 || seen[id(3)] != 1 || seen[id(1)] != 4 {
		t.Fatalf("mid-cursor device lost a change: %+v", mid.Changes)
	}
	// Compaction never moves the head: the head cursor is still valid, one past it is not.
	if code, p := get(cursor(scope, 6)); code != 200 || len(p.Changes) != 0 {
		t.Fatalf("head cursor: %d", code)
	}
	if code, _ := get(cursor(scope, 7)); code != 410 {
		t.Fatalf("ahead cursor: %d", code)
	}
	// A trash event is the latest event and must survive.
	if _, err = pool.Exec(ctx, `UPDATE public.mindmax_notes SET deleted_at=clock_timestamp(),revision=2 WHERE id=$1`, id(2)); err != nil {
		t.Fatal(err)
	}
	if _, err = Compact(ctx, pool); err != nil {
		t.Fatal(err)
	}
	_, after := get("")
	var trash bool
	for _, c := range after.Changes {
		if c.NoteID == id(2) && c.Kind == "trash" && c.Revision == 2 {
			trash = true
		}
	}
	if !trash || len(after.Changes) != 3 {
		t.Fatalf("trash event lost: %+v", after.Changes)
	}
	// Writers and compaction at the same time: every note keeps exactly its final state.
	var wg sync.WaitGroup
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
				_, _ = Compact(ctx, pool)
			}
		}
	}()
	for n := 1; n <= 3; n++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for rev := 10; rev < 40; rev++ {
				if _, e := pool.Exec(ctx, `UPDATE public.mindmax_notes SET revision=$1 WHERE id=$2`, rev, id(n)); e != nil {
					t.Error(e)
					return
				}
			}
		}(n)
	}
	wg.Wait()
	close(stop)
	if _, err = Compact(ctx, pool); err != nil {
		t.Fatal(err)
	}
	_, final := get("")
	if len(final.Changes) != 3 {
		t.Fatalf("after concurrent writers: %+v", final.Changes)
	}
	for _, c := range final.Changes {
		if c.Revision != 39 {
			t.Fatalf("stale latest event for %s: %d", c.NoteID, c.Revision)
		}
	}
}
