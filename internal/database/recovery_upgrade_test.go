package database

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestRecoveryUpgradePreservesNotesAndFilesIntegration(t *testing.T) {
	url := os.Getenv("MINDMAX_RECOVERY_UPGRADE_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set MINDMAX_RECOVERY_UPGRADE_TEST_DATABASE_URL to a disposable empty database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var count int
	if err = s.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public')+(SELECT count(*) FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public')+(SELECT count(*) FROM pg_catalog.pg_type t JOIN pg_catalog.pg_namespace n ON n.oid=t.typnamespace WHERE n.nspname='public')`).Scan(&count); err != nil || count != 0 {
		t.Fatal("requires empty disposable public schema")
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err := s.pool.Exec(cleanup, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
			t.Error(err)
		}
	}()
	all, err := migrations()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.pool.Exec(ctx, `CREATE TABLE public.mindmax_schema_migrations(version integer PRIMARY KEY,checksum text NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, m := range all {
		if m.version > 6 {
			break
		}
		if _, err = s.pool.Exec(ctx, m.sql); err != nil {
			t.Fatal(err)
		}
		if _, err = s.pool.Exec(ctx, `INSERT INTO public.mindmax_schema_migrations VALUES($1,$2)`, m.version, m.checksum); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.pool.Exec(ctx, `INSERT INTO public.mindmax_users(id,name,email,password_salt,password_hash) VALUES('upgrade-user','Owner','upgrade@example.invalid','x','x');INSERT INTO public.mindmax_workspaces(id,name) VALUES('upgrade-workspace','Workspace');INSERT INTO public.mindmax_memberships VALUES('upgrade-user','upgrade-workspace','owner');
INSERT INTO public.mindmax_notes(id,owner_id,workspace_id,title,schema_version,content,revision,latest_mutation_id,latest_payload_hash,favorite,last_viewed_at) VALUES('11111111-1111-4111-8111-111111111111','upgrade-user','upgrade-workspace','पुराना note',1,'{"type":"doc","content":[]}',7,'22222222-2222-4222-8222-222222222222',decode(repeat('ab',32),'hex'),true,clock_timestamp());
INSERT INTO public.mindmax_notes(id,owner_id,workspace_id,title,schema_version,content,revision,latest_mutation_id,latest_payload_hash,parent_id) VALUES('33333333-3333-4333-8333-333333333333','upgrade-user','upgrade-workspace','Child',1,'{"type":"doc","content":[]}',2,'44444444-4444-4444-8444-444444444444',decode(repeat('cd',32),'hex'),'11111111-1111-4111-8111-111111111111');
INSERT INTO public.mindmax_attachments(id,owner_id,workspace_id,note_id,name,media_type,size,storage_key,content_hash) VALUES('55555555-5555-4555-8555-555555555555','upgrade-user','upgrade-workspace','11111111-1111-4111-8111-111111111111','हिन्दी.txt','text/plain; charset=utf-8',5,'blob-'||repeat('a',64),decode(repeat('ef',32),'hex'))`); err != nil {
		t.Fatal(err)
	}
	snapshot := func() string {
		t.Helper()
		var state string
		if err := s.pool.QueryRow(ctx, `SELECT jsonb_build_array((SELECT jsonb_agg(to_jsonb(n)-'deleted_at'-'search_vector'-'project_id'-'edited_by'-'icon'-'is_templates' ORDER BY n.id) FROM public.mindmax_notes n),(SELECT jsonb_agg(to_jsonb(a) ORDER BY a.id) FROM public.mindmax_attachments a))::text`).Scan(&state); err != nil {
			t.Fatal(err)
		}
		return state
	}
	before := snapshot()
	if err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err = s.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	if snapshot() != before {
		t.Fatal("recovery migration changed prior content, receipts, hierarchy or file metadata")
	}
	if err = s.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM public.mindmax_notes WHERE deleted_at IS NOT NULL)+(SELECT count(*) FROM public.mindmax_note_versions)`).Scan(&count); err != nil || count != 0 {
		t.Fatal("upgrade invented deleted state or historical snapshots")
	}
	// Edit shares (0031): no existing note names a shared editor.
	if err = s.pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_notes WHERE edited_by IS NOT NULL`).Scan(&count); err != nil || count != 0 {
		t.Fatal("upgrade must not invent a last editor")
	}
	// Projects (0027): existing notes land in No project.
	if err = s.pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_notes WHERE project_id IS NOT NULL`).Scan(&count); err != nil || count != 0 {
		t.Fatal("upgrade must leave existing notes in no project")
	}
	// Templates marker (0040): no existing note becomes the Templates note.
	if err = s.pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_notes WHERE is_templates`).Scan(&count); err != nil || count != 0 {
		t.Fatal("upgrade must not mark a Templates note")
	}
}
