package database

import (
	"context"
	"path/filepath"
	"testing"
)

// OpenTest opens a fresh migrated database in a temporary directory and closes it when the test ends.
func OpenTest(t testing.TB) *DB {
	t.Helper()
	ctx := context.Background()
	d, err := Open(ctx, filepath.Join(t.TempDir(), "mindmax.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	if err := d.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	return d
}
