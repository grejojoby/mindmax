package recovery

import (
	"context"
	"database/sql"
	"slices"
	"testing"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
)

func TestFolderHistoryRetention(t *testing.T) {
	ctx := context.Background()
	db := database.OpenTest(t)
	for _, query := range []string{
		`INSERT INTO mindmax_users(id,name,email,password_salt,password_hash) VALUES('owner','Owner','owner@example.invalid',x'01',x'01')`,
		`INSERT INTO mindmax_workspaces(id,name) VALUES('workspace','Workspace')`,
		`INSERT INTO mindmax_memberships VALUES('owner','workspace','owner')`,
		`INSERT INTO mindmax_notes(id,owner_id,workspace_id,title,schema_version,content,revision,latest_mutation_id,latest_payload_hash)
		 VALUES('folder','owner','workspace','note',1,'{"type":"doc"}',20,'',zeroblob(32)),
		       ('legacy','owner','workspace','note',1,'{"type":"doc"}',20,'',zeroblob(32))`,
		`INSERT INTO mindmax_vault_notes(note_id,owner_id,workspace_id,path,is_folder,is_read_only,duplicate_id)
		 VALUES('folder','owner','workspace','Note.md',0,0,0)`,
	} {
		if _, err := db.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, time.December, 10, 12, 0, 0, 0, time.UTC)
	ages := []time.Duration{
		91 * 24 * time.Hour, 90 * 24 * time.Hour, 89 * 24 * time.Hour,
		8*24*time.Hour + time.Hour, 8 * 24 * time.Hour, 7 * 24 * time.Hour,
		6 * 24 * time.Hour, 6*24*time.Hour - 10*time.Minute,
		24*time.Hour + 10*time.Minute, 24 * time.Hour,
		23 * time.Hour, 23*time.Hour - 10*time.Minute,
	}
	for i, age := range ages {
		if _, err := db.Exec(ctx, `INSERT INTO mindmax_note_versions(owner_id,workspace_id,note_id,revision,title,schema_version,content,updated_at)
			SELECT owner_id,workspace_id,id,$1,title,1,content,$2 FROM mindmax_notes`, i+1, database.TS(now.Add(-age))); err != nil {
			t.Fatal(err)
		}
	}
	// An old live note earns a fresh snapshot when a new edit displaces it.
	if _, err := db.Exec(ctx, `UPDATE mindmax_note_versions SET captured_at=? WHERE note_id='folder' AND revision=1`, database.TS(now)); err != nil {
		t.Fatal(err)
	}
	if err := pruneHistory(ctx, db, now); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(ctx, `SELECT revision FROM mindmax_note_versions WHERE note_id='folder' ORDER BY revision`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := database.Collect(rows, func(row *sql.Rows) (int, error) {
		var revision int
		err := row.Scan(&revision)
		return revision, err
	})
	if want := []int{1, 3, 5, 6, 8, 9, 10, 11, 12}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("kept %v, want %v: %v", got, want, err)
	}
	var legacy int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM mindmax_note_versions WHERE note_id='legacy'`).Scan(&legacy); err != nil || legacy != len(ages) {
		t.Fatalf("legacy snapshots: %d %v", legacy, err)
	}
}
