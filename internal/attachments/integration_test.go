package attachments

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
)

func TestAttachmentsIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	pool := database.OpenTest(t)
	var err error
	tokens := []string{strings.Repeat("a", 43), strings.Repeat("b", 43)}
	note := "11111111-1111-4111-8111-111111111111"
	otherNote := "11111111-1111-4111-8111-111111111112"
	for i, token := range tokens {
		u := fmt.Sprintf("user%d", i)
		ws := fmt.Sprintf("workspace%d", i)
		if _, err = pool.Exec(ctx, `INSERT INTO mindmax_users(id,name,email,password_salt,password_hash) VALUES($1,$1,$2,x'78',x'78')`, u, u+"@example.invalid"); err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, `INSERT INTO mindmax_workspaces(id,name) VALUES($1,$1)`, ws); err != nil {
			t.Fatal(err)
		}
		if _, err = pool.Exec(ctx, `INSERT INTO mindmax_memberships VALUES($1,$2,'owner')`, u, ws); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(token))
		if _, err = pool.Exec(ctx, `INSERT INTO mindmax_sessions VALUES($1,$2,$3,$4)`, sum[:], u, ws, database.TS(time.Now().Add(24*time.Hour))); err != nil {
			t.Fatal(err)
		}
	}
	for i, n := range []string{note, otherNote} {
		owner := 0
		if i == 1 {
			owner = 1
		}
		if _, err = pool.Exec(ctx, `INSERT INTO mindmax_notes(id,owner_id,workspace_id,title,schema_version,content,revision,latest_mutation_id,latest_payload_hash) VALUES($1,$2,$3,'Note',1,'{}',1,$1,$4)`, n, fmt.Sprintf("user%d", owner), fmt.Sprintf("workspace%d", owner), make([]byte, 32)); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	auth, err := identity.New(pool, "")
	if err != nil {
		t.Fatal(err)
	}
	handler := auth.RequireFileSession(New(pool, store))
	request := func(method, path, body string, account int) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:9766/api/v1/attachments"+path, strings.NewReader(body))
		r.Header.Set("Origin", "http://127.0.0.1:9766")
		r.Header.Set("Content-Type", "application/octet-stream")
		r.Header.Set("X-Filename", url.PathEscape("résumé.txt"))
		if account >= 0 {
			r.AddCookie(&http.Cookie{Name: "mindmax_session", Value: tokens[account]})
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	assert := func(w *httptest.ResponseRecorder, status int) {
		t.Helper()
		if w.Code != status {
			t.Fatalf("status %d want %d: %s", w.Code, status, w.Body.String())
		}
	}
	id := "22222222-2222-4222-8222-222222222222"
	path := "/" + id + "?noteId=" + note
	assert(request("GET", "?noteId="+note, "", -1), 401)
	assert(request("PUT", path, "hello", 1), 404)
	created := request("PUT", path, "hello", 0)
	assert(created, 200)
	retry := request("PUT", path, "hello", 0)
	assert(retry, 200)
	if retry.Body.String() != created.Body.String() {
		t.Fatal("retry response changed")
	}
	assert(request("PUT", path, "different", 0), 409)
	assert(request("GET", "/"+id, "", 1), 404)
	assert(request("PUT", "/"+id+"?noteId="+otherNote, "hello", 1), 404)
	download := request("GET", "/"+id, "", 0)
	assert(download, 200)
	if download.Body.String() != "hello" || download.Header().Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(download.Header().Get("Content-Disposition"), "attachment;") || download.Header().Get("Content-Security-Policy") == "" || download.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("unsafe download")
	}
	head := request("HEAD", "/"+id, "", 0)
	assert(head, 200)
	if head.Body.Len() != 0 || head.Header().Get("Content-Length") != "5" {
		t.Fatal("invalid HEAD")
	}
	list := request("GET", "?noteId="+note, "", 0)
	assert(list, 200)
	var listed ListResponse
	if json.Unmarshal(list.Body.Bytes(), &listed) != nil || len(listed.Attachments) != 1 || listed.Usage.Files != 1 || listed.Usage.Bytes != 5 {
		t.Fatalf("invalid list %s", list.Body.String())
	}
	// Reopening the directory preserves bytes and never needs a public storage URL.
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	newHandler := auth.RequireFileSession(New(pool, reopened))
	r := httptest.NewRequest("GET", "http://127.0.0.1:9766/api/v1/attachments/"+id, nil)
	r.AddCookie(&http.Cookie{Name: "mindmax_session", Value: tokens[0]})
	w := httptest.NewRecorder()
	newHandler.ServeHTTP(w, r)
	reopened.Close()
	assert(w, 200)
	if w.Body.String() != "hello" {
		t.Fatal("bytes lost on reopen")
	}
	// A real deferred database failure occurs at Commit, after rename. The
	// conservative unknown-outcome path preserves the original and returns only
	// the generic API failure; a retained intent can be retried after recovery.
	if _, err = pool.Exec(ctx, `CREATE TABLE zz_commit_fail(x TEXT REFERENCES mindmax_users(id) DEFERRABLE INITIALLY DEFERRED) STRICT; CREATE TRIGGER reject_attachment_commit AFTER INSERT ON mindmax_attachments BEGIN INSERT INTO zz_commit_fail VALUES('private database detail'); END`); err != nil {
		t.Fatal(err)
	}
	failedID := "55555555-5555-4555-8555-555555555555"
	before, err := os.ReadDir(filepath.Join(dir, "attachments"))
	if err != nil {
		t.Fatal(err)
	}
	rejected := request("PUT", "/"+failedID+"?noteId="+note, "commit unknown", 0)
	assert(rejected, 503)
	if strings.Contains(rejected.Body.String(), "private database detail") {
		t.Fatal("database details leaked")
	}
	after, err := os.ReadDir(filepath.Join(dir, "attachments"))
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before)+1 {
		t.Fatal("commit-error original was removed")
	}
	if _, err = pool.Exec(ctx, `DROP TRIGGER reject_attachment_commit; DROP TABLE zz_commit_fail`); err != nil {
		t.Fatal(err)
	}
	assert(request("PUT", "/"+failedID+"?noteId="+note, "commit unknown", 0), 200)
	// Remove only the synthetic retry metadata to keep the quota fixture at one.
	if _, err = pool.Exec(ctx, `DELETE FROM mindmax_attachments WHERE id=$1`, failedID); err != nil {
		t.Fatal(err)
	}
	// Fill committed count up to one slot below the note limit, then race uploads.
	if _, err = pool.Exec(ctx, `INSERT INTO mindmax_attachments(id,owner_id,workspace_id,note_id,name,media_type,size,storage_key,content_hash) WITH RECURSIVE s(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM s WHERE i<98) SELECT '33333333-3333-4333-8333-'||printf('%012d',i),'user0','workspace0',$1,'synthetic.txt','text/plain',1,'blob-'||printf('%064d',i),$2 FROM s`, note, make([]byte, 32)); err != nil {
		t.Fatal(err)
	}
	var outcomes [2]*httptest.ResponseRecorder
	var wg sync.WaitGroup
	for i := range outcomes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			outcomes[i] = request("PUT", fmt.Sprintf("/44444444-4444-4444-8444-%012d?noteId=%s", i, note), "race", 0)
		}(i)
	}
	wg.Wait()
	codes := map[int]int{}
	for _, w := range outcomes {
		codes[w.Code]++
	}
	if codes[200] != 1 || codes[413] != 1 {
		t.Fatalf("quota race %v", codes)
	}
	// The owner can replay only on the original note. Account byte and file
	// ceilings apply across all notes, independently of the per-note ceiling.
	extraNote := "66666666-6666-4666-8666-666666666666"
	if _, err = pool.Exec(ctx, `INSERT INTO mindmax_notes(id,owner_id,workspace_id,title,schema_version,content,revision,latest_mutation_id,latest_payload_hash) VALUES($1,'user0','workspace0','Other',1,'{}',1,$1,$2)`, extraNote, make([]byte, 32)); err != nil {
		t.Fatal(err)
	}
	assert(request("PUT", "/"+id+"?noteId="+extraNote, "hello", 0), 409)
	if _, err = pool.Exec(ctx, `UPDATE mindmax_attachments SET size=$1 WHERE owner_id='user0'`, MaxFileBytes); err != nil {
		t.Fatal(err)
	}
	assert(request("PUT", "/77777777-7777-4777-8777-777777777777?noteId="+extraNote, "account bytes", 0), 413)
	if _, err = pool.Exec(ctx, `UPDATE mindmax_attachments SET size=CASE WHEN id=$1 THEN 5 ELSE 1 END WHERE owner_id='user0'`, id); err != nil {
		t.Fatal(err)
	}
	// Synthetic metadata exercises account count without writing private fixtures.
	if _, err = pool.Exec(ctx, `INSERT INTO mindmax_attachments(id,owner_id,workspace_id,note_id,name,media_type,size,storage_key,content_hash) WITH RECURSIVE s(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM s WHERE i<900) SELECT '88888888-8888-4888-8888-'||printf('%012d',i),'user0','workspace0',$1,'synthetic.txt','text/plain',1,'blob-8'||printf('%063d',i),$2 FROM s`, extraNote, make([]byte, 32)); err != nil {
		t.Fatal(err)
	}
	// Use an empty third note so this refusal cannot be the per-note limit.
	emptyNote := "99999999-9999-4999-8999-999999999999"
	if _, err = pool.Exec(ctx, `INSERT INTO mindmax_notes(id,owner_id,workspace_id,title,schema_version,content,revision,latest_mutation_id,latest_payload_hash) VALUES($1,'user0','workspace0','Empty',1,'{}',1,$1,$2)`, emptyNote, make([]byte, 32)); err != nil {
		t.Fatal(err)
	}
	assert(request("PUT", "/77777777-7777-4777-8777-777777777777?noteId="+emptyNote, "account files", 0), 413)
	// Only old, generated, regular, unreferenced files are eligible for GC.
	orphan := "blob-" + strings.Repeat("e", 64)
	temp := "tmp-" + strings.Repeat("f", 64)
	recent := "blob-" + strings.Repeat("d", 64)
	link := "blob-" + strings.Repeat("c", 64)
	for _, key := range []string{orphan, temp, recent, "unrelated"} {
		if err = os.WriteFile(filepath.Join(dir, "attachments", key), []byte("orphan"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-25 * time.Hour)
	for _, key := range []string{orphan, temp, "unrelated"} {
		if err = os.Chtimes(filepath.Join(dir, "attachments", key), old, old); err != nil {
			t.Fatal(err)
		}
	}
	var referenced string
	if err = pool.QueryRow(ctx, `SELECT storage_key FROM mindmax_attachments WHERE id=$1`, id).Scan(&referenced); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(filepath.Join(dir, "attachments", referenced), old, old); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(filepath.Join(dir, "attachments", referenced), filepath.Join(dir, "attachments", link)); err != nil {
		t.Fatal(err)
	}
	counts, err := CollectGarbage(ctx, pool, store)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Removed != 2 {
		t.Fatalf("GC removed %d", counts.Removed)
	}
	for _, key := range []string{referenced, recent, "unrelated", link} {
		if _, err = os.Lstat(filepath.Join(dir, "attachments", key)); err != nil {
			t.Fatalf("removed protected entry %s", key)
		}
	}
	// GC cannot pass an active finalizer: the single writer is held by lockTx, including an unknown commit.
	lockTx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	short, stop := context.WithTimeout(ctx, 100*time.Millisecond)
	_, err = CollectGarbage(short, pool, store)
	stop()
	if err == nil {
		t.Fatal("GC ignored active finalizer lock")
	}
	lockTx.Rollback()
	// A body may finish transferring after the note has been moved to trash.
	// Finalization, including receipt replay, must recheck the active state.
	pending, err := store.receive(strings.NewReader("pending"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.remove(pending.key)
	if _, err = pool.Exec(ctx, `UPDATE mindmax_notes SET deleted_at=mm_now() WHERE id=$1`, note); err != nil {
		t.Fatal(err)
	}
	assert(request("GET", "?noteId="+note, "", 0), 404)
	assert(request("GET", "/"+id, "", 0), 404)
	assert(request("HEAD", "/"+id, "", 0), 404)
	assert(request("PUT", path, "hello", 0), 404)
	_, status := New(pool, store).finalize(ctx, identity.Principal{UserID: "user0", WorkspaceID: "workspace0"}, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", note, "pending.txt", "text/plain; charset=utf-8", pending)
	if status != 404 {
		t.Fatalf("late finalization status %d, want 404", status)
	}
	if _, err = CollectGarbage(ctx, pool, store); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(dir, "attachments", referenced)); err != nil {
		t.Fatal("GC removed trashed note's referenced original")
	}
	if _, err = pool.Exec(ctx, `UPDATE mindmax_notes SET deleted_at=NULL WHERE id=$1`, note); err != nil {
		t.Fatal(err)
	}
	assert(request("GET", "/"+id, "", 0), 200)
}
