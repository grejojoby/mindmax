package database

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func openRaw(t *testing.T) (*DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sub", "mindmax.db")
	d, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d, path
}

func TestOpenPathRules(t *testing.T) {
	ctx := context.Background()
	if d, err := Open(ctx, ""); err == nil {
		d.Close()
		t.Fatal("accepted empty path")
	}
	d, path := openRaw(t)
	_ = d
	if st, err := os.Stat(filepath.Dir(path)); err != nil || st.Mode().Perm() != 0o700 {
		t.Fatalf("parent dir: %v %v", st, err)
	}
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("file mode: %v %v", st, err)
	}
	m, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if _, err := m.Exec(ctx, `CREATE TABLE t(x INTEGER)`); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Exec(ctx, `INSERT INTO t VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := m.QueryRow(ctx, `SELECT count(*) FROM t`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("reader does not see writer's memory database: %d %v", n, err)
	}
}

func TestStatusAndLedger(t *testing.T) {
	ctx := context.Background()
	d, _ := openRaw(t)
	all, err := migrations()
	if err != nil {
		t.Fatal(err)
	}
	if applied, latest, err := d.Status(ctx); err != nil || applied != 0 || latest != len(all) {
		t.Fatalf("empty: %d/%d %v", applied, latest, err)
	}
	if err := d.Ready(ctx); err == nil {
		t.Fatal("empty database is ready")
	}
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := d.Migrate(ctx); err != nil {
		t.Fatalf("migrate is not idempotent: %v", err)
	}
	if applied, latest, err := d.Status(ctx); err != nil || applied != latest {
		t.Fatalf("migrated: %d/%d %v", applied, latest, err)
	}
	if err := d.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	// drift
	if _, err := d.Exec(ctx, `UPDATE mindmax_schema_migrations SET checksum='drift' WHERE version=1`); err != nil {
		t.Fatal(err)
	}
	if err := d.Ready(ctx); err == nil {
		t.Fatal("drift accepted by Ready")
	}
	if err := d.Migrate(ctx); err == nil {
		t.Fatal("drift accepted by Migrate")
	}
	if _, _, err := d.Status(ctx); err == nil {
		t.Fatal("drift accepted by Status")
	}
	if _, err := d.Exec(ctx, `UPDATE mindmax_schema_migrations SET checksum=$1 WHERE version=1`, all[0].checksum); err != nil {
		t.Fatal(err)
	}
	// newer unknown version
	if _, err := d.Exec(ctx, `INSERT INTO mindmax_schema_migrations VALUES ($1,'newer')`, len(all)+1); err != nil {
		t.Fatal(err)
	}
	if err := d.Ready(ctx); err == nil {
		t.Fatal("newer version accepted by Ready")
	}
	if err := d.Migrate(ctx); err == nil || !strings.Contains(err.Error(), "ledger") {
		t.Fatalf("newer version accepted: %v", err)
	}
	if _, err := d.Exec(ctx, `DELETE FROM mindmax_schema_migrations WHERE version>1`); err != nil {
		t.Fatal(err)
	}
	// pending migration: remove the only one
	if _, err := d.Exec(ctx, `DELETE FROM mindmax_schema_migrations WHERE version=1`); err != nil {
		t.Fatal(err)
	}
	if applied, _, err := d.Status(ctx); err != nil || applied != 0 {
		t.Fatalf("one pending: %d %v", applied, err)
	}
	if err := d.Ready(ctx); err == nil {
		t.Fatal("pending migration reported ready")
	}
}

func TestMigrateFailureRollsBack(t *testing.T) {
	ctx := context.Background()
	d, _ := openRaw(t)
	// A pre-existing table of the same name makes migration 1 fail; the ledger must roll back with it.
	if _, err := d.Exec(ctx, `CREATE TABLE mindmax_metadata (sentinel INTEGER)`); err != nil {
		t.Fatal(err)
	}
	if err := d.Migrate(ctx); err == nil {
		t.Fatal("expected migration failure")
	}
	var n int
	if err := d.QueryRow(ctx, `SELECT count(*) FROM sqlite_master WHERE name IN ('mindmax_schema_migrations','mindmax_users')`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("partial migration survived: %d %v", n, err)
	}
}

func TestLockBusy(t *testing.T) {
	ctx := context.Background()
	d, path := openRaw(t)
	other, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	tx, err := other.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d.lockWait = 200 * time.Millisecond
	started := time.Now()
	err = d.Migrate(ctx)
	if !LockBusy(err) || time.Since(started) > 5*time.Second {
		t.Fatalf("a held write lock must stop the migration quickly: %v after %v", err, time.Since(started))
	}
	tx.Rollback()
	if LockBusy(errors.New("other")) {
		t.Fatal("LockBusy must recognise only SQLITE_BUSY")
	}
	if err := d.Migrate(ctx); err != nil {
		t.Fatalf("migrate after lock released: %v", err)
	}
}
