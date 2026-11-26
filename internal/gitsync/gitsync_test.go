package gitsync

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/grejojoby/mindmax/internal/attachments"
	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/meetings"
	"github.com/grejojoby/mindmax/internal/notes"
	"github.com/grejojoby/mindmax/internal/portability/export"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRedact(t *testing.T) {
	got := Redact("fatal: https://bob:tok123@x.test/r.git\nAuthorization: Basic Ym9iOnRvazEyMw==\nuses tok123", "tok123", "Ym9iOnRvazEyMw==")
	if strings.Contains(got, "tok123") || strings.Contains(got, "Ym9i") || strings.Contains(got, "bob:") {
		t.Fatalf("secret left in %q", got)
	}
}

func TestValidation(t *testing.T) {
	s := &Service{}
	for _, u := range []string{"https://github.com/a/b.git", "https://git.example/x"} {
		if !s.validURL(u) {
			t.Fatalf("%s should be accepted", u)
		}
	}
	for _, u := range []string{"http://github.com/a/b", "https://u:p@github.com/a/b", "https://github.com/", "file:///tmp/x", "git@github.com:a/b.git", "https://x/a?b=1"} {
		if s.validURL(u) {
			t.Fatalf("%s should be refused", u)
		}
	}
	for _, b := range []string{"mindmax", "notes/export", "v1.2"} {
		if !validBranch(b) {
			t.Fatalf("branch %q", b)
		}
	}
	for _, b := range []string{"-x", "a..b", "a.lock", "/a", "a b", "a@{1}"} {
		if validBranch(b) {
			t.Fatalf("branch %q should be refused", b)
		}
	}
	for _, d := range []string{"mindmax", "notes/My notes"} {
		if !validDirectory(d) {
			t.Fatalf("dir %q", d)
		}
	}
	for _, d := range []string{"", "../x", "a/../b", ".git", "/abs", "a/.git/b"} {
		if validDirectory(d) {
			t.Fatalf("dir %q should be refused", d)
		}
	}
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func disposableDB(t *testing.T) (context.Context, *pgxpool.Pool) {
	t.Helper()
	databaseURL := os.Getenv("MINDMAX_GITSYNC_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set MINDMAX_GITSYNC_TEST_DATABASE_URL to a disposable empty database")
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
	for _, q := range []string{
		`INSERT INTO public.mindmax_users(id,name,email,password_salt,password_hash) VALUES('user0','user0','user0@example.invalid','x','x')`,
		`INSERT INTO public.mindmax_workspaces(id,name) VALUES('workspace0','workspace0')`,
		`INSERT INTO public.mindmax_memberships VALUES('user0','workspace0','owner')`,
	} {
		if _, err = pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	return ctx, pool
}

func TestGitSyncIntegration(t *testing.T) {
	ctx, pool := disposableDB(t)
	p := identity.Principal{UserID: "user0", WorkspaceID: "workspace0"}
	files, err := attachments.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	att := attachments.New(pool, files)
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	sealer, err := meetings.NewSealer(base64.StdEncoding.EncodeToString(key))
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{Pool: pool, Sealer: sealer, Dir: t.TempDir(), AllowFileURLs: true,
		Exporter: &export.Exporter{Pool: pool, Blob: func(k string) (io.ReadCloser, error) { return att.OpenBlob(k) }}}

	doc := func(text string) json.RawMessage {
		b, _ := json.Marshal(map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "attrs": map[string]any{"id": notes.NewID()}, "content": []any{map[string]any{"type": "text", "text": text}}}}})
		return b
	}
	create := func(parent, title, text string) string {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		id, _, err := notes.CreateChild(ctx, tx, p.UserID, p.WorkspaceID, parent, title, doc(text))
		if err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		return id
	}
	home := create("", "Home", "hello")
	child := create(home, "Child", "nested")

	bare := filepath.Join(t.TempDir(), "notes.git")
	git(t, filepath.Dir(bare), "init", "--quiet", "--bare", bare)
	repoURL := "file://" + bare
	show := func(path string) (string, bool) {
		cmd := exec.Command("git", "--git-dir", bare, "show", "mindmax:"+path)
		out, err := cmd.Output()
		return string(out), err == nil
	}

	if _, err := s.Save(ctx, p, Settings{RepoURL: repoURL}); err == nil {
		t.Fatal("connecting must require the disclosure to be acknowledged")
	}
	if _, err := s.Save(ctx, p, Settings{RepoURL: "https://u:p@example.test/r.git", Acknowledged: true}); err == nil {
		t.Fatal("credentials in the URL must be refused")
	}
	c, err := s.Save(ctx, p, Settings{RepoURL: repoURL, Token: "secret-token-123", IntervalMinutes: 60, Acknowledged: true})
	if err != nil || !c.HasToken || c.Branch != "mindmax" || c.Directory != "mindmax" {
		t.Fatalf("save %+v %v", c, err)
	}
	var stored []byte
	_ = pool.QueryRow(ctx, `SELECT token_sealed FROM public.mindmax_git_sync`).Scan(&stored)
	if strings.Contains(string(stored), "secret-token-123") {
		t.Fatal("the token must be stored sealed")
	}

	// First push.
	rep, err := s.Sync(ctx, p)
	if err != nil || !rep.Committed || rep.Notes != 2 || rep.Added < 3 {
		t.Fatalf("first sync %+v %v", rep, err)
	}
	if body, ok := show("mindmax/Home/Child.md"); !ok || !strings.Contains(body, "nested") {
		t.Fatalf("Child.md not pushed: %q", body)
	}
	if _, ok := show("mindmax/mindmax-export.json"); !ok {
		t.Fatal("the manifest must be pushed")
	}
	first := git(t, ".", "--git-dir", bare, "rev-parse", "mindmax")
	// The repository and its working clone never hold the token.
	if out := git(t, ".", "--git-dir", bare, "log", "-p", "--all"); strings.Contains(out, "secret-token-123") {
		t.Fatal("the token leaked into the repository")
	}
	cfg, _ := os.ReadFile(filepath.Join(s.workdir(p), ".git", "config"))
	if strings.Contains(string(cfg), "secret-token-123") || strings.Contains(string(cfg), "extraHeader") {
		t.Fatal("the token leaked into the working clone's config")
	}

	// Nothing changed (only the manifest's export time, a second later): no commit.
	time.Sleep(1100 * time.Millisecond)
	rep, err = s.Sync(ctx, p)
	if err != nil || rep.Committed || git(t, ".", "--git-dir", bare, "rev-parse", "mindmax") != first {
		t.Fatalf("unchanged sync must not commit: %+v %v", rep, err)
	}
	cur, _ := s.Get(ctx, p)
	if cur.LastCommit != first || cur.LastSuccessAt == nil || cur.LastError != "" {
		t.Fatalf("status %+v", cur)
	}

	// Someone adds a README beside Mindmax's folder; it is kept.
	other := filepath.Join(t.TempDir(), "clone")
	git(t, ".", "clone", "--quiet", "--branch", "mindmax", bare, other)
	_ = os.WriteFile(filepath.Join(other, "README.md"), []byte("mine\n"), 0o600)
	git(t, other, "add", "README.md")
	git(t, other, "commit", "--quiet", "-m", "readme")
	git(t, other, "push", "--quiet", "origin", "mindmax")

	// Rename a note and trash another: the files move and disappear.
	tx, _ := pool.Begin(ctx)
	var rev int64
	_ = tx.QueryRow(ctx, `SELECT revision FROM public.mindmax_notes WHERE id=$1`, home).Scan(&rev)
	if _, ok, err := notes.ReplaceIfRevision(ctx, tx, p.UserID, p.WorkspaceID, home, rev, "Start", doc("hello")); err != nil || !ok {
		t.Fatalf("rename %v %v", ok, err)
	}
	_ = tx.Commit(ctx)
	if _, err := pool.Exec(ctx, `UPDATE public.mindmax_notes SET deleted_at=now() WHERE id=$1`, child); err != nil {
		t.Fatal(err)
	}
	rep, err = s.Sync(ctx, p)
	if err != nil || !rep.Committed || rep.Deleted+rep.Renamed == 0 {
		t.Fatalf("rename/trash sync %+v %v", rep, err)
	}
	if _, ok := show("mindmax/Start.md"); !ok {
		t.Fatal("the renamed note must be at its new path")
	}
	if _, ok := show("mindmax/Home.md"); ok {
		t.Fatal("the old path must be gone")
	}
	if _, ok := show("mindmax/Home/Child.md"); ok {
		t.Fatal("a trashed note's file must be removed")
	}
	if body, ok := show("README.md"); !ok || body != "mine\n" {
		t.Fatal("files outside Mindmax's folder must be kept")
	}

	// A rewritten branch is reported, not overwritten.
	rewritten := filepath.Join(t.TempDir(), "rewrite")
	git(t, ".", "init", "--quiet", rewritten)
	_ = os.WriteFile(filepath.Join(rewritten, "x.md"), []byte("other history\n"), 0o600)
	git(t, rewritten, "add", "x.md")
	git(t, rewritten, "commit", "--quiet", "-m", "other")
	git(t, rewritten, "push", "--quiet", "--force", bare, "HEAD:refs/heads/mindmax")
	forced := git(t, ".", "--git-dir", bare, "rev-parse", "mindmax")
	create("", "New", "after the rewrite")
	if _, err := s.Sync(ctx, p); !errors.Is(err, ErrDiverged) {
		t.Fatalf("a rewritten branch must stop the sync: %v", err)
	}
	if git(t, ".", "--git-dir", bare, "rev-parse", "mindmax") != forced {
		t.Fatal("a diverged branch must never be overwritten")
	}
	cur, _ = s.Get(ctx, p)
	if cur.LastError == "" {
		t.Fatal("the divergence must be recorded")
	}

	// Pointing at a new branch starts a fresh history there.
	if _, err := s.Save(ctx, p, Settings{RepoURL: repoURL, Branch: "mindmax-2", IntervalMinutes: 0, Acknowledged: true}); err != nil {
		t.Fatal(err)
	}
	if rep, err = s.Sync(ctx, p); err != nil || !rep.Committed {
		t.Fatalf("new branch sync %+v %v", rep, err)
	}

	// Disconnect forgets everything locally and leaves the repository alone.
	if err := s.Disconnect(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, p); !errors.Is(err, ErrNotConnected) {
		t.Fatal("disconnect must remove the connection")
	}
	if _, err := os.Stat(s.workdir(p)); !os.IsNotExist(err) {
		t.Fatal("disconnect must remove the working clone")
	}
	git(t, ".", "--git-dir", bare, "rev-parse", "mindmax-2")
}
