package database

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestOpenValidation(t *testing.T) {
	for _, value := range []string{"", "postgres:///db", "postgres://user:secret@localhost/", "postgres://user@localhost/db", "postgres://user:secret@localhost/db?service=other", "postgres://user:secret@localhost/db?sslmode=disable&sslmode=require"} {
		if s, err := Open(context.Background(), value); err == nil {
			s.Close()
			t.Errorf("accepted invalid URL %q", value)
		}
	}
	t.Setenv("PGHOST", "unintended")
	if s, err := Open(context.Background(), "postgres://user:secret@localhost/db"); err == nil {
		s.Close()
		t.Fatal("accepted ambient setting")
	}
}

func TestOpenDoesNotRequireConnectivity(t *testing.T) {
	s, err := Open(context.Background(), "postgres://user:secret@127.0.0.1:1/db?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := s.Ready(ctx); err == nil {
		t.Fatal("unreachable database is ready")
	}
}

func TestOpenPoolAndTLSDefaults(t *testing.T) {
	s, err := Open(context.Background(), "postgres://user:synthetic@127.0.0.1:1/db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	config := s.pool.Config()
	if config.MaxConns != 4 || config.MinConns != 0 {
		t.Fatalf("unexpected pool bounds: max=%d min=%d", config.MaxConns, config.MinConns)
	}
	if config.ConnConfig.ConnectTimeout != 5*time.Second {
		t.Fatalf("unexpected connection timeout: %v", config.ConnConfig.ConnectTimeout)
	}
	if config.ConnConfig.TLSConfig == nil || config.ConnConfig.TLSConfig.InsecureSkipVerify {
		t.Fatal("default TLS must verify the server")
	}
	if len(config.ConnConfig.Fallbacks) != 0 {
		t.Fatal("default TLS must not fall back to plaintext")
	}
	if config.ConnConfig.RuntimeParams["search_path"] != "pg_catalog" {
		t.Fatal("search_path is not restricted")
	}
}

// This test is opt-in and only operates on a disposable, empty public schema.
// It refuses any existing user relation, creates only explicitly named tables,
// and removes only those tables. It never creates or drops a database or schema.
func TestMigrationsIntegration(t *testing.T) {
	databaseURL := os.Getenv("MINDMAX_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set MINDMAX_TEST_DATABASE_URL to a disposable empty database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, err := Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	var count int
	err = s.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public') + (SELECT count(*) FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public') + (SELECT count(*) FROM pg_catalog.pg_type t JOIN pg_catalog.pg_namespace n ON n.oid=t.typnamespace WHERE n.nspname='public')`).Scan(&count)
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("refusing to test against a nonempty public schema")
	}
	// The caller must provide an isolated database with no concurrent users.
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err := s.pool.Exec(cleanup, `DROP FUNCTION IF EXISTS public.mindmax_record_note_change() CASCADE; DROP TABLE IF EXISTS public.mindmax_meeting_jobs,public.mindmax_meeting_chunks,public.mindmax_meetings,public.mindmax_meeting_settings,public.mindmax_sync_changes,public.mindmax_sync_counters,public.mindmax_note_versions,public.mindmax_attachments,public.mindmax_notes, public.mindmax_sessions, public.mindmax_auth_limits, public.mindmax_memberships, public.mindmax_workspaces, public.mindmax_users, public.mindmax_installation, public.mindmax_metadata, public.mindmax_schema_migrations`); err != nil {
			t.Errorf("clean up test tables: %v", err)
		}
	})
	if err := s.Ready(ctx); err == nil {
		t.Fatal("empty database is ready")
	}
	// Force migration SQL to fail, then verify ledger creation was rolled back.
	if _, err := s.pool.Exec(ctx, `CREATE TABLE public.mindmax_metadata (sentinel integer)`); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err == nil {
		t.Fatal("expected migration failure")
	}
	var ledger *string
	if err := s.pool.QueryRow(ctx, `SELECT pg_catalog.to_regclass('public.mindmax_schema_migrations')::text`).Scan(&ledger); err != nil || ledger != nil {
		t.Fatalf("ledger survived rollback: %v %v", ledger, err)
	}
	if _, err := s.pool.Exec(ctx, `DROP TABLE public.mindmax_metadata`); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- s.Migrate(ctx) }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent migration: %v", err)
		}
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE public.mindmax_schema_migrations SET checksum='drift' WHERE version=1`); err != nil {
		t.Fatal(err)
	}
	if err := s.Ready(ctx); err == nil {
		t.Fatal("checksum drift accepted by readiness")
	}
	if err := s.Migrate(ctx); err == nil {
		t.Fatal("checksum drift accepted by migration")
	}
	expected, err := migrations()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE public.mindmax_schema_migrations SET checksum=$1 WHERE version=1`, expected[0].checksum); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO public.mindmax_schema_migrations VALUES ($1, 'newer')`, len(expected)+1); err != nil {
		t.Fatal(err)
	}
	if err := s.Ready(ctx); err == nil {
		t.Fatal("newer version accepted by readiness")
	}
	if err := s.Migrate(ctx); err == nil || !strings.Contains(err.Error(), "ledger") {
		t.Fatalf("newer version accepted: %v", err)
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM public.mindmax_schema_migrations WHERE version=1`); err != nil {
		t.Fatal(err)
	}
	if err := s.Ready(ctx); err == nil {
		t.Fatal("ledger gap accepted by readiness")
	}
	if err := s.Migrate(ctx); err == nil || !strings.Contains(err.Error(), "ledger") {
		t.Fatalf("ledger gap accepted by migration: %v", err)
	}
}
