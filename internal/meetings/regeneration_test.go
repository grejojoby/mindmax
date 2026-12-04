package meetings

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/notes"
)

// D3. Runs only with MINDMAX_MEETINGS_TEST_DATABASE_URL pointing at an empty, disposable PostgreSQL database.
// Minutes delivered by the Mac app are regenerated after the person worked on the action items through the
// normal notes save.
func TestMinutesRegenerationKeepsTaskState(t *testing.T) {
	databaseURL := os.Getenv("MINDMAX_MEETINGS_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set MINDMAX_MEETINGS_TEST_DATABASE_URL to a disposable empty database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	store, err := database.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	pool := store.IdentityPool()
	var count int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("refusing nonempty public schema (%d, %v)", count, err)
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
	token := strings.Repeat("a", 43)
	for _, q := range []string{
		`INSERT INTO public.mindmax_users(id,name,email,password_salt,password_hash) VALUES('user0','user0','user0@example.invalid','x','x')`,
		`INSERT INTO public.mindmax_workspaces(id,name) VALUES('workspace0','workspace0')`,
		`INSERT INTO public.mindmax_memberships VALUES('user0','workspace0','owner')`,
	} {
		if _, err = pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	sum := sha256.Sum256([]byte(token))
	if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_sessions VALUES($1,'user0','workspace0',CURRENT_TIMESTAMP+INTERVAL '1 day')`, sum[:]); err != nil {
		t.Fatal(err)
	}
	host := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_notes(id,owner_id,workspace_id,title,schema_version,content,revision,latest_mutation_id,latest_payload_hash) VALUES($1,'user0','workspace0','Host note',1,$2,1,$3,$4)`,
		host, `{"type":"doc","content":[{"type":"paragraph","attrs":{"id":"cccccccc-cccc-4ccc-8ccc-cccccccccccc"}}]}`, "dddddddd-dddd-4ddd-8ddd-dddddddddddd", make([]byte, 32)); err != nil {
		t.Fatal(err)
	}
	auth, err := identity.New(pool, "")
	if err != nil {
		t.Fatal(err)
	}
	files, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	sealer, _ := NewSealer("AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=")
	routes := New(pool, files, sealer, &fakeAudio{seconds: 20}).Routes(auth.RequireSession, auth.RequireFileSession)
	noteRoutes := auth.RequireSession(notes.New(pool))

	call := func(method, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://127.0.0.1:9766"+path, strings.NewReader(body))
		r.Header.Set("Origin", "http://127.0.0.1:9766")
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: "mindmax_session", Value: token})
		w := httptest.NewRecorder()
		if strings.HasPrefix(path, "/api/v1/notes") {
			noteRoutes.ServeHTTP(w, r)
		} else {
			routes.ServeHTTP(w, r)
		}
		if w.Code != want {
			t.Fatalf("%s %s: status %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	// Meeting n is titled "M<n>"; its minutes note is "M<n> — minutes".
	created := map[int]bool{}
	deliver := func(n int, summary string, tasks ...[2]string) {
		t.Helper()
		id := fmt.Sprintf("5555555%d-5555-4555-8555-555555555555", n)
		items := []any{}
		for _, task := range tasks {
			items = append(items, map[string]any{"task": task[0], "owner": "Asha", "deadline": nil, "evidence": []string{task[1]}})
		}
		body, _ := json.Marshal(map[string]any{
			"transcript": map[string]any{"provider": "apple-speechtranscriber-ondevice", "locale": "en-IN", "timing": "exact", "segments": []any{
				map[string]any{"id": "s0001", "start": 0, "end": 3, "text": "We ship on Friday."},
				map[string]any{"id": "s0002", "start": 3, "end": 6, "text": "Asha owns the release."},
				map[string]any{"id": "s0003", "start": 6, "end": 9, "text": "Someone writes the notes."},
			}},
			"minutes": map[string]any{"provider": "apple-systemlanguagemodel", "outputLanguage": "English",
				"summary": []any{map[string]any{"text": summary, "evidence": []string{"s0001"}}}, "actionItems": items, "conclusions": []any{}},
		})
		if !created[n] {
			created[n] = true
			call("POST", "/api/v1/meetings", fmt.Sprintf(`{"id":%q,"title":"M%d","source":"native","noteId":%q}`, id, n, host), 201)
		}
		call("POST", "/api/v1/meetings/"+id+"/results", string(body), 200)
	}
	minutesNote := func(n int) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `SELECT minutes_note_id::text FROM public.mindmax_meetings WHERE id=$1`, fmt.Sprintf("5555555%d-5555-4555-8555-555555555555", n)).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	readDoc := func(noteID string) (title string, revision int64, doc any) {
		t.Helper()
		var content []byte
		if err := pool.QueryRow(ctx, `SELECT title,revision,content FROM public.mindmax_notes WHERE id=$1`, noteID).Scan(&title, &revision, &content); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(content, &doc); err != nil {
			t.Fatal(err)
		}
		return
	}
	// edit is the normal notes save: GET the note, change its task items, PUT with the current revision.
	edit := func(noteID string, change func(items []map[string]any)) {
		t.Helper()
		var env struct {
			Note struct {
				Title         string
				Revision      int64
				SchemaVersion int
				Content       json.RawMessage
			} `json:"note"`
		}
		if err := json.Unmarshal(call("GET", "/api/v1/notes/"+noteID, "", 200).Body.Bytes(), &env); err != nil {
			t.Fatal(err)
		}
		n := env.Note
		var doc any
		if err := json.Unmarshal(n.Content, &doc); err != nil {
			t.Fatal(err)
		}
		change(taskItems(doc))
		content, _ := json.Marshal(doc)
		call("PUT", "/api/v1/notes/"+noteID, fmt.Sprintf(`{"mutationId":%q,"expectedRevision":%d,"title":%q,"schemaVersion":%d,"content":%s}`, notes.NewID(), n.Revision, n.Title, n.SchemaVersion, content), 200)
	}
	siblings := func(n int) int {
		t.Helper()
		var c int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_notes WHERE parent_id=$1 AND title LIKE $2`, host, fmt.Sprintf("M%d — minutes%%", n)).Scan(&c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	itemOf := func(items []map[string]any, text string) map[string]any {
		t.Helper()
		for _, it := range items {
			if strings.HasPrefix(nodeText(it), text) {
				return it
			}
		}
		t.Fatalf("no task item %q", text)
		return nil
	}
	attrsOf := func(it map[string]any) map[string]any { a, _ := it["attrs"].(map[string]any); return a }
	release, notesTask := [2]string{"Own the release", "s0002"}, [2]string{"Write the notes", "s0003"}

	t.Run("tick then regenerate", func(t *testing.T) {
		deliver(1, "Ship Friday", release, notesTask)
		id := minutesNote(1)
		edit(id, func(items []map[string]any) { attrsOf(itemOf(items, "Own the release"))["checked"] = true })
		deliver(1, "Ship Friday, again", release, notesTask)
		if siblings(1) != 1 || minutesNote(1) != id {
			t.Fatalf("expected an in-place rewrite, found %d notes; minutes note %s -> %s", siblings(1), id, minutesNote(1))
		}
		title, _, doc := readDoc(id)
		items := taskItems(doc)
		if !strings.Contains(title, "minutes") || strings.Contains(title, "regenerated") || len(items) != 2 ||
			attrsOf(itemOf(items, "Own the release"))["checked"] != true || attrsOf(itemOf(items, "Write the notes"))["checked"] != false {
			t.Fatalf("tick lost or items duplicated: %q %+v", title, items)
		}
	})
	t.Run("owner and due carried", func(t *testing.T) {
		deliver(2, "Ship Friday", release, notesTask)
		id := minutesNote(2)
		edit(id, func(items []map[string]any) {
			a := attrsOf(itemOf(items, "Own the release"))
			a["owner"], a["due"] = "Ben", "2026-12-10"
		})
		deliver(2, "Ship Friday, again", release, notesTask)
		if siblings(2) != 1 || minutesNote(2) != id {
			t.Fatalf("expected an in-place rewrite, found %d notes", siblings(2))
		}
		_, _, doc := readDoc(id)
		items := taskItems(doc)
		a, other := attrsOf(itemOf(items, "Own the release")), attrsOf(itemOf(items, "Write the notes"))
		if a["owner"] != "Ben" || a["due"] != "2026-12-10" || other["owner"] != "Asha" || other["due"] != nil {
			t.Fatalf("the person's values must win over generated ones: %+v %+v", a, other)
		}
	})
	t.Run("text edited keeps the old rule", func(t *testing.T) {
		deliver(3, "Ship Friday", release, notesTask)
		id := minutesNote(3)
		edit(id, func(items []map[string]any) {
			p := itemOf(items, "Own the release")["content"].([]any)[0].(map[string]any)["content"].([]any)[0].(map[string]any)
			p["text"] = p["text"].(string) + " by noon"
		})
		deliver(3, "Ship Friday, again", release, notesTask)
		if minutesNote(3) == id || siblings(3) != 2 {
			t.Fatalf("an edited note must never be overwritten: %d notes", siblings(3))
		}
		if _, _, doc := readDoc(id); !strings.Contains(nodeText(doc), "by noon") {
			t.Fatal("the edited note must be untouched")
		}
	})
	t.Run("vanished item drops its state", func(t *testing.T) {
		deliver(4, "Ship Friday", release, notesTask)
		id := minutesNote(4)
		edit(id, func(items []map[string]any) { attrsOf(itemOf(items, "Write the notes"))["checked"] = true })
		deliver(4, "Ship Friday, again", release, [2]string{"Book the room", "s0001"})
		if siblings(4) != 1 || minutesNote(4) != id {
			t.Fatalf("expected an in-place rewrite, found %d notes", siblings(4))
		}
		_, _, doc := readDoc(id)
		items := taskItems(doc)
		if len(items) != 2 || strings.Contains(nodeText(doc), "Write the notes") {
			t.Fatalf("%+v", items)
		}
		for _, it := range items {
			if attrsOf(it)["checked"] != false {
				t.Fatalf("state of a vanished item must not land on another: %+v", items)
			}
		}
	})
	t.Run("same cited lines match a reworded item", func(t *testing.T) {
		deliver(5, "Ship Friday", release, notesTask)
		id := minutesNote(5)
		edit(id, func(items []map[string]any) { attrsOf(itemOf(items, "Own the release"))["checked"] = true })
		deliver(5, "Ship Friday, again", [2]string{"Take charge of the release", "s0002"}, notesTask)
		if siblings(5) != 1 || minutesNote(5) != id {
			t.Fatalf("expected an in-place rewrite, found %d notes", siblings(5))
		}
		_, _, doc := readDoc(id)
		if a := attrsOf(itemOf(taskItems(doc), "Take charge of the release")); a["checked"] != true {
			t.Fatalf("%+v", a)
		}
	})
	t.Run("legacy meeting without fingerprint", func(t *testing.T) {
		deliver(6, "Ship Friday", release, notesTask)
		id := minutesNote(6)
		if _, err := pool.Exec(ctx, `UPDATE public.mindmax_meetings SET minutes_note_fingerprint=NULL WHERE id=$1`, fmt.Sprintf("5555555%d-5555-4555-8555-555555555555", 6)); err != nil {
			t.Fatal(err)
		}
		edit(id, func(items []map[string]any) { attrsOf(itemOf(items, "Own the release"))["checked"] = true })
		deliver(6, "Ship Friday, again", release, notesTask)
		if minutesNote(6) == id || siblings(6) != 2 {
			t.Fatalf("without a fingerprint the revision rule applies: %d notes", siblings(6))
		}
	})
	t.Run("a concurrent edit is not lost", func(t *testing.T) {
		deliver(7, "Ship Friday", release, notesTask)
		id := minutesNote(7)
		edit(id, func(items []map[string]any) { attrsOf(itemOf(items, "Own the release"))["checked"] = true })
		// The row lock is taken by the regeneration; an edit that lands after it reads the new revision.
		deliver(7, "Ship Friday, again", release, notesTask)
		_, rev, _ := readDoc(id)
		var stored int64
		if err := pool.QueryRow(ctx, `SELECT minutes_note_revision FROM public.mindmax_meetings WHERE id=$1`, fmt.Sprintf("5555555%d-5555-4555-8555-555555555555", 7)).Scan(&stored); err != nil || stored != rev {
			t.Fatalf("the recorded revision must follow the in-place replace: %d vs %d (%v)", stored, rev, err)
		}
	})
}
