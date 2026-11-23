package syncfeed

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/grejojoby/mindmax/db"
	"github.com/grejojoby/mindmax/internal/database"
	"github.com/jackc/pgx/v5"
)

func TestBaselineUpgradeIntegration(t *testing.T) {
	url := os.Getenv("MINDMAX_SYNC_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set MINDMAX_SYNC_TEST_DATABASE_URL to a disposable empty database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	store, err := database.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	pool := store.IdentityPool()
	var objects int
	err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public')+(SELECT count(*) FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public')+(SELECT count(*) FROM pg_catalog.pg_type t JOIN pg_catalog.pg_namespace n ON n.oid=t.typnamespace WHERE n.nspname='public')`).Scan(&objects)
	if err != nil || objects != 0 {
		t.Fatal("refusing nonempty public schema", err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, e := pool.Exec(cleanup, `DROP FUNCTION IF EXISTS public.mindmax_record_note_change() CASCADE; DROP TABLE IF EXISTS public.mindmax_meeting_jobs,public.mindmax_meeting_chunks,public.mindmax_meetings,public.mindmax_meeting_settings,public.mindmax_sync_changes,public.mindmax_sync_counters,public.mindmax_note_versions,public.mindmax_attachments,public.mindmax_notes,public.mindmax_sessions,public.mindmax_auth_limits,public.mindmax_memberships,public.mindmax_workspaces,public.mindmax_users,public.mindmax_installation,public.mindmax_metadata,public.mindmax_schema_migrations`); e != nil {
			t.Error(e)
		}
	}()
	migrate := func(tx pgx.Tx, num int) error {
		matches, e := db.Migrations.ReadDir("migrations")
		if e != nil {
			return e
		}
		prefix := fmt.Sprintf("%04d_", num)
		for _, entry := range matches {
			name := entry.Name()
			if len(name) >= len(prefix) && name[:len(prefix)] == prefix {
				sql, e := db.Migrations.ReadFile("migrations/" + name)
				if e != nil {
					return e
				}
				_, e = tx.Exec(ctx, string(sql))
				return e
			}
		}
		return fmt.Errorf("missing migration %d", num)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 7; i++ {
		if err = migrate(tx, i); err != nil {
			t.Fatal(err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		user, space := fmt.Sprintf("user%d", i), fmt.Sprintf("space%d", i)
		if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_users(id,name,email,password_salt,password_hash) VALUES($1,$1,$2,'x','x')`, user, user+"@example.invalid"); err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_workspaces(id,name) VALUES($1,$1)`, space); err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_memberships VALUES($1,$2,'owner')`, user, space); err != nil {
			t.Fatal(err)
		}
	}
	insert := func(tx pgx.Tx, n int, user, space string, deleted bool) {
		t.Helper()
		id := fmt.Sprintf("00000000-0000-4000-8000-%012d", n)
		_, e := tx.Exec(ctx, `INSERT INTO public.mindmax_notes(id,owner_id,workspace_id,title,schema_version,content,revision,latest_mutation_id,latest_payload_hash,deleted_at) VALUES($1,$2,$3,'Note',1,'{"type":"doc","content":[]}',1,$1,decode(repeat('aa',32),'hex'),CASE WHEN $4 THEN clock_timestamp() ELSE NULL END)`, id, user, space, deleted)
		if e != nil {
			t.Fatal(e)
		}
	}
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	insert(tx, 1, "user0", "space0", false)
	insert(tx, 3, "user0", "space0", true)
	insert(tx, 5, "user1", "space1", false)
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = migrate(tx, 8); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	insert(tx, 2, "user0", "space0", false)
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	// A write in flight must commit before the baseline lock and cursor allocation.
	writer, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	insert(writer, 4, "user0", "space0", false)
	started := make(chan uint32, 1)
	done := make(chan error, 1)
	go func() {
		migration, e := pool.Begin(ctx)
		if e != nil {
			done <- e
			return
		}
		defer migration.Rollback(ctx)
		started <- migration.Conn().PgConn().PID()
		if e = migrate(migration, 9); e != nil {
			done <- e
			return
		}
		done <- migration.Commit(ctx)
	}()
	pid := <-started
	blocked := false
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if err = pool.QueryRow(ctx, `SELECT cardinality(pg_catalog.pg_blocking_pids($1)) > 0`, pid).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		select {
		case e := <-done:
			t.Fatalf("baseline failed to wait for writer: %v", e)
		default:
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !blocked {
		t.Fatal("baseline did not enter a blocked state")
	}
	if err = writer.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	var order string
	if err = pool.QueryRow(ctx, `SELECT string_agg(right(note_id::text,1)||':'||kind,',' ORDER BY cursor) FROM public.mindmax_sync_changes WHERE owner_id='user0' AND workspace_id='space0'`).Scan(&order); err != nil {
		t.Fatal(err)
	}
	if order != "2:upsert,4:upsert,1:upsert,3:trash" {
		t.Fatalf("unexpected baseline ordering: %s", order)
	}
	var other int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_sync_changes WHERE owner_id='user1' AND workspace_id='space1' AND cursor=1 AND kind='upsert'`).Scan(&other); err != nil || other != 1 {
		t.Fatalf("other scope baseline: %d %v", other, err)
	}
	// Reapplying the SQL is harmless: already represented notes get no new events.
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = migrate(tx, 9); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_sync_changes`).Scan(&count); err != nil || count != 5 {
		t.Fatalf("duplicate baseline events: %d %v", count, err)
	}
}
