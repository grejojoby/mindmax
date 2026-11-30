package recovery

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/grejojoby/mindmax/internal/attachments"
	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/meetings"
	"github.com/grejojoby/mindmax/internal/notes"
	"github.com/grejojoby/mindmax/internal/syncfeed"
)

// TestPurgeIntegration covers permanent deletion (R1.1) against real PostgreSQL and private storage.
func TestPurgeIntegration(t *testing.T) {
	url := os.Getenv("MINDMAX_RECOVERY_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set MINDMAX_RECOVERY_TEST_DATABASE_URL to a disposable empty database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	store, err := database.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	pool := store.IdentityPool()
	var count int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("refusing nonempty public schema")
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err := pool.Exec(cleanup, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
			t.Error(err)
		}
	}()
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	tokens := []string{strings.Repeat("c", 43), strings.Repeat("d", 43)}
	for i, token := range tokens {
		u, ws := fmt.Sprintf("purge-user%d", i), fmt.Sprintf("purge-workspace%d", i)
		exec(`INSERT INTO public.mindmax_users(id,name,email,password_salt,password_hash) VALUES($1,$1,$1||'@example.invalid','x','x')`, u)
		exec(`INSERT INTO public.mindmax_workspaces(id,name) VALUES($1,$1)`, ws)
		exec(`INSERT INTO public.mindmax_memberships VALUES($1,$2,'owner')`, u, ws)
		sum := sha256.Sum256([]byte(token))
		exec(`INSERT INTO public.mindmax_sessions VALUES($1,$2,$3,CURRENT_TIMESTAMP+INTERVAL '1 day')`, sum[:], u, ws)
	}
	dataDir := t.TempDir()
	files, err := attachments.Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	audio, err := meetings.OpenStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer audio.Close()
	auth, err := identity.New(pool, "")
	if err != nil {
		t.Fatal(err)
	}
	recovery := auth.RequireSession(New(pool).WithStores(files, audio))
	ordinary := auth.RequireSession(notes.New(pool))
	feed := syncfeed.New(pool)
	req := func(method, path, body string, account int) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:9766/api/v1/"+path, strings.NewReader(body))
		r.Header.Set("Origin", "http://127.0.0.1:9766")
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: "mindmax_session", Value: tokens[account]})
		w := httptest.NewRecorder()
		switch {
		case strings.HasPrefix(path, "notes"):
			ordinary.ServeHTTP(w, r)
		case strings.HasPrefix(path, "sync/state/"):
			auth.RequireSession(http.HandlerFunc(feed.State)).ServeHTTP(w, r)
		case strings.HasPrefix(path, "sync/changes"):
			auth.RequireSession(feed).ServeHTTP(w, r)
		default:
			recovery.ServeHTTP(w, r)
		}
		return w
	}
	check := func(w *httptest.ResponseRecorder, status int) map[string]any {
		t.Helper()
		if w.Code != status {
			t.Fatalf("status %d want %d: %s", w.Code, status, w.Body.String())
		}
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	m := 0
	save := func(id string, rev int) {
		t.Helper()
		m++
		check(req("PUT", "notes/"+id, fmt.Sprintf(`{"mutationId":"44444444-4444-4444-8444-%012d","expectedRevision":%d,"title":"t%d","schemaVersion":1,"content":{"type":"doc","content":[{"type":"paragraph","attrs":{"id":"77777777-7777-4777-8777-777777777777"}}]}}`, m, rev, m), 0), 200)
	}
	mutation := func(n, rev int) string {
		return fmt.Sprintf(`{"mutationId":"55555555-5555-4555-8555-%012d","expectedRevision":%d}`, n, rev)
	}
	trash := func(id string, rev int) {
		t.Helper()
		m++
		check(req("POST", "recovery/"+id+"/trash", mutation(m+1000, rev), 0), 200)
	}
	const owner, ws = "purge-user0", "purge-workspace0"
	note := "a1111111-1111-4111-8111-111111111111"
	minutes := "a2222222-2222-4222-8222-222222222222"
	save(note, 0)
	save(note, 1) // keeps one previous version
	save(minutes, 0)
	blob := "blob-" + strings.Repeat("ab", 32)
	blobPath := filepath.Join(dataDir, "attachments", blob)
	if err = os.WriteFile(blobPath, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO public.mindmax_attachments(id,owner_id,workspace_id,note_id,name,media_type,size,storage_key,content_hash) VALUES('a3333333-3333-4333-8333-333333333333',$1,$2,$3,'a.txt','text/plain',5,$4,$5)`, owner, ws, note, blob, make([]byte, 32))
	meeting := "a4444444-4444-4444-8444-444444444444"
	exec(`INSERT INTO public.mindmax_meetings(id,owner_id,workspace_id,title,source,audio_bytes,note_id,minutes_note_id) VALUES($1,$2,$3,'Call','upload',7,$4,$5)`, meeting, owner, ws, note, minutes)
	exec(`INSERT INTO public.mindmax_meeting_chunks VALUES($1,0,0,7,$2)`, meeting, make([]byte, 32))
	chunkPath := filepath.Join(dataDir, "meetings", "c-"+meeting+"-0-0")
	if err = os.WriteFile(chunkPath, []byte("1234567"), 0600); err != nil {
		t.Fatal(err)
	}
	// Another note's meeting uses note as its minutes note: it must stay, detached.
	other := "a5555555-5555-4555-8555-555555555555"
	save(other, 0)
	exec(`INSERT INTO public.mindmax_meetings(id,owner_id,workspace_id,title,source,note_id,minutes_note_id) VALUES('a6666666-6666-4666-8666-666666666666',$1,$2,'Other','upload',$3,$4)`, owner, ws, other, note)
	exec(`INSERT INTO public.mindmax_shares(id,owner_id,workspace_id,note_id,recipient_id) VALUES('a7777777-7777-4777-8777-777777777777',$1,$2,$3,'purge-user1')`, owner, ws, note)

	// Only trashed, owned notes can be previewed or purged.
	check(req("GET", "recovery/"+note+"/purge-preview", "", 0), 404)
	check(req("POST", "recovery/"+note+"/purge", mutation(1, 2), 0), 404)
	trash(note, 2)
	check(req("GET", "recovery/"+note+"/purge-preview", "", 1), 404)
	out := check(req("GET", "recovery/"+note+"/purge-preview", "", 0), 200)
	preview := out["preview"].(map[string]any)
	if preview["versions"] != float64(1) || preview["files"] != float64(1) || preview["fileBytes"] != float64(5) || preview["meetings"] != float64(1) || preview["audioBytes"] != float64(7) || preview["shares"] != float64(1) {
		t.Fatalf("preview %v", out)
	}
	check(req("POST", "recovery/"+note+"/purge", mutation(1, 2), 0), 409) // stale revision
	check(req("POST", "recovery/"+note+"/purge", mutation(1, 3), 1), 404) // other account

	// A running job on the note's meeting blocks the purge and changes nothing.
	exec(`INSERT INTO public.mindmax_meeting_jobs(id,meeting_id,kind,state) VALUES('a8888888-8888-4888-8888-888888888888',$1,'transcribe','running')`, meeting)
	if out = check(req("POST", "recovery/"+note+"/purge", mutation(1, 3), 0), 409); out["code"] != "meeting-busy" {
		t.Fatalf("busy %v", out)
	}
	exec(`UPDATE public.mindmax_meeting_jobs SET state='done'`)

	out = check(req("POST", "recovery/"+note+"/purge", mutation(2, 3), 0), 200)
	if out["noteId"] != note || out["freedBytes"] != float64(12) {
		t.Fatalf("purge %v", out)
	}
	for _, path := range []string{blobPath, chunkPath} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("%s still exists: %v", path, err)
		}
	}
	var left int
	if err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM public.mindmax_notes WHERE id=$1)+(SELECT count(*) FROM public.mindmax_note_versions WHERE note_id=$1)
		+(SELECT count(*) FROM public.mindmax_attachments WHERE note_id=$1)+(SELECT count(*) FROM public.mindmax_meetings WHERE note_id=$1 OR minutes_note_id=$1)
		+(SELECT count(*) FROM public.mindmax_shares WHERE note_id=$1)+(SELECT count(*) FROM public.mindmax_embedding_queue WHERE note_id=$1)`, note).Scan(&left); err != nil || left != 0 {
		t.Fatalf("rows left %d %v", left, err)
	}
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_meetings WHERE id='a6666666-6666-4666-8666-666666666666' AND minutes_note_id IS NULL`).Scan(&left); err != nil || left != 1 {
		t.Fatalf("detached meeting %d %v", left, err)
	}
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_notes WHERE id=$1`, minutes).Scan(&left); err != nil || left != 1 {
		t.Fatalf("minutes note must stay: %d %v", left, err)
	}
	// Exact retry replays; another request for the gone note is 404; a late create cannot resurrect it.
	if out = check(req("POST", "recovery/"+note+"/purge", mutation(2, 3), 0), 200); out["freedBytes"] != float64(12) {
		t.Fatalf("replay %v", out)
	}
	check(req("POST", "recovery/"+note+"/purge", mutation(3, 3), 0), 404)
	check(req("PUT", "notes/"+note, `{"mutationId":"44444444-4444-4444-8444-999999999999","expectedRevision":0,"title":"back","schemaVersion":1,"content":{"type":"doc","content":[{"type":"paragraph","attrs":{"id":"77777777-7777-4777-8777-777777777777"}}]}}`, 0), 404)

	// Devices learn of the purge as a newer trash event, and the state lookup reports it.
	state := check(req("GET", "sync/state/"+note, "", 0), 200)
	if state["kind"] != "trash" || state["purged"] != true || state["revision"] != float64(4) {
		t.Fatalf("state %v", state)
	}
	check(req("GET", "sync/state/"+note, "", 1), 404)
	changes := check(req("GET", "sync/changes", "", 0), 200)["changes"].([]any)
	var marker map[string]any
	for _, c := range changes {
		if c.(map[string]any)["noteId"] == note {
			marker = c.(map[string]any)
		}
	}
	if marker == nil || marker["kind"] != "trash" || marker["purged"] != true || marker["revision"] != float64(4) {
		t.Fatalf("feed marker %v in %v", marker, changes)
	}
	firstCursor := changes[0].(map[string]any)["cursor"].(string)

	// Empty trash removes notes trashed at or before asOf, in bounded batches, and replays exactly.
	ids := []string{"b1111111-1111-4111-8111-111111111111", "b2222222-2222-4222-8222-222222222222", "b3333333-3333-4333-8333-333333333333"}
	for _, id := range ids {
		save(id, 0)
	}
	trash(ids[0], 1)
	trash(ids[1], 1)
	out = check(req("GET", "recovery/trash/purge-preview", "", 0), 200)
	asOf, _ := out["asOf"].(string)
	if out["notes"] != float64(2) || asOf == "" {
		t.Fatalf("trash preview %v", out)
	}
	trash(ids[2], 1) // after the dialog opened: not included
	empty := fmt.Sprintf(`{"mutationId":"66666666-6666-4666-8666-000000000001","asOf":%q}`, asOf)
	if out = check(req("POST", "recovery/trash/empty", empty, 0), 200); out["deleted"] != float64(2) || out["remaining"] != false {
		t.Fatalf("empty %v", out)
	}
	if out = check(req("POST", "recovery/trash/empty", empty, 0), 200); out["deleted"] != float64(2) {
		t.Fatalf("empty replay %v", out)
	}
	check(req("POST", "recovery/trash/empty", fmt.Sprintf(`{"mutationId":"66666666-6666-4666-8666-000000000001","asOf":%q}`, time.Now().UTC().Format(time.RFC3339Nano)), 0), 409)
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_notes WHERE deleted_at IS NOT NULL`).Scan(&left); err != nil || left != 1 {
		t.Fatalf("trash left %d %v", left, err)
	}
	check(req("POST", "recovery/trash/empty", `{"mutationId":"66666666-6666-4666-8666-000000000002","asOf":"yesterday"}`, 0), 422)

	// Expired purge markers raise the floor: an older cursor must resynchronize, a fresh device need not.
	exec(`UPDATE public.mindmax_sync_changes SET recorded_at=clock_timestamp()-interval '91 days' WHERE purged`)
	removed, err := syncfeed.ExpirePurgeMarkers(ctx, pool, syncfeed.PurgeMarkerRetention)
	if err != nil || removed != 3 {
		t.Fatalf("expired %d %v", removed, err)
	}
	if out = check(req("GET", "sync/changes?after="+firstCursor, "", 0), 410); out["reason"] != "expired" {
		t.Fatalf("floor %v", out)
	}
	check(req("GET", "sync/changes", "", 0), 200)
	if state = check(req("GET", "sync/state/"+note, "", 0), 200); state["purged"] != true {
		t.Fatalf("registry outlives the marker: %v", state)
	}
}
