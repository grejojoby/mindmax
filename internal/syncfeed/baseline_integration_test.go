package syncfeed

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
)

// The PostgreSQL baseline-upgrade migration (0009) does not exist on SQLite: the schema triggers write every event
// from the first insert. This keeps the intent: events are ordered per scope by commit, scopes are independent.
func TestBaselineUpgradeIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	pool := database.OpenTest(t)
	for i := 0; i < 2; i++ {
		user, space := fmt.Sprintf("user%d", i), fmt.Sprintf("space%d", i)
		for _, q := range []string{
			`INSERT INTO mindmax_users(id,name,email,password_salt,password_hash) VALUES($1,$1,$1||'@example.invalid',x'78',x'78')`,
			`INSERT INTO mindmax_workspaces(id,name) VALUES($2,$2)`,
			`INSERT INTO mindmax_memberships VALUES($1,$2,'owner')`,
		} {
			if _, err := pool.Exec(ctx, q, user, space); err != nil {
				t.Fatal(err)
			}
		}
	}
	insert := func(n int, user, space string, deleted bool) {
		t.Helper()
		id := fmt.Sprintf("00000000-0000-4000-8000-%012d", n)
		_, e := pool.Exec(ctx, `INSERT INTO mindmax_notes(id,owner_id,workspace_id,title,schema_version,content,revision,latest_mutation_id,latest_payload_hash,deleted_at) VALUES($1,$2,$3,'Note',1,'{"type":"doc","content":[]}',1,$1,randomblob(32),CASE WHEN $4 THEN mm_now() ELSE NULL END)`, id, user, space, deleted)
		if e != nil {
			t.Fatal(e)
		}
	}
	insert(2, "user0", "space0", false)
	insert(4, "user0", "space0", false)
	insert(1, "user0", "space0", false)
	insert(3, "user0", "space0", true)
	insert(5, "user1", "space1", false)
	var order string
	if err := pool.QueryRow(ctx, `SELECT group_concat(substr(note_id,-1)||':'||kind,',') FROM (SELECT note_id,kind FROM mindmax_sync_changes WHERE owner_id='user0' AND workspace_id='space0' ORDER BY "cursor")`).Scan(&order); err != nil {
		t.Fatal(err)
	}
	if order != "2:upsert,4:upsert,1:upsert,3:trash" {
		t.Fatalf("unexpected ordering: %s", order)
	}
	var other, count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM mindmax_sync_changes WHERE owner_id='user1' AND workspace_id='space1' AND "cursor"=1 AND kind='upsert'`).Scan(&other); err != nil || other != 1 {
		t.Fatalf("other scope: %d %v", other, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM mindmax_sync_changes`).Scan(&count); err != nil || count != 5 {
		t.Fatalf("event count: %d %v", count, err)
	}
}
