package meetings

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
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

// Runs only with MINDMAX_MEETINGS_TEST_DATABASE_URL pointing at an empty,
// disposable PostgreSQL database. The provider and audio decoder are fakes.
func TestMeetingsIntegration(t *testing.T) {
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
	tokens := []string{strings.Repeat("a", 43), strings.Repeat("b", 43)}
	for i, token := range tokens {
		u, ws := fmt.Sprintf("user%d", i), fmt.Sprintf("workspace%d", i)
		for _, q := range []string{
			fmt.Sprintf(`INSERT INTO public.mindmax_users(id,name,email,password_salt,password_hash) VALUES('%s','%s','%s@example.invalid','x','x')`, u, u, u),
			fmt.Sprintf(`INSERT INTO public.mindmax_workspaces(id,name) VALUES('%s','%s')`, ws, ws),
			fmt.Sprintf(`INSERT INTO public.mindmax_memberships VALUES('%s','%s','owner')`, u, ws),
		} {
			if _, err = pool.Exec(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
		sum := sha256.Sum256([]byte(token))
		if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_sessions VALUES($1,$2,$3,CURRENT_TIMESTAMP+INTERVAL '1 day')`, sum[:], u, ws); err != nil {
			t.Fatal(err)
		}
	}
	noteA, noteB := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	for i, n := range []string{noteA, noteB} {
		body := `{"type":"doc","content":[{"type":"paragraph","attrs":{"id":"cccccccc-cccc-4ccc-8ccc-cccccccccccc"}}]}`
		if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_notes(id,owner_id,workspace_id,title,schema_version,content,revision,latest_mutation_id,latest_payload_hash) VALUES($1,$2,$3,'Host note',1,$4,1,$5,$6)`,
			n, fmt.Sprintf("user%d", i), fmt.Sprintf("workspace%d", i), body, "dddddddd-dddd-4ddd-8ddd-dddddddddddd", make([]byte, 32)); err != nil {
			t.Fatal(err)
		}
	}
	// P7.3: the host note is in a project; minutes notes (first, regenerated) follow it.
	projectA := "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee"
	if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_projects(id,owner_id,workspace_id,name) VALUES($1,'user0','workspace0','Launch')`, projectA); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE public.mindmax_notes SET project_id=$1 WHERE id=$2`, projectA, noteA); err != nil {
		t.Fatal(err)
	}
	projectOf := func(noteID string) string {
		t.Helper()
		var project *string
		if err := pool.QueryRow(ctx, `SELECT project_id::text FROM public.mindmax_notes WHERE id=$1`, noteID).Scan(&project); err != nil || project == nil {
			return ""
		}
		return *project
	}

	// Budgets: reservations are atomic per workspace, month and capability; over budget sends nothing.
	{
		ten := int64(10)
		now := time.Date(2026, 11, 30, 23, 0, 0, 0, time.UTC)
		m := dbMeter{pool: pool, workspace: "workspace0", budgets: map[string]*int64{"audio": &ten}, now: func() time.Time { return now }}
		if err := m.Reserve(ctx, "audio", 6); err != nil {
			t.Fatal(err)
		}
		if err := m.Reserve(ctx, "audio", 5); err == nil || err.(*jobError).code != "budget_exceeded" {
			t.Fatalf("over budget must be refused: %v", err)
		}
		if err := m.Reserve(ctx, "audio", 4); err != nil {
			t.Fatalf("exactly at the budget is allowed: %v", err)
		}
		if err := m.Reserve(ctx, "audio", 11); err == nil {
			t.Fatal("a single request larger than the budget must be refused")
		}
		if err := m.Reserve(ctx, "text", 1000); err != nil {
			t.Fatalf("no budget means no limit: %v", err)
		}
		other := dbMeter{pool: pool, workspace: "workspace1", budgets: map[string]*int64{"audio": &ten}, now: func() time.Time { return now }}
		if err := other.Reserve(ctx, "audio", 10); err != nil {
			t.Fatalf("budgets are per workspace: %v", err)
		}
		next := dbMeter{pool: pool, workspace: "workspace0", budgets: map[string]*int64{"audio": &ten}, now: func() time.Time { return now.Add(2 * time.Hour) }}
		if err := next.Reserve(ctx, "audio", 10); err != nil {
			t.Fatalf("a new month starts a new budget: %v", err)
		}
		var units int64
		var requests int
		_ = pool.QueryRow(ctx, `SELECT units,requests FROM public.mindmax_ai_usage WHERE workspace_id='workspace0' AND capability='audio' AND month='2026-11-01'`).Scan(&units, &requests)
		if units != 10 || requests != 2 {
			t.Fatalf("refused reservations must not count: %d units, %d requests", units, requests)
		}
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
	audio := &fakeAudio{seconds: 20}
	h := New(pool, files, sealer, audio)
	h.pipe.retryDelay = 0
	routes := h.Routes(auth.RequireSession, auth.RequireFileSession)
	router := newFakeRouter(t, []string{"We ship on Friday. Asha owns the release."})
	router.chat = `{"summary":[{"text":"Ship Friday","evidence":["s0001"]}],"actionItems":[{"task":"Own the release","owner":"Asha","deadline":null,"evidence":["s0002"]}],"conclusions":[{"kind":"decision","text":"Ship on Friday","evidence":["s0001"]}]}`

	do := func(method, path, contentType string, body []byte, account int) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:9766/api/v1/meetings"+path, bytes.NewReader(body))
		r.Header.Set("Origin", "http://127.0.0.1:9766")
		r.Header.Set("Content-Type", contentType)
		if account >= 0 {
			r.AddCookie(&http.Cookie{Name: "mindmax_session", Value: tokens[account]})
		}
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, r)
		return w
	}
	js := func(method, path, body string, account int) *httptest.ResponseRecorder {
		return do(method, path, "application/json", []byte(body), account)
	}
	expect := func(w *httptest.ResponseRecorder, status int) {
		t.Helper()
		if w.Code != status {
			t.Fatalf("status %d want %d: %s", w.Code, status, w.Body.String())
		}
	}
	type envelope struct {
		Meeting MeetingView `json:"meeting"`
		Code    string      `json:"code"`
		Waiting []string    `json:"waiting"`
		Missing []any       `json:"missing"`
	}
	decodeMeeting := func(w *httptest.ResponseRecorder) MeetingView {
		t.Helper()
		var e envelope
		if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		return e.Meeting
	}
	settings := func(account int, body string) *httptest.ResponseRecorder {
		return js("PUT", "/settings", body, account)
	}

	// Authentication and defaults.
	expect(js("GET", "/settings", "", -1), 401)
	def := js("GET", "/settings", "", 0)
	expect(def, 200)
	if !strings.Contains(def.Body.String(), `"consentAudio":false`) || !strings.Contains(def.Body.String(), `"consentText":false`) || !strings.Contains(def.Body.String(), `"transcriptionModel":"openai/gpt-transcribe"`) || strings.Contains(def.Body.String(), "transcriptionModelRetires") || !strings.Contains(def.Body.String(), `"keyConfigured":false`) {
		t.Fatalf("defaults: %s", def.Body.String())
	}

	// Settings validation, key encryption and non-disclosure.
	base := `"baseUrl":"` + router.URL + `/v1","transcriptionModel":"openai/gpt-4o-transcribe","summaryModel":"openai/gpt-5.1","language":"auto"`
	expect(settings(0, `{"baseUrl":"http://example.com/v1","transcriptionModel":"m","language":"auto"}`), 400)
	expect(settings(0, `{`+strings.Replace(base, `"summaryModel":"openai/gpt-5.1"`, `"summaryModel":"fastrouter/auto"`, 1)+`}`), 400)
	expect(settings(0, `{`+base+`,"apiKey":"short"}`), 400)
	expect(settings(0, `{`+base+`,"surprise":1}`), 400)
	saved := settings(0, `{`+base+`,"apiKey":"sk-test-key"}`)
	expect(saved, 200)
	if strings.Contains(saved.Body.String(), "sk-test-key") || !strings.Contains(saved.Body.String(), `"keyConfigured":true`) {
		t.Fatalf("key leaked or missing: %s", saved.Body.String())
	}
	if again := js("GET", "/settings", "", 0); strings.Contains(again.Body.String(), "sk-test-key") {
		t.Fatal("GET returned the key")
	}
	var stored []byte
	if err = pool.QueryRow(ctx, `SELECT api_key_ciphertext FROM public.mindmax_meeting_settings WHERE workspace_id='workspace0'`).Scan(&stored); err != nil || len(stored) == 0 || bytes.Contains(stored, []byte("sk-test-key")) {
		t.Fatalf("key not encrypted at rest: %v", err)
	}
	// Omitting apiKey keeps it; another workspace has its own defaults.
	expect(settings(0, `{`+base+`,"consentAudio":false}`), 200)
	if !strings.Contains(js("GET", "/settings", "", 0).Body.String(), `"keyConfigured":true`) || !strings.Contains(js("GET", "/settings", "", 1).Body.String(), `"keyConfigured":false`) {
		t.Fatal("key is not kept or not scoped per workspace")
	}

	// Meeting creation and scoping.
	id := "11111111-1111-4111-8111-111111111111"
	expect(js("POST", "", `{"id":"nope","title":"x","source":"recording","noteId":"`+noteA+`"}`, 0), 400)
	expect(js("POST", "", `{"id":"`+id+`","title":"Weekly product discussion","source":"recording","noteId":"`+noteA+`","timezone":"Asia/Kolkata"}`, 0), 201)
	expect(js("POST", "", `{"id":"33333333-3333-4333-8333-333333333333","title":"x","source":"recording"}`, 0), 400)                      // no note
	expect(js("POST", "", `{"id":"33333333-3333-4333-8333-333333333333","title":"x","source":"recording","noteId":"`+noteB+`"}`, 0), 404) // another account's note
	expect(js("POST", "", `{"id":"33333333-3333-4333-8333-333333333333","title":"x","source":"recording","noteId":"`+noteA+`","timezone":"Mars/Base"}`, 0), 400)
	expect(js("POST", "", `{"id":"`+id+`","title":"Weekly product discussion","source":"recording","noteId":"`+noteA+`","timezone":"Asia/Kolkata"}`, 0), 200)
	expect(js("POST", "", `{"id":"`+id+`","title":"Other","source":"recording","noteId":"`+noteA+`"}`, 0), 409)
	expect(js("POST", "", `{"id":"`+id+`","title":"Weekly product discussion","source":"recording","noteId":"`+noteB+`"}`, 1), 409)
	expect(js("GET", "/"+id, "", 1), 404)
	expect(js("GET", "/"+id+"/chunks", "", 1), 404)
	expect(do("PUT", "/"+id+"/chunks/0/0", "application/octet-stream", []byte("OggS1"), 1), 404)
	expect(js("POST", "/"+id+"/finalize", `{"parts":[{"part":0,"chunks":1}]}`, 1), 404)
	expect(js("POST", "/"+id+"/process", `{}`, 1), 404)
	// Recent meetings (Home): own meetings only, newest first, none whose note is in Trash.
	recentList := func(account int, query string) []MeetingView {
		t.Helper()
		w := js("GET", query, "", account)
		expect(w, 200)
		var body struct {
			Meetings []MeetingView `json:"meetings"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.Meetings
	}
	if list := recentList(0, ""); len(list) != 1 || list[0].ID != id || list[0].Status != "recording" {
		t.Fatalf("recent meetings: %+v", list)
	}
	if list := recentList(1, ""); len(list) != 0 {
		t.Fatalf("another account's meetings leaked: %+v", list)
	}
	expect(js("GET", "?limit=0", "", 0), 400)
	expect(js("GET", "?limit=21", "", 0), 400)
	expect(js("GET", "", "", -1), 401)
	if _, err = pool.Exec(ctx, `UPDATE public.mindmax_notes SET deleted_at=CURRENT_TIMESTAMP WHERE id=$1`, noteA); err != nil {
		t.Fatal(err)
	}
	if list := recentList(0, "?limit=5"); len(list) != 0 {
		t.Fatalf("a meeting in a trashed note is listed: %+v", list)
	}
	if _, err = pool.Exec(ctx, `UPDATE public.mindmax_notes SET deleted_at=NULL WHERE id=$1`, noteA); err != nil {
		t.Fatal(err)
	}

	// Chunk upload: checksums, replay, conflict, resume, limits.
	chunk0, chunk1 := []byte("OggS-first-chunk"), []byte("-second-chunk")
	sum := sha256.Sum256(chunk0)
	put := func(index int, data []byte, sha string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("PUT", fmt.Sprintf("http://127.0.0.1:9766/api/v1/meetings/%s/chunks/0/%d", id, index), bytes.NewReader(data))
		r.Header.Set("Origin", "http://127.0.0.1:9766")
		r.Header.Set("Content-Type", "application/octet-stream")
		if sha != "" {
			r.Header.Set("X-Chunk-SHA256", sha)
		}
		r.AddCookie(&http.Cookie{Name: "mindmax_session", Value: tokens[0]})
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, r)
		return w
	}
	expect(put(0, chunk0, strings.Repeat("0", 64)), 422)
	expect(put(0, chunk0, hex.EncodeToString(sum[:])), 200)
	expect(put(0, chunk0, ""), 200)
	expect(put(0, []byte("OggS-different"), ""), 409)
	expect(put(1, nil, ""), 400)
	expect(put(1, make([]byte, MaxChunkBytes+1), ""), 413)
	listed := js("GET", "/"+id+"/chunks", "", 0)
	expect(listed, 200)
	if !strings.Contains(listed.Body.String(), `"index":0`) || strings.Contains(listed.Body.String(), `"index":1`) {
		t.Fatalf("resume list: %s", listed.Body.String())
	}
	// Finalizing early names what is missing, and process is refused before it.
	missing := js("POST", "/"+id+"/finalize", `{"parts":[{"part":0,"chunks":2}]}`, 0)
	expect(missing, 409)
	if !strings.Contains(missing.Body.String(), `"chunks_missing"`) || !strings.Contains(missing.Body.String(), `"index":1`) {
		t.Fatal(missing.Body.String())
	}
	expect(js("POST", "/"+id+"/process", `{}`, 0), 409)
	expect(put(1, chunk1, ""), 200)
	expect(js("POST", "/"+id+"/finalize", `{"parts":[{"part":0,"chunks":1}]}`, 0), 409) // an extra chunk exists
	done := js("POST", "/"+id+"/finalize", `{"parts":[{"part":0,"chunks":2}]}`, 0)
	expect(done, 200)
	m := decodeMeeting(done)
	if m.Status != "audio_saved" || !m.AudioReady || m.AudioBytes != int64(len(chunk0)+len(chunk1)) {
		t.Fatalf("%+v", m)
	}
	expect(js("POST", "/"+id+"/finalize", `{"parts":[{"part":0,"chunks":2}]}`, 0), 200) // idempotent
	expect(put(2, []byte("late"), ""), 409)
	if len(router.requests) != 0 {
		t.Fatal("nothing may reach the provider before consent")
	}

	// Without permission nothing is sent, and the response says why.
	blocked := js("POST", "/"+id+"/process", `{}`, 0)
	expect(blocked, 409)
	if !strings.Contains(blocked.Body.String(), `"audio_consent"`) {
		t.Fatal(blocked.Body.String())
	}
	if h.runOne(ctx) {
		t.Fatal("no job should exist")
	}

	// A consent turned off after queueing stops the job before anything is sent.
	expect(settings(0, `{`+base+`,"consentAudio":true}`), 200)
	expect(js("POST", "/"+id+"/process", `{}`, 0), 202)
	expect(settings(0, `{`+base+`,"consentAudio":false}`), 200)
	h.runOne(ctx)
	stopped := decodeMeeting(js("GET", "/"+id, "", 0))
	if stopped.Status != "failed" || stopped.Job == nil || stopped.Job.ErrorCode != "consent_required" || len(router.requests) != 0 {
		t.Fatalf("%+v", stopped)
	}

	// Audio consent only: the transcript is made, minutes wait for text permission.
	expect(settings(0, `{`+base+`,"consentAudio":true}`), 200)
	queued := js("POST", "/"+id+"/process", `{}`, 0)
	expect(queued, 202)
	if s := decodeMeeting(queued).Status; s != "queued" {
		t.Fatalf("status %s", s)
	}
	expect(js("POST", "/"+id+"/process", `{}`, 0), 202) // idempotent while a job is active
	h.runOne(ctx)
	if h.runOne(ctx) {
		t.Fatal("minutes must not run without text permission")
	}
	m = decodeMeeting(js("GET", "/"+id, "", 0))
	if m.Status != "transcript_ready" || m.Transcript == nil || m.Transcript.Timing != "estimated" || len(m.Transcript.Segments) != 2 || m.Minutes != nil {
		t.Fatalf("%+v", m)
	}
	if len(m.Waiting) != 1 || m.Waiting[0] != "text_consent" {
		t.Fatalf("waiting: %v", m.Waiting)
	}
	if req := router.requests[0]; req.auth != "Bearer sk-test-key" || req.path != "/v1/audio/transcriptions" {
		t.Fatalf("%+v", req)
	}
	expect(js("POST", "/"+id+"/process", `{}`, 0), 409)
	waiting := js("POST", "/"+id+"/minutes", `{"language":"en"}`, 0)
	expect(waiting, 409)
	if !strings.Contains(waiting.Body.String(), `"text_consent"`) {
		t.Fatal(waiting.Body.String())
	}

	// Text permission: minutes with evidence.
	expect(settings(0, `{`+base+`,"consentAudio":true,"consentText":true}`), 200)
	expect(js("POST", "/"+id+"/minutes", `{"language":"fr"}`, 0), 400)
	expect(js("POST", "/"+id+"/minutes", `{"language":"hi"}`, 0), 202)
	h.runOne(ctx)
	m = decodeMeeting(js("GET", "/"+id, "", 0))
	if m.Status != "ready" || m.Minutes == nil || m.Minutes.Language != "hi" || m.Minutes.Provider != "fastrouter:openai/gpt-5.1" || len(m.Minutes.ActionItems) != 1 || m.Minutes.ActionItems[0].Evidence[0] != "s0002" {
		t.Fatalf("%+v", m)
	}

	// Invented evidence is rejected, never stored; the earlier minutes and transcript stay.
	router.chat = `{"summary":[{"text":"Made up","evidence":["s0099"]}],"actionItems":[],"conclusions":[]}`
	expect(js("POST", "/"+id+"/minutes", `{"language":"en"}`, 0), 202)
	h.runOne(ctx)
	m = decodeMeeting(js("GET", "/"+id, "", 0))
	if m.Status != "failed" || m.Job.ErrorCode != "bad_output" || m.Transcript == nil || m.Minutes == nil || m.Minutes.Language != "hi" {
		t.Fatalf("%+v", m)
	}
	router.chat = `{"summary":[{"text":"Ship Friday","evidence":["s0001"]}],"actionItems":[],"conclusions":[]}`
	expect(js("POST", "/"+id+"/minutes", `{"language":"en"}`, 0), 202)
	h.runOne(ctx)
	if m = decodeMeeting(js("GET", "/"+id, "", 0)); m.Status != "ready" || m.Minutes.Language != "en" || m.Job != nil {
		t.Fatalf("%+v", m)
	}

	// The minutes are an ordinary child note of the note holding the block.
	m = decodeMeeting(js("GET", "/"+id, "", 0))
	if m.MinutesNoteID == nil || m.NoteID == nil || *m.NoteID != noteA {
		t.Fatalf("%+v", m)
	}
	type noteRow struct {
		Parent         *string
		Title, Content string
		Revision       int64
		Schema         int
		Deleted        bool
	}
	readNote := func(noteID string) noteRow {
		t.Helper()
		var n noteRow
		if err := pool.QueryRow(ctx, `SELECT parent_id::text,title,content::text,revision,schema_version,deleted_at IS NOT NULL FROM public.mindmax_notes WHERE id=$1`, noteID).Scan(&n.Parent, &n.Title, &n.Content, &n.Revision, &n.Schema, &n.Deleted); err != nil {
			t.Fatal(err)
		}
		return n
	}
	first := readNote(*m.MinutesNoteID)
	if first.Parent == nil || *first.Parent != noteA || first.Schema != 4 || first.Title != "Weekly product discussion — minutes" {
		t.Fatalf("%+v", first)
	}
	if projectOf(*m.MinutesNoteID) != projectA {
		t.Fatal("the minutes note must be in its meeting note's project")
	}
	if err := notes.ValidateContent(first.Title, first.Schema, json.RawMessage(first.Content)); err != nil {
		t.Fatalf("the generated note must pass the note validator: %v", err)
	}
	for _, want := range []string{`"Summary"`, `"Action items"`, `"Conclusions"`, `"Transcript · `, `"type": "toggle"`, `"Source"`, "~00:00", "Times are estimated", "Output language English", "Spoken language auto", "We ship on Friday."} {
		if !strings.Contains(first.Content, want) {
			t.Errorf("minutes note lacks %s", want)
		}
	}
	if strings.Contains(first.Content, `"s0001"`) {
		t.Error("segment IDs must stay on the meeting record, not in the note")
	}
	// An unedited note is rewritten in place on regeneration.
	router.chat = `{"summary":[{"text":"Ship Friday, again","evidence":["s0001"]}],"actionItems":[],"conclusions":[]}`
	expect(js("POST", "/"+id+"/minutes", `{"language":"hi"}`, 0), 202)
	h.runOne(ctx)
	m = decodeMeeting(js("GET", "/"+id, "", 0))
	again := readNote(*m.MinutesNoteID)
	if first2 := *m.MinutesNoteID; first2 == "" || again.Revision != first.Revision+1 || !strings.Contains(again.Content, "Ship Friday, again") || !strings.Contains(again.Content, "None found.") {
		t.Fatalf("expected an in-place rewrite: %+v", again)
	}
	var versions int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_note_versions WHERE note_id=$1`, *m.MinutesNoteID).Scan(&versions); err != nil || int64(versions) != first.Revision {
		t.Fatalf("the replaced version must be kept in history: %d %v", versions, err)
	}
	// Once the person edits it, regeneration never overwrites: a sibling is created.
	editedID := *m.MinutesNoteID
	if _, err = pool.Exec(ctx, `UPDATE public.mindmax_notes SET revision=revision+1,title='My edited minutes' WHERE id=$1`, editedID); err != nil {
		t.Fatal(err)
	}
	router.chat = `{"summary":[{"text":"Third version","evidence":["s0001"]}],"actionItems":[],"conclusions":[]}`
	expect(js("POST", "/"+id+"/minutes", `{"language":"en"}`, 0), 202)
	h.runOne(ctx)
	m = decodeMeeting(js("GET", "/"+id, "", 0))
	sibling := readNote(*m.MinutesNoteID)
	if *m.MinutesNoteID == editedID || sibling.Parent == nil || *sibling.Parent != noteA || !strings.Contains(sibling.Title, "— minutes (regenerated ") || !strings.Contains(sibling.Content, "Third version") {
		t.Fatalf("expected a regenerated sibling: %+v", sibling)
	}
	if projectOf(*m.MinutesNoteID) != projectA {
		t.Fatal("regenerated minutes must stay in the project")
	}
	if kept := readNote(editedID); kept.Title != "My edited minutes" || strings.Contains(kept.Content, "Third version") {
		t.Fatalf("the edited note must be untouched: %+v", kept)
	}
	// The note shows up in the sync feed like any other write.
	var changes int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_sync_changes WHERE note_id=$1`, editedID).Scan(&changes); err != nil || changes == 0 {
		t.Fatalf("minutes note missing from the sync feed: %d %v", changes, err)
	}

	// Results delivered by the Mac app: same validation, idempotent, no audio held.
	nat := "44444444-4444-4444-8444-444444444444"
	expect(js("POST", "", `{"id":"`+nat+`","title":"","source":"native","noteId":"`+noteA+`"}`, 0), 201)
	good := `{"transcript":{"provider":"apple-speechtranscriber-ondevice","locale":"en-IN","timing":"exact","segments":[{"id":"s0001","start":0,"end":3.2,"text":"Ship on Friday.","language":null},{"id":"s0002","start":3.2,"end":6,"text":"Asha owns it."}]},"minutes":{"provider":"apple-systemlanguagemodel","outputLanguage":"English","summary":[{"text":"Ship Friday","evidence":["s0001"]}],"actionItems":[{"task":"Own it","owner":"Asha","deadline":null,"evidence":["s0002"]}],"conclusions":[{"kind":"decision","text":"Ship","evidence":["s0001"]}]}}`
	for name, body := range map[string]string{
		"unknown evidence": strings.Replace(good, `"evidence":["s0002"]`, `"evidence":["s0009"]`, 1),
		"bad provider":     strings.Replace(good, `apple-speechtranscriber-ondevice`, `evil`, 1),
		"duplicate ids":    strings.Replace(good, `"id":"s0002"`, `"id":"s0001"`, 1),
		"time reversed":    strings.Replace(good, `"start":3.2,"end":6`, `"start":9,"end":6`, 1),
		"bad language":     strings.Replace(good, `"English"`, `"Klingon"`, 1),
		"no segments":      `{"transcript":{"provider":"apple-x","locale":"en","timing":"exact","segments":[]}}`,
		"bad timing":       strings.Replace(good, `"exact"`, `"approximate"`, 1),
	} {
		if w := js("POST", "/"+nat+"/results", body, 0); w.Code != 422 {
			t.Errorf("%s: status %d %s", name, w.Code, w.Body.String())
		}
	}
	expect(js("POST", "/"+nat+"/results", good, 1), 404)
	expect(js("POST", "/"+id+"/results", good, 0), 409) // a web recording does not take delivered results
	first3 := js("POST", "/"+nat+"/results", good, 0)
	expect(first3, 200)
	nm := decodeMeeting(first3)
	if nm.Status != "ready" || nm.MinutesNoteID == nil || nm.AudioReady || nm.Transcript.Timing != "exact" {
		t.Fatalf("%+v", nm)
	}
	natNote := readNote(*nm.MinutesNoteID)
	if natNote.Schema != 4 || !strings.HasPrefix(natNote.Title, "Meeting ") || strings.Contains(natNote.Content, "~0") || strings.Contains(natNote.Content, "Times are estimated") {
		t.Fatalf("exact timing must not be marked estimated: %+v", natNote)
	}
	again2 := js("POST", "/"+nat+"/results", good, 0)
	expect(again2, 200)
	if decodeMeeting(again2).MinutesNoteID == nil || *decodeMeeting(again2).MinutesNoteID != *nm.MinutesNoteID || readNote(*nm.MinutesNoteID).Revision != natNote.Revision {
		t.Fatal("the same results must change nothing")
	}
	var kids int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_notes WHERE parent_id=$1 AND title LIKE 'Meeting %'`, noteA).Scan(&kids); err != nil || kids != 1 {
		t.Fatalf("one minutes note expected: %d %v", kids, err)
	}
	if h.runOne(ctx) {
		t.Fatal("delivered results need no job")
	}

	// The Mac's direct provider path reserves audio and text together, before the Mac sends anything.
	thisMonth := func(capability string) (units int64) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT coalesce(sum(units),0) FROM public.mindmax_ai_usage WHERE workspace_id='workspace0' AND capability=$1 AND month=(date_trunc('month', now() AT TIME ZONE 'UTC'))::date`, capability).Scan(&units); err != nil {
			t.Fatal(err)
		}
		return
	}
	if _, err = pool.Exec(ctx, `UPDATE public.mindmax_meeting_settings SET budget_audio_minutes=NULL, budget_text_requests=NULL WHERE workspace_id='workspace0'`); err != nil {
		t.Fatal(err)
	}
	audio0, text0 := thisMonth("audio"), thisMonth("text")
	expect(js("POST", "/"+nat+"/reserve", `{"audioSeconds":90,"textRequests":1}`, 0), 204)
	if thisMonth("audio") != audio0+90 || thisMonth("text") != text0+1 {
		t.Fatal("a native reservation must count audio seconds and one text request")
	}
	for _, body := range []string{`{"audioSeconds":-1,"textRequests":1}`, `{"audioSeconds":10,"textRequests":2}`, `{"audioSeconds":99999,"textRequests":0}`, `{"audioSeconds":1,"extra":1}`} {
		expect(js("POST", "/"+nat+"/reserve", body, 0), 400)
	}
	expect(js("POST", "/"+id+"/reserve", `{"audioSeconds":1,"textRequests":0}`, 0), 409)  // not a Mac recording
	expect(js("POST", "/"+nat+"/reserve", `{"audioSeconds":1,"textRequests":0}`, 1), 404) // another account
	if _, err = pool.Exec(ctx, `UPDATE public.mindmax_meeting_settings SET budget_text_requests=$1 WHERE workspace_id='workspace0'`, text0+1); err != nil {
		t.Fatal(err)
	}
	over := js("POST", "/"+nat+"/reserve", `{"audioSeconds":30,"textRequests":1}`, 0)
	expect(over, 409)
	if !strings.Contains(over.Body.String(), "budget_exceeded") || !strings.Contains(over.Body.String(), "stays on this Mac") {
		t.Fatalf("over budget: %s", over.Body.String())
	}
	if thisMonth("audio") != audio0+90 || thisMonth("text") != text0+1 {
		t.Fatal("a refused native reservation must reserve nothing, audio included")
	}
	expect(js("POST", "/"+nat+"/reserve", `{"audioSeconds":0,"textRequests":0}`, 0), 204) // nothing left to send
	if _, err = pool.Exec(ctx, `UPDATE public.mindmax_meeting_settings SET budget_text_requests=NULL WHERE workspace_id='workspace0'`); err != nil {
		t.Fatal(err)
	}

	// Unsupported audio is refused at finalize and stays unprocessed.
	bad := "22222222-2222-4222-8222-222222222222"
	expect(js("POST", "", `{"id":"`+bad+`","title":"Playlist","source":"upload","noteId":"`+noteA+`"}`, 0), 201)
	r := httptest.NewRequest("PUT", "http://127.0.0.1:9766/api/v1/meetings/"+bad+"/chunks/0/0", strings.NewReader("#EXTM3U\nfile:///etc/passwd"))
	r.Header.Set("Origin", "http://127.0.0.1:9766")
	r.Header.Set("Content-Type", "application/octet-stream")
	r.AddCookie(&http.Cookie{Name: "mindmax_session", Value: tokens[0]})
	w := httptest.NewRecorder()
	routes.ServeHTTP(w, r)
	expect(w, 200)
	expect(js("POST", "/"+bad+"/finalize", `{"parts":[{"part":0,"chunks":1}]}`, 0), 422)

	// Interrupted jobs are reclaimed after their lease, then fail after three attempts.
	if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_meeting_jobs(id,meeting_id,kind,state,attempts,lease_until) VALUES($1,$2,'minutes','running',3,CURRENT_TIMESTAMP-INTERVAL '1 minute')`, newUUID(), id); err != nil {
		t.Fatal(err)
	}
	h.runOne(ctx)
	var code string
	if err = pool.QueryRow(ctx, `SELECT error_code FROM public.mindmax_meeting_jobs WHERE state='failed' AND attempts=3`).Scan(&code); err != nil || code != "interrupted" {
		t.Fatalf("%q %v", code, err)
	}

	// ---- Lifecycle (P4.8): audio retention, keep, delete audio, delete meeting, orphan files. ----
	audioFiles := func(meeting string) int {
		t.Helper()
		entries, err := os.ReadDir(files.dir)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "c-"+meeting+"-") {
				n++
			}
		}
		return n
	}
	// A transcribed upload with one chunk on disk, transcribed `ago` before now.
	mk := func(ago time.Duration) string {
		t.Helper()
		mid := newUUID()
		if _, err := pool.Exec(ctx, `INSERT INTO public.mindmax_meetings(id,owner_id,workspace_id,title,source,note_id,parts,audio_bytes,transcript,transcribed_at)
			VALUES($1,'user0','workspace0','Kept?','upload',$2,'[{"part":0,"chunks":1,"format":"webm"}]',4,'{"segments":[]}',CURRENT_TIMESTAMP-$3::interval)`, mid, noteA, ago.String()); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO public.mindmax_meeting_chunks VALUES($1,0,0,4,$2)`, mid, make([]byte, 32)); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(files.dir+"/"+chunkName(mid, 0, 0), []byte("abcd"), 0o600); err != nil {
			t.Fatal(err)
		}
		return mid
	}
	expire := func(at time.Time) int {
		t.Helper()
		n, err := h.ExpireAudio(ctx, at)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	now := time.Now()

	// The default is 30 days and is kept when an older client saves settings without the field.
	if got := js("GET", "/settings", "", 0); !strings.Contains(got.Body.String(), `"audioRetentionDays":30`) {
		t.Fatalf("default retention: %s", got.Body.String())
	}
	// The processed web meeting shows when its audio goes, then loses only its audio when that time passes.
	before := decodeMeeting(js("GET", "/"+id, "", 0))
	if before.AudioExpiresAt == nil || before.AudioExpiresAt.Sub(now) < 29*24*time.Hour || before.AudioExpiresAt.Sub(now) > 31*24*time.Hour || audioFiles(id) == 0 {
		t.Fatalf("expiry date and files: %+v, %d files", before.AudioExpiresAt, audioFiles(id))
	}
	if expire(now) != 0 || audioFiles(id) == 0 {
		t.Fatal("audio must stay until its retention ends")
	}
	if expire(now.Add(31*24*time.Hour)) < 1 || audioFiles(id) != 0 {
		t.Fatal("audio past its retention must be deleted")
	}
	after := decodeMeeting(js("GET", "/"+id, "", 0))
	if after.AudioDeletedAt == nil || after.AudioExpiresAt != nil || after.Transcript == nil || after.Minutes == nil || after.AudioBytes != 0 {
		t.Fatalf("only the audio goes: %+v", after)
	}
	var chunkRows int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_meeting_chunks WHERE meeting_id=$1`, id).Scan(&chunkRows); err != nil || chunkRows != 0 {
		t.Fatalf("chunk rows left: %d %v", chunkRows, err)
	}
	if w := js("POST", "/"+id+"/process", "{}", 0); w.Code != 409 || !strings.Contains(w.Body.String(), "audio_deleted") {
		t.Fatalf("transcribing deleted audio: %d %s", w.Code, w.Body.String())
	}

	// Keep audio overrides retention; turning it off lets the next run delete the audio.
	kept := mk(40 * 24 * time.Hour)
	expect(js("PUT", "/"+kept+"/keep-audio", `{"keepAudio":true}`, 0), 200)
	expect(js("PUT", "/"+kept+"/keep-audio", `{"keepAudio":true}`, 1), 404)
	if expire(now) != 0 || audioFiles(kept) != 1 {
		t.Fatal("a meeting marked to keep its audio must keep it")
	}
	expect(js("PUT", "/"+kept+"/keep-audio", `{"keepAudio":false}`, 0), 200)
	if expire(now) != 1 || audioFiles(kept) != 0 {
		t.Fatal("unkept audio past retention must go")
	}

	// A failed latest transcription, or a job in progress, protects the only audio.
	failedT := mk(40 * 24 * time.Hour)
	if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_meeting_jobs(id,meeting_id,kind,state) VALUES($1,$2,'transcribe','failed')`, newUUID(), failedT); err != nil {
		t.Fatal(err)
	}
	busy := mk(40 * 24 * time.Hour)
	if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_meeting_jobs(id,meeting_id,kind,state) VALUES($1,$2,'minutes','queued')`, newUUID(), busy); err != nil {
		t.Fatal(err)
	}
	if expire(now) != 0 || audioFiles(failedT) != 1 || audioFiles(busy) != 1 {
		t.Fatal("audio needed for a retry or a running job must stay")
	}
	if w := js("POST", "/"+busy+"/delete-audio", "", 0); w.Code != 409 {
		t.Fatalf("deleting audio during a job: %d", w.Code)
	}

	// Retention "until deleted" keeps everything; 0 days deletes as soon as a transcript exists.
	settingsBody := `{` + base + `,"consentAudio":true,"consentText":true,"audioRetentionDays":%s}`
	expect(settings(0, fmt.Sprintf(settingsBody, "null")), 200)
	forever := mk(4000 * 24 * time.Hour)
	if expire(now) != 0 || audioFiles(forever) != 1 || decodeMeeting(js("GET", "/"+forever, "", 0)).AudioExpiresAt != nil {
		t.Fatal("until deleted must keep audio and show no expiry")
	}
	expect(settings(0, fmt.Sprintf(settingsBody, "-1")), 400)
	expect(settings(0, fmt.Sprintf(settingsBody, "3651")), 400)
	expect(settings(0, fmt.Sprintf(settingsBody, "0")), 200)
	if expire(now) != 1 || audioFiles(forever) != 0 {
		t.Fatal("0 days must delete audio once transcribed")
	}
	if back := settings(0, fmt.Sprintf(settingsBody, "30")); back.Code != 200 || !strings.Contains(back.Body.String(), `"transcriptionModelRetires":"2027-02-26"`) {
		t.Fatalf("a retiring transcription model must be flagged: %d %s", back.Code, back.Body.String())
	}

	// Delete audio now: the person's own meeting only; native meetings have no server audio.
	manual := mk(time.Minute)
	expect(js("POST", "/"+manual+"/delete-audio", "", 1), 404)
	if m := decodeMeeting(js("POST", "/"+manual+"/delete-audio", "", 0)); m.AudioDeletedAt == nil || audioFiles(manual) != 0 {
		t.Fatalf("delete audio now: %+v", m)
	}
	expect(js("POST", "/"+manual+"/delete-audio", "", 0), 200) // already deleted: unchanged
	expect(js("POST", "/"+nat+"/delete-audio", "", 0), 409)

	// Deleting a meeting removes it, its jobs and audio; its minutes note goes to the trash only when asked.
	gone := mk(time.Minute)
	expect(js("DELETE", "/"+gone, "", 0), 400) // the choice is required
	expect(js("DELETE", "/"+gone+"?minutes=keep", "", 1), 404)
	expect(js("DELETE", "/"+gone+"?minutes=keep", "", 0), 200)
	expect(js("GET", "/"+gone, "", 0), 404)
	if audioFiles(gone) != 0 {
		t.Fatal("a deleted meeting's audio must go")
	}
	natMinutes := *decodeMeeting(js("GET", "/"+nat, "", 0)).MinutesNoteID
	del := js("DELETE", "/"+nat+"?minutes=trash", "", 0)
	expect(del, 200)
	if !strings.Contains(del.Body.String(), `"minutesTrashed":true`) {
		t.Fatalf("minutes note not trashed: %s", del.Body.String())
	}
	var trashedAt *time.Time
	var parent *string
	if err = pool.QueryRow(ctx, `SELECT deleted_at,parent_id::text FROM public.mindmax_notes WHERE id=$1`, natMinutes).Scan(&trashedAt, &parent); err != nil || trashedAt == nil || parent != nil {
		t.Fatalf("minutes note must be in the trash: %v %v %v", trashedAt, parent, err)
	}
	expect(js("DELETE", "/"+busy+"?minutes=keep", "", 0), 200) // a queued job does not block deletion
	var jobsLeft int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_meeting_jobs WHERE meeting_id=$1`, busy).Scan(&jobsLeft); err != nil || jobsLeft != 0 {
		t.Fatalf("jobs of a deleted meeting: %d %v", jobsLeft, err)
	}

	// Orphaned files (a crash between commit and removal) go; recent and referenced files stay.
	orphan, fresh := newUUID(), newUUID()
	for _, f := range []string{chunkName(orphan, 0, 0), chunkName(orphan, 1, 3), chunkName(fresh, 0, 0), "c-not-a-chunk"} {
		if err := os.WriteFile(files.dir+"/"+f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := now.Add(-2 * time.Hour)
	_ = os.Chtimes(files.dir+"/"+chunkName(orphan, 0, 0), old, old)
	_ = os.Chtimes(files.dir+"/"+chunkName(orphan, 1, 3), old, old)
	_ = os.Chtimes(files.dir+"/"+chunkName(failedT, 0, 0), old, old)
	if n, err := h.SweepOrphanAudio(ctx, now.Add(-time.Hour)); err != nil || n != 2 || audioFiles(orphan) != 0 || audioFiles(fresh) != 1 || audioFiles(failedT) != 1 {
		t.Fatalf("orphan sweep: %d %v", n, err)
	}

	// ---- Speech provider (P4.3): Sarvam returns speaker turns with times. ----
	if got := js("GET", "/settings", "", 0).Body.String(); !strings.Contains(got, `"speechProvider":"fastrouter"`) || !strings.Contains(got, `"sarvamKeyConfigured":false`) || !strings.Contains(got, `"sarvamMode":"transcribe"`) {
		t.Fatalf("speech defaults: %s", got)
	}
	sarvamBody := `{` + base + `,"consentAudio":true,"consentText":true,"speechProvider":"sarvam"%s}`
	expect(settings(0, fmt.Sprintf(sarvamBody, `,"sarvamMode":"shout"`)), 400)
	expect(settings(0, fmt.Sprintf(sarvamBody, `,"speechProvider":"other"`)), 400)
	expect(settings(0, fmt.Sprintf(sarvamBody, `,"sarvamApiKey":"short"`)), 400)
	expect(settings(0, fmt.Sprintf(sarvamBody, ``)), 200)
	pendingT := newUUID()
	if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_meetings(id,owner_id,workspace_id,title,source,note_id,parts,audio_bytes) VALUES($1,'user0','workspace0','Standup','upload',$2,'[{"part":0,"chunks":1,"format":"webm"}]',4)`, pendingT, noteA); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_meeting_chunks VALUES($1,0,0,4,$2)`, pendingT, make([]byte, 32)); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(files.dir+"/"+chunkName(pendingT, 0, 0), []byte("abcd"), 0o600); err != nil {
		t.Fatal(err)
	}
	if m := decodeMeeting(js("GET", "/"+pendingT, "", 0)); len(m.Waiting) != 1 || m.Waiting[0] != "sarvam_key" {
		t.Fatalf("Sarvam without a key must wait for it: %+v", m.Waiting)
	}
	expect(js("POST", "/"+pendingT+"/process", "{}", 0), 409)
	expect(settings(0, fmt.Sprintf(sarvamBody, `,"sarvamMode":"codemix","sarvamApiKey":"`+sarvamKey+`"`)), 200)
	var sarvamStored, routerStored []byte
	if err = pool.QueryRow(ctx, `SELECT sarvam_key_ciphertext, api_key_ciphertext FROM public.mindmax_meeting_settings WHERE workspace_id='workspace0'`).Scan(&sarvamStored, &routerStored); err != nil || len(sarvamStored) == 0 || bytes.Contains(sarvamStored, []byte(sarvamKey)) || len(routerStored) == 0 {
		t.Fatalf("the Sarvam key is stored sealed and the FastRouter key is kept: %v", err)
	}
	if _, err = sealer.Open(sarvamStored, []byte("workspace0")); err == nil {
		t.Fatal("a Sarvam key must not open as the FastRouter key")
	}
	// An older client that omits the speech fields keeps them.
	expect(settings(0, `{`+base+`,"consentAudio":true,"consentText":true}`), 200)
	if got := js("GET", "/settings", "", 0).Body.String(); !strings.Contains(got, `"speechProvider":"sarvam"`) || !strings.Contains(got, `"sarvamKeyConfigured":true`) || !strings.Contains(got, `"speechHost":"api.sarvam.ai"`) {
		t.Fatalf("speech settings must survive an older client: %s", got)
	}
	sv := newFakeSarvam(t)
	h.sarvamBase, h.sarvamPoll = sv.URL, time.Millisecond
	expect(js("POST", "/"+pendingT+"/process", "{}", 0), 202)
	if !h.runOne(ctx) {
		t.Fatal("the transcription job must run")
	}
	viaSarvam := decodeMeeting(js("GET", "/"+pendingT, "", 0))
	if viaSarvam.Transcript == nil || viaSarvam.Transcript.Provider != "sarvam:saaras:v4:codemix" || viaSarvam.Transcript.Segments[1].Speaker != "Speaker 2" || viaSarvam.AudioExpiresAt == nil {
		t.Fatalf("Sarvam transcript: %+v %+v", viaSarvam.Transcript, viaSarvam.Job)
	}
	if sv.params["mode"] != "codemix" || sv.params["with_diarization"] != true {
		t.Fatalf("job parameters: %v", sv.params)
	}

	// ---- The Claude API for text (P5.5) ----
	claude := `{` + base + `,"consentAudio":true,"consentText":true%s}`
	expect(settings(0, fmt.Sprintf(claude, `,"textProvider":"other"`)), 400)
	expect(settings(0, fmt.Sprintf(claude, `,"textProvider":"anthropic","anthropicModel":"gpt-4o"`)), 400)
	expect(settings(0, fmt.Sprintf(claude, `,"anthropicApiKey":"sk ant"`)), 400)
	expect(settings(0, fmt.Sprintf(claude, `,"textProvider":"anthropic","anthropicModel":"claude-haiku-5-5","anthropicApiKey":"sk-ant-integration-1"`)), 200)
	expect(settings(0, fmt.Sprintf(claude, ``)), 200) // an older client keeps the Claude choice
	if got := js("GET", "/settings", "", 0).Body.String(); !strings.Contains(got, `"textProvider":"anthropic"`) || !strings.Contains(got, `"textHost":"api.anthropic.com"`) ||
		!strings.Contains(got, `"anthropicKeyConfigured":true`) || !strings.Contains(got, `"anthropicModel":"claude-haiku-5-5"`) || strings.Contains(got, "sk-ant-integration-1") {
		t.Fatalf("Claude settings: %s", got)
	}
	var claudeStored []byte
	if err = pool.QueryRow(ctx, `SELECT anthropic_key_ciphertext FROM public.mindmax_meeting_settings WHERE workspace_id='workspace0'`).Scan(&claudeStored); err != nil || bytes.Contains(claudeStored, []byte("sk-ant")) {
		t.Fatalf("the Claude key is stored sealed: %v", err)
	}
	if _, err = sealer.Open(claudeStored, []byte("workspace0")); err == nil {
		t.Fatal("a Claude key must not open as the router key")
	}
	if row, _ := h.loadSettings(ctx, "workspace0"); true {
		if cfg, err := h.textConfig(row, "workspace0"); err != nil || cfg.Kind != "anthropic" || cfg.Key != "sk-ant-integration-1" || cfg.Model != "claude-haiku-5-5" || cfg.BaseURL != AnthropicBaseURL {
			t.Fatalf("text config: %+v %v", cfg, err)
		}
		if cfg, err := h.providerFor(ctx, "workspace0", "transcribe"); err != nil || cfg.Kind != "" {
			t.Fatalf("transcription stays off the Claude API: %+v %v", cfg, err)
		}
	}
	expect(settings(0, fmt.Sprintf(claude, `,"clearAnthropicApiKey":true`)), 200)
	if row, _ := h.loadSettings(ctx, "workspace0"); len(row.needs("minutes")) == 0 || row.needs("minutes")[0] != "anthropic_key" {
		t.Fatalf("minutes wait for the Claude key: %v", row.needs("minutes"))
	}
	expect(settings(0, fmt.Sprintf(claude, `,"textProvider":"router"`)), 200)

	// ---- Transcript corrections (P4.4) ----
	type line struct {
		ID      string `json:"id"`
		Text    string `json:"text"`
		Speaker string `json:"speaker"`
	}
	lines := func(m MeetingView) []line {
		var out []line
		for _, s := range m.Transcript.Segments {
			out = append(out, line{s.ID, s.Text, s.Speaker})
		}
		return out
	}
	correct := func(meeting string, rev int, ls []line, account int) *httptest.ResponseRecorder {
		b, _ := json.Marshal(map[string]any{"expectedRevision": rev, "segments": ls})
		return js("PUT", "/"+meeting+"/transcript", string(b), account)
	}
	corrBefore := decodeMeeting(js("GET", "/"+pendingT, "", 0))
	if corrBefore.TranscriptRevision != 0 || corrBefore.TranscriptEdited || corrBefore.Transcript.EditedAt != "" {
		t.Fatalf("corrBefore transcript: %+v", corrBefore)
	}
	orig := lines(corrBefore)
	expect(correct(pendingT, 1, orig, 0), 409) // stale revision
	expect(correct(pendingT, 0, orig, 1), 404) // another account
	for name, bad := range map[string][]line{
		"missing line":  orig[:2],
		"wrong id":      append([]line{{"s0009", "x", ""}}, orig[1:]...),
		"empty text":    append([]line{{orig[0].ID, "  ", ""}}, orig[1:]...),
		"long speaker":  append([]line{{orig[0].ID, "x", strings.Repeat("s", 41)}}, orig[1:]...),
		"reordered ids": {orig[1], orig[0], orig[2]},
	} {
		if w := correct(pendingT, 0, bad, 0); w.Code != 422 {
			t.Errorf("%s: %d %s", name, w.Code, w.Body.String())
		}
	}
	if same := decodeMeeting(correct(pendingT, 0, orig, 0)); same.TranscriptRevision != 0 || same.TranscriptEdited {
		t.Fatal("an unchanged correction must not create a revision")
	}
	// Rename Speaker 1 everywhere, fix a word, and move one line to a new speaker (a split).
	edited := append([]line(nil), orig...)
	for i := range edited {
		if edited[i].Speaker == "Speaker 1" {
			edited[i].Speaker = "Asha"
		}
	}
	edited[1].Text = "Asha owns the launch."
	edited[2].Speaker = "  Ravi   K  "
	corrAfter := decodeMeeting(correct(pendingT, 0, edited, 0))
	got := lines(corrAfter)
	if corrAfter.TranscriptRevision != 1 || !corrAfter.TranscriptEdited || corrAfter.Transcript.EditedAt == "" || got[0].Speaker != "Asha" || got[1].Text != "Asha owns the launch." || got[2].Speaker != "Ravi K" {
		t.Fatalf("corrected: %+v %+v", corrAfter, got)
	}
	if corrAfter.Transcript.Segments[0].Start != corrBefore.Transcript.Segments[0].Start || corrAfter.Transcript.Provider != corrBefore.Transcript.Provider {
		t.Fatal("times and provenance must not change")
	}
	// Minutes written from an earlier revision are marked out of date.
	if m := decodeMeeting(js("GET", "/"+id, "", 0)); m.Minutes == nil || m.MinutesStale {
		t.Fatalf("corrBefore minutes are not stale: %+v", m.MinutesStale)
	}
	idLines := lines(decodeMeeting(js("GET", "/"+id, "", 0)))
	idLines[0].Text = "We ship on Friday, not Thursday."
	if m := decodeMeeting(correct(id, 0, idLines, 0)); !m.MinutesStale || m.Minutes == nil {
		t.Fatal("minutes from an earlier transcript must be marked stale")
	}
	// A running job blocks corrections.
	// (Finishing the transcript queued the minutes job; mark it running for this check.)
	if tag, err := pool.Exec(ctx, `UPDATE public.mindmax_meeting_jobs SET state='running',lease_until=CURRENT_TIMESTAMP+INTERVAL '5 minutes' WHERE meeting_id=$1 AND state='queued'`, pendingT); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("queued minutes job: %v", err)
	}
	expect(correct(pendingT, 1, orig, 0), 409)
	if _, err = pool.Exec(ctx, `UPDATE public.mindmax_meeting_jobs SET state='queued',lease_until=NULL WHERE meeting_id=$1 AND state='running'`, pendingT); err != nil {
		t.Fatal(err)
	}
	// Restore the provider's original: a new revision, nothing left to restore.
	restore := func(rev int) *httptest.ResponseRecorder {
		return js("PUT", "/"+pendingT+"/transcript", fmt.Sprintf(`{"expectedRevision":%d,"restoreOriginal":true}`, rev), 0)
	}
	back := decodeMeeting(restore(1))
	if back.TranscriptRevision != 2 || back.TranscriptEdited || lines(back)[0].Speaker != "Speaker 1" || lines(back)[1].Text != orig[1].Text {
		t.Fatalf("restored: %+v", lines(back))
	}
	expect(restore(2), 409)
}
