package importer

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/grejojoby/mindmax/internal/attachments"
	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/portability/archive"
	"github.com/jackc/pgx/v5/pgxpool"
)

func zipOf(t *testing.T, files map[string]string) *archive.Archive {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, body := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte(body))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	a, err := archive.Open(bytes.NewReader(buf.Bytes()), int64(buf.Len()), archive.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// disposableDB migrates an empty database and returns a pool with two accounts (user0/workspace0,
// user1/workspace1). The schema was empty when the test began, so dropping it restores that.
func disposableDB(t *testing.T) (context.Context, *pgxpool.Pool) {
	t.Helper()
	databaseURL := os.Getenv("MINDMAX_IMPORT_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set MINDMAX_IMPORT_TEST_DATABASE_URL to a disposable empty database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	store, err := database.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	pool := store.IdentityPool()
	var count int
	if err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public')`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("refusing a nonempty public schema (%d, %v)", count, err)
	}
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if _, err := pool.Exec(cleanup, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
			t.Error(err)
		}
	})
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"user0", "user1"} {
		ws := strings.Replace(u, "user", "workspace", 1)
		for _, q := range []string{
			`INSERT INTO public.mindmax_users(id,name,email,password_salt,password_hash) VALUES('` + u + `','` + u + `','` + u + `@example.invalid','x','x')`,
			`INSERT INTO public.mindmax_workspaces(id,name) VALUES('` + ws + `','` + ws + `')`,
			`INSERT INTO public.mindmax_memberships VALUES('` + u + `','` + ws + `','owner')`,
		} {
			if _, err = pool.Exec(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
	}
	return ctx, pool
}

func TestImportIntegration(t *testing.T) {
	ctx, pool := disposableDB(t)
	var err error
	owner := identity.Principal{UserID: "user0", WorkspaceID: "workspace0"}
	other := identity.Principal{UserID: "user1", WorkspaceID: "workspace1"}
	files, err := attachments.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	im := &Importer{Pool: pool, Attachments: attachments.New(pool, files)}

	const id = "11111111-1111-4111-8111-111111111111"
	arc := zipOf(t, map[string]string{
		"vault/Home.md":           "# Home\n\nSee [Alpha](Projects/Alpha.md) and [[Beta]] and ![logo](img/logo.png).\n",
		"vault/Projects/index.md": "# Projects\n\nAll projects.\n",
		"vault/Projects/Alpha.md": "---\ntitle: Alpha plan\n---\n\nBack to [[Home]]. A | table\n\n| a | b |\n|---|---|\n| 1 | 2 |\n",
		"vault/Projects/Beta.md":  "No heading here.\n",
		"vault/img/logo.png":      "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89\x00\x00\x00\rIDATx\x9cc\xf8\xff\xff?\x00\x05\xfe\x02\xfe\xa7\x9a\xa0\xa0\x00\x00\x00\x00IEND\xaeB`\x82",
		"vault/.obsidian/x.json":  "{}",
	})
	rep, err := im.Run(ctx, owner, id, "vault.zip", arc)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Notes != 4 || rep.Folders != 1 || rep.State != "done" {
		t.Fatalf("report %+v", rep)
	}
	if len(rep.Skipped) != 1 || rep.Skipped[0].Reason != "tool-folder" {
		t.Fatalf("skipped %+v", rep.Skipped)
	}

	if rep.ReportNoteID == "" {
		t.Fatal("a finished import must name its report note")
	}
	var firstTitle string
	if err = pool.QueryRow(ctx, `SELECT title FROM public.mindmax_notes WHERE id=$1`, rep.FirstNoteID).Scan(&firstTitle); err != nil || firstTitle != "Home" {
		t.Fatalf("first top-level note %q: %v", firstTitle, err)
	}
	var reportTitle string
	var reportVersion int
	var reportDoc string
	if err = pool.QueryRow(ctx, `SELECT title,schema_version,content::text FROM public.mindmax_notes WHERE id=$1 AND parent_id IS NULL`, rep.ReportNoteID).Scan(&reportTitle, &reportVersion, &reportDoc); err != nil {
		t.Fatalf("report note: %v", err)
	}
	if reportTitle != "Import report — vault.zip" || reportVersion != 2 || !strings.Contains(reportDoc, "Images are attached to the note instead") || !strings.Contains(reportDoc, "Tool folders") {
		t.Fatalf("report note %q v%d: %s", reportTitle, reportVersion, reportDoc)
	}

	var home, alpha, projects string
	for name, dst := range map[string]*string{"Home": &home, "Alpha plan": &alpha, "Projects": &projects} {
		if err = pool.QueryRow(ctx, `SELECT id::text FROM public.mindmax_notes WHERE owner_id='user0' AND title=$1`, name).Scan(dst); err != nil {
			t.Fatalf("note %q: %v", name, err)
		}
	}
	var content string
	if err = pool.QueryRow(ctx, `SELECT content::text FROM public.mindmax_notes WHERE id=$1`, home).Scan(&content); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(content, "#note="+alpha) || !strings.Contains(content, "[Image: logo]") {
		t.Fatalf("Home must link to Alpha by note id and mention its image: %s", content)
	}
	var parent *string
	if err = pool.QueryRow(ctx, `SELECT parent_id::text FROM public.mindmax_notes WHERE id=$1`, alpha).Scan(&parent); err != nil || parent == nil || *parent != projects {
		t.Fatalf("Alpha must sit under the Projects folder note: %v %v", parent, err)
	}
	var version int
	if err = pool.QueryRow(ctx, `SELECT schema_version FROM public.mindmax_notes WHERE id=$1`, alpha).Scan(&version); err != nil || version != 2 {
		t.Fatalf("a note with a table needs schema 2: %d %v", version, err)
	}
	var attached int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_attachments WHERE note_id=$1 AND name='logo.png'`, home).Scan(&attached); err != nil || attached != 1 || rep.Attached != 1 {
		t.Fatalf("logo must be attached to Home once: %d %v %+v", attached, err, rep)
	}

	// A finished import cannot run again, another account cannot see it, and a different
	// archive cannot resume it.
	if _, err = im.Run(ctx, owner, id, "vault.zip", arc); !errors.Is(err, ErrFinished) {
		t.Fatalf("rerun of a finished import: %v", err)
	}
	if _, err = im.Run(ctx, other, id, "vault.zip", arc); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another account must not reach the import: %v", err)
	}
	if _, err = im.Rollback(ctx, other, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another account must not roll it back: %v", err)
	}

	// Resume: pretend the process died after creating notes but before filling any in.
	var before, attBefore int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_notes`).Scan(&before)
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_attachments`).Scan(&attBefore)
	if _, err = pool.Exec(ctx, `UPDATE public.mindmax_imports SET state='running'; UPDATE public.mindmax_import_items SET converted=false`); err != nil {
		t.Fatal(err)
	}
	if _, err = im.Run(ctx, owner, id, "vault.zip", zipOf(t, map[string]string{"vault/Other.md": "x"})); !errors.Is(err, ErrMismatch) {
		t.Fatalf("a different archive must not resume: %v", err)
	}
	if _, err = pool.Exec(ctx, `UPDATE public.mindmax_imports SET state='running'`); err != nil {
		t.Fatal(err)
	}
	if rep, err = im.Run(ctx, owner, id, "vault.zip", arc); err != nil {
		t.Fatal(err)
	}
	var after, attAfter int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_notes`).Scan(&after)
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_attachments`).Scan(&attAfter)
	if after != before || attAfter != attBefore {
		t.Fatalf("resume duplicated work: notes %d→%d attachments %d→%d", before, after, attBefore, attAfter)
	}
	// The flags were reset by hand, so every fill is refused (the notes are past revision 1)
	// instead of overwriting; nothing is lost and the report says so.
	if rep.Counts["edited-during-import"] != 4 {
		t.Fatalf("a refused refill must be reported: %v", rep.Counts)
	}

	// Rollback trashes exactly the import's notes, once.
	var stranger string
	if err = pool.QueryRow(ctx, `INSERT INTO public.mindmax_notes(id,owner_id,workspace_id,title,schema_version,content,revision,latest_mutation_id,latest_payload_hash) VALUES(gen_random_uuid(),'user0','workspace0','Mine',1,'{"type":"doc","content":[{"type":"paragraph","attrs":{"id":"22222222-2222-4222-8222-222222222222"}}]}',1,gen_random_uuid(),decode(repeat('00',32),'hex')) RETURNING id::text`).Scan(&stranger); err != nil {
		t.Fatal(err)
	}
	n, err := im.Rollback(ctx, owner, id)
	if err != nil || n != 5 {
		t.Fatalf("rollback trashed %d: %v", n, err)
	}
	var live int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_notes WHERE deleted_at IS NULL`).Scan(&live)
	if live != 1 {
		t.Fatalf("only the person's own note may stay live, got %d", live)
	}
	if n, err = im.Rollback(ctx, owner, id); err != nil || n != 0 {
		t.Fatalf("rollback must be idempotent: %d %v", n, err)
	}
	if _, err = im.Run(ctx, owner, id, "vault.zip", arc); !errors.Is(err, ErrFinished) {
		t.Fatalf("a rolled-back import cannot be resumed: %v", err)
	}
	_ = stranger
}
