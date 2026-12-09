package database

import (
	"context"
	"database/sql"
	"strings"
	"sync"
	"testing"
	"time"
)

var hash32 = strings.Repeat("a", 32)

func seed(t *testing.T, d *DB) {
	t.Helper()
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO mindmax_users(id,name,email,password_salt,password_hash) VALUES('u1','U','u@example.invalid',x'00',x'00')`,
		`INSERT INTO mindmax_workspaces(id,name) VALUES('w1','W')`,
		`INSERT INTO mindmax_memberships VALUES('u1','w1','owner')`,
	} {
		if _, err := d.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
}

func addNote(t *testing.T, d *DB, id, title, content string) {
	t.Helper()
	_, err := d.Exec(context.Background(), `INSERT INTO mindmax_notes(id,owner_id,workspace_id,title,schema_version,content,revision,latest_mutation_id,latest_payload_hash)
		VALUES($1,'u1','w1',$2,1,$3,1,'m',CAST($4 AS BLOB))`, id, title, content, hash32)
	if err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, d *DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := d.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func doc(text string) string {
	return `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"` + text + `"}]}]}`
}

func TestSchemaCoversAllTables(t *testing.T) {
	d := OpenTest(t)
	want := strings.Fields(`mindmax_agent_proposals mindmax_agent_runs mindmax_ai_usage mindmax_attachment_text mindmax_attachment_text_search_keys mindmax_attachments
		mindmax_auth_limits mindmax_editor_context mindmax_embedding_queue mindmax_git_sync mindmax_import_items mindmax_imports mindmax_installation
		mindmax_meeting_chunks mindmax_meeting_jobs mindmax_meeting_settings mindmax_meetings mindmax_memberships mindmax_metadata
		mindmax_note_chunks mindmax_note_versions mindmax_notes mindmax_notes_search_keys mindmax_project_shares mindmax_projects mindmax_purged_notes
		mindmax_schema_migrations mindmax_sessions mindmax_shares mindmax_sync_changes mindmax_sync_counters
		mindmax_trash_empty_receipts mindmax_users mindmax_workspaces`)
	if len(want) != 34 {
		t.Fatalf("list has %d names", len(want))
	}
	for _, name := range want {
		if count(t, d, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name=$1`, name) != 1 {
			t.Errorf("missing table %s", name)
		}
	}
}

func TestForeignKeysEnforced(t *testing.T) {
	d := OpenTest(t)
	_, err := d.Exec(context.Background(), `INSERT INTO mindmax_memberships VALUES('nobody','nowhere','owner')`)
	if !IsForeignKey(err) {
		t.Fatalf("want foreign key error, got %v", err)
	}
	seed(t, d)
	_, err = d.Exec(context.Background(), `INSERT INTO mindmax_users(id,name,email,password_salt,password_hash) VALUES('u2','U','u@example.invalid',x'00',x'00')`)
	if !IsUnique(err) {
		t.Fatalf("want unique error, got %v", err)
	}
}

func TestSyncCursorTriggers(t *testing.T) {
	d := OpenTest(t)
	ctx := context.Background()
	seed(t, d)
	addNote(t, d, "n1", "T", doc("hello"))
	cur := func() int { return count(t, d, `SELECT current_cursor FROM mindmax_sync_counters WHERE owner_id='u1'`) }
	if cur() != 1 || count(t, d, `SELECT count(*) FROM mindmax_sync_changes WHERE kind='upsert' AND "cursor"=1`) != 1 {
		t.Fatal("insert must record cursor 1")
	}
	// a view timestamp and an idempotent update emit nothing
	d.Exec(ctx, `UPDATE mindmax_notes SET last_viewed_at='2026-01-01T00:00:00.000Z' WHERE id='n1'`)
	d.Exec(ctx, `UPDATE mindmax_notes SET title='T' WHERE id='n1'`)
	if cur() != 1 {
		t.Fatalf("cursor moved on a non-change: %d", cur())
	}
	d.Exec(ctx, `UPDATE mindmax_notes SET title='T2', revision=2 WHERE id='n1'`)
	if cur() != 2 {
		t.Fatalf("real change must bump cursor: %d", cur())
	}
	d.Exec(ctx, `UPDATE mindmax_notes SET deleted_at='2026-01-01T00:00:00.000Z', revision=3 WHERE id='n1'`)
	if count(t, d, `SELECT count(*) FROM mindmax_sync_changes WHERE kind='trash' AND "cursor"=3 AND revision=3`) != 1 {
		t.Fatal("trash change missing")
	}
	if _, err := d.Exec(ctx, `DELETE FROM mindmax_notes WHERE id='n1'`); err != nil {
		t.Fatal(err)
	}
	if count(t, d, `SELECT count(*) FROM mindmax_sync_changes WHERE purged=1 AND "cursor"=4 AND revision=4 AND recorded_at IS NOT NULL`) != 1 {
		t.Fatal("purge marker missing")
	}
}

func TestEmbeddingEnqueue(t *testing.T) {
	d := OpenTest(t)
	ctx := context.Background()
	seed(t, d)
	addNote(t, d, "n1", "T", doc("x"))
	if count(t, d, `SELECT count(*) FROM mindmax_embedding_queue WHERE note_id='n1'`) != 1 {
		t.Fatal("insert must enqueue")
	}
	d.Exec(ctx, `UPDATE mindmax_embedding_queue SET attempts=3,last_error='boom',not_before='2999-01-01T00:00:00.000Z'`)
	d.Exec(ctx, `UPDATE mindmax_notes SET last_viewed_at='2026-01-01T00:00:00.000Z'`)
	if count(t, d, `SELECT attempts FROM mindmax_embedding_queue`) != 3 {
		t.Fatal("a view must not re-enqueue")
	}
	d.Exec(ctx, `UPDATE mindmax_notes SET title='T2'`)
	if count(t, d, `SELECT count(*) FROM mindmax_embedding_queue WHERE attempts=0 AND last_error='' AND not_before<'2999'`) != 1 {
		t.Fatal("a title change must reset the queue row")
	}
}

func TestNotesFTSLifecycle(t *testing.T) {
	d := OpenTest(t)
	ctx := context.Background()
	seed(t, d)
	hits := func(table, q string) int {
		return count(t, d, `SELECT count(*) FROM `+table+` WHERE `+table+` MATCH $1`, q)
	}
	addNote(t, d, "n1", "Weekly sync", doc("मीटिंग में बजट पर चर्चा, budget review, running late"))
	for _, q := range []string{"मीटिंग", "बजट", "मीटि*", "budget", "sync"} {
		if hits("mindmax_notes_fts", `"`+strings.TrimSuffix(q, "*")+`"`+strings.TrimPrefix(q, strings.TrimSuffix(q, "*"))) != 1 {
			t.Errorf("unicode61 query %q found nothing", q)
		}
	}
	if hits("mindmax_notes_fts", `"run"`) != 0 || hits("mindmax_notes_fts_en", `"run"`) != 1 {
		t.Fatal("running must match run only through the porter table")
	}
	d.Exec(ctx, `UPDATE mindmax_notes SET content=$1 WHERE id='n1'`, doc("completely different"))
	if hits("mindmax_notes_fts", `"बजट"`) != 0 || hits("mindmax_notes_fts", `"different"`) != 1 {
		t.Fatal("update must reindex")
	}
	d.Exec(ctx, `UPDATE mindmax_notes SET deleted_at='2026-01-01T00:00:00.000Z' WHERE id='n1'`)
	if hits("mindmax_notes_fts", `"different"`) != 0 || hits("mindmax_notes_fts_en", `"differ"`) != 0 {
		t.Fatal("trashed note must leave the index")
	}
	d.Exec(ctx, `UPDATE mindmax_notes SET deleted_at=NULL WHERE id='n1'`)
	if hits("mindmax_notes_fts", `"different"`) != 1 {
		t.Fatal("restored note must return to the index")
	}
	d.Exec(ctx, `DELETE FROM mindmax_notes WHERE id='n1'`)
	if count(t, d, `SELECT count(*) FROM mindmax_notes_fts`) != 0 || count(t, d, `SELECT count(*) FROM mindmax_notes_fts_en`) != 0 {
		t.Fatal("deleted note must leave the index")
	}
	addNote(t, d, "n2", "Trashed at birth", doc("x"))
	d.Exec(ctx, `UPDATE mindmax_notes SET deleted_at='2026-01-01T00:00:00.000Z' WHERE id='n2'`)
}

func TestAttachmentTextFTS(t *testing.T) {
	d := OpenTest(t)
	ctx := context.Background()
	seed(t, d)
	addNote(t, d, "n1", "T", doc("x"))
	key := "blob-" + strings.Repeat("a", 64)
	if _, err := d.Exec(ctx, `INSERT INTO mindmax_attachments(id,owner_id,workspace_id,note_id,name,media_type,size,storage_key,content_hash) VALUES('a1','u1','w1','n1','f.txt','text/plain',5,$1,CAST($2 AS BLOB))`, key, hash32); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ctx, `INSERT INTO mindmax_attachments(id,owner_id,workspace_id,note_id,name,media_type,size,storage_key,content_hash) VALUES('a2','u1','w1','n1','f.txt','text/plain',5,'blob-zz',CAST($1 AS BLOB))`, hash32); err == nil {
		t.Fatal("bad storage key accepted")
	}
	d.Exec(ctx, `INSERT INTO mindmax_attachment_text(attachment_id,owner_id,workspace_id,status,body) VALUES('a1','u1','w1','failed','मीटिंग running')`)
	n := func(tbl, q string) int {
		return count(t, d, `SELECT count(*) FROM `+tbl+` WHERE `+tbl+` MATCH $1`, q)
	}
	if n("mindmax_attachment_text_fts", `"मीटिंग"`) != 0 {
		t.Fatal("non-indexed status must not be searchable")
	}
	d.Exec(ctx, `UPDATE mindmax_attachment_text SET status='indexed' WHERE attachment_id='a1'`)
	if n("mindmax_attachment_text_fts", `"मीटिंग"`) != 1 || n("mindmax_attachment_text_fts_en", `"run"`) != 1 {
		t.Fatal("indexed row must be searchable")
	}
	d.Exec(ctx, `DELETE FROM mindmax_attachments WHERE id='a1'`)
	if n("mindmax_attachment_text_fts", `"मीटिंग"`) != 0 {
		t.Fatal("cascade delete must drop the index row")
	}
}

func TestNoteText(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{doc("a"), "a"},
		{`{"content":[{"text":"a"},{"content":[{"text":"b"}]},{"text":"c"}]}`, "a b c"},
		{`{"text":{"text":"nested"},"other":"skip","list":["skip"]}`, "nested"},
		{`{"text":5,"x":{"text":"y"}}`, "y"},
		{`{}`, ""},
		{`not json`, ""},
	} {
		if got := NoteText([]byte(c.in)); got != c.want {
			t.Errorf("%s: got %q want %q", c.in, got, c.want)
		}
	}
	long := `{"text":"` + strings.Repeat("é", 300000) + `"}`
	if got := NoteText([]byte(long)); len([]rune(got)) != 250000 {
		t.Fatalf("not cut to 250000 characters: %d", len([]rune(got)))
	}
	d := OpenTest(t)
	var s string
	if err := d.QueryRow(context.Background(), `SELECT mm_note_text($1)`, doc("via sql")).Scan(&s); err != nil || s != "via sql" {
		t.Fatalf("sql function: %q %v", s, err)
	}
}

func TestTimeRoundTrip(t *testing.T) {
	d := OpenTest(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 7, 10, 30, 15, 123456789, time.FixedZone("x", 5*3600))
	if TS(at) != "2026-12-07T05:30:15.123Z" {
		t.Fatalf("TS: %s", TS(at))
	}
	if _, err := d.Exec(ctx, `INSERT INTO mindmax_workspaces(id,name,created_at) VALUES('w',$1,$2)`, "W", Time{at}); err != nil {
		t.Fatal(err)
	}
	var got Time
	if err := d.QueryRow(ctx, `SELECT created_at FROM mindmax_workspaces WHERE id='w'`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if !got.Time.Equal(at.Truncate(time.Millisecond)) || got.Time.Location() != time.UTC {
		t.Fatalf("round trip: %v", got.Time)
	}
	var n NullTime
	if err := d.QueryRow(ctx, `SELECT disabled_at FROM mindmax_users WHERE 0 UNION ALL SELECT NULL`).Scan(&n); err != nil || n.Valid {
		t.Fatalf("null: %v %v", n, err)
	}
	if v, _ := n.Value(); v != nil {
		t.Fatal("null value")
	}
	if err := d.QueryRow(ctx, `SELECT NULL`).Scan(&got); err == nil {
		t.Fatal("NULL into Time must fail")
	}
	var now string
	d.QueryRow(ctx, `SELECT mm_now()`).Scan(&now)
	if _, err := time.Parse(time.RFC3339Nano, now); err != nil || !strings.HasSuffix(now, "Z") {
		t.Fatalf("mm_now: %q", now)
	}
}

func TestConcurrentWritersSerialise(t *testing.T) {
	d := OpenTest(t)
	ctx := context.Background()
	if _, err := d.Exec(ctx, `INSERT INTO mindmax_metadata VALUES('n','0')`); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- d.Write(ctx, func(tx *Tx) error {
				var v int
				if err := tx.QueryRow(ctx, `SELECT CAST(value AS INTEGER) FROM mindmax_metadata WHERE key='n'`).Scan(&v); err != nil {
					return err
				}
				time.Sleep(50 * time.Millisecond)
				_, err := tx.Exec(ctx, `UPDATE mindmax_metadata SET value=$1 WHERE key='n'`, v+1)
				return err
			})
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var v string
	d.QueryRow(ctx, `SELECT value FROM mindmax_metadata WHERE key='n'`).Scan(&v)
	if v != "2" {
		t.Fatalf("writes were not serialised: %s", v)
	}
	// rollback on error
	_ = d.Write(ctx, func(tx *Tx) error {
		tx.Exec(ctx, `UPDATE mindmax_metadata SET value='9'`)
		return ErrNoRows
	})
	d.QueryRow(ctx, `SELECT value FROM mindmax_metadata WHERE key='n'`).Scan(&v)
	if v != "2" {
		t.Fatal("failed Write must roll back")
	}
	// JSONList and Collect
	rows, err := d.Query(ctx, `SELECT key FROM mindmax_metadata WHERE key IN (SELECT value FROM json_each($1))`, JSONList([]string{"n", "z"}))
	if err != nil {
		t.Fatal(err)
	}
	keys, err := Collect(rows, func(r *sql.Rows) (string, error) { var s string; return s, r.Scan(&s) })
	if err != nil || len(keys) != 1 || keys[0] != "n" {
		t.Fatalf("collect: %v %v", keys, err)
	}
}

func TestFTSSurvivesVacuum(t *testing.T) {
	d := OpenTest(t)
	ctx := context.Background()
	seed(t, d)
	addNote(t, d, "n1", "One", doc("alpha"))
	addNote(t, d, "n2", "Two", doc("bravo"))
	addNote(t, d, "n3", "Three", doc("charlie"))
	if _, err := d.Exec(ctx, `DELETE FROM mindmax_notes WHERE id='n1'`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ctx, `VACUUM`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ctx, `UPDATE mindmax_notes SET content=$1 WHERE id='n3'`, doc("delta")); err != nil {
		t.Fatal(err)
	}
	for word, id := range map[string]string{"bravo": "n2", "delta": "n3"} {
		var got string
		err := d.QueryRow(ctx, `SELECT n.id FROM mindmax_notes_fts f JOIN mindmax_notes_search_keys k ON k.id=f.rowid JOIN mindmax_notes n ON n.id=k.note_id WHERE mindmax_notes_fts MATCH $1`, `"`+word+`"`).Scan(&got)
		if err != nil || got != id {
			t.Fatalf("%s: got %q %v want %s", word, got, err, id)
		}
	}
	if count(t, d, `SELECT count(*) FROM mindmax_notes_fts WHERE mindmax_notes_fts MATCH '"charlie" OR "alpha"'`) != 0 || count(t, d, `SELECT count(*) FROM mindmax_notes_search_keys`) != 2 {
		t.Fatal("stale index rows or keys")
	}
}

func TestEditorContextTrigger(t *testing.T) {
	d := OpenTest(t)
	ctx := context.Background()
	seed(t, d)
	addNote(t, d, "n1", "T", doc("x"))
	edited := func() (v *string) {
		if err := d.QueryRow(ctx, `SELECT edited_by FROM mindmax_notes WHERE id='n1'`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	changes := func() int { return count(t, d, `SELECT count(*) FROM mindmax_sync_changes`) }
	// without a context row: NULL, one change row
	d.Exec(ctx, `UPDATE mindmax_notes SET revision=2 WHERE id='n1'`)
	if edited() != nil || changes() != 2 {
		t.Fatalf("no context: %v, %d changes", edited(), changes())
	}
	err := d.Write(ctx, func(tx *Tx) error {
		if _, err := tx.Exec(ctx, `INSERT OR REPLACE INTO mindmax_editor_context VALUES (1,'editor-1')`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE mindmax_notes SET revision=3 WHERE id='n1'`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM mindmax_editor_context`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if e := edited(); e == nil || *e != "editor-1" {
		t.Fatalf("with context: %v", e)
	}
	// exactly one extra change row, no extra embedding or FTS churn
	if changes() != 3 {
		t.Fatalf("nested update emitted extra changes: %d", changes())
	}
	// a later bump after the context is removed clears it again
	d.Exec(ctx, `UPDATE mindmax_notes SET revision=4 WHERE id='n1'`)
	if edited() != nil || changes() != 4 {
		t.Fatalf("after context removed: %v, %d", edited(), changes())
	}
	if count(t, d, `SELECT count(*) FROM mindmax_notes_fts WHERE mindmax_notes_fts MATCH '"x"'`) != 1 {
		t.Fatal("index damaged")
	}
}
