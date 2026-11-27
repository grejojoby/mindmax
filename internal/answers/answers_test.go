package answers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/meetings"
	"github.com/grejojoby/mindmax/internal/notes"
)

var given = []Passage{{ID: "S1", NoteID: "n1", Title: "Plan", Text: "Plan\nShip on Friday."}, {ID: "S2", NoteID: "n2", Title: "Budget", Text: "Budget\nTen percent cut."}}

func TestInterpret(t *testing.T) {
	a, ok := Interpret("```json\n{\"answer\":\"We ship Friday [S1] and cut 10% [S2][S9].\",\"insufficient\":false}\n```", given)
	if !ok || a.Insufficient || len(a.Citations) != 2 || strings.Contains(a.Answer, "[S9]") || a.Citations[0].ID != "S1" {
		t.Fatalf("valid answer: %+v", a)
	}
	a, _ = Interpret(`{"answer":"We ship on Friday.","insufficient":false}`, given)
	if !a.Insufficient || len(a.Citations) != 0 || strings.Contains(a.Answer, "Friday") {
		t.Fatalf("an uncited answer must not be shown as an answer: %+v", a)
	}
	a, _ = Interpret(`{"answer":"Only invented [S7] sources.","insufficient":false}`, given)
	if !a.Insufficient {
		t.Fatal("citations of sources that were never sent do not count")
	}
	a, _ = Interpret(`{"answer":"The notes do not say who approved it.","insufficient":true}`, given)
	if !a.Insufficient || !strings.Contains(a.Answer, "approved") {
		t.Fatalf("an honest insufficient reply is kept: %+v", a)
	}
	if _, ok := Interpret("Sure! Here you go.", given); ok {
		t.Fatal("a reply that is not the JSON object must be refused")
	}
}

func TestPassagesAreBoundedAndCoverEverySource(t *testing.T) {
	long := strings.Repeat("The launch budget was discussed at length. ", 400)
	srcs := []source{
		{sel: Selected{NoteID: "a"}, title: "Big", text: long},
		{sel: Selected{NoteID: "b"}, title: "Other", text: "Unrelated recipe for dal."},
		{sel: Selected{NoteID: "c"}, title: "बजट", text: "बजट पर चर्चा हुई।"},
	}
	ps := Passages(srcs, "launch budget")
	total, seen := 0, map[string]bool{}
	for i, p := range ps {
		total += len([]rune(p.Text))
		seen[p.NoteID] = true
		if p.ID != "S"+string(rune('1'+i)) && i < 9 {
			t.Fatalf("passages are numbered in order: %s", p.ID)
		}
	}
	if total > MaxContextChars || len(ps) > maxPassages || len(seen) != 3 {
		t.Fatalf("%d chars, %d passages, %d sources", total, len(ps), len(seen))
	}
	again := Passages(srcs, "launch budget")
	if len(again) != len(ps) || again[len(again)-1].Text != ps[len(ps)-1].Text {
		t.Fatal("the same question and notes must give the same passages")
	}
}

func TestAskIntegration(t *testing.T) {
	databaseURL := os.Getenv("MINDMAX_ANSWERS_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set MINDMAX_ANSWERS_TEST_DATABASE_URL to a disposable empty database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	store, err := database.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	pool := store.IdentityPool()
	var count int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("refusing a nonempty public schema (%d, %v)", count, err)
	}
	defer func() {
		c, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if _, err := pool.Exec(c, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
			t.Error(err)
		}
	}()
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	tokens := []string{strings.Repeat("a", 43), strings.Repeat("b", 43), strings.Repeat("c", 43)}
	for i, u := range []string{"user0", "user1", "user2"} {
		ws := strings.Replace(u, "user", "workspace", 1)
		for _, q := range []string{
			`INSERT INTO public.mindmax_users(id,name,email,password_salt,password_hash) VALUES('` + u + `','` + u + `','` + u + `@example.invalid','x','x')`,
			`INSERT INTO public.mindmax_workspaces(id,name) VALUES('` + ws + `','` + ws + `')`,
			`INSERT INTO public.mindmax_memberships VALUES('` + u + `','` + ws + `','owner')`,
		} {
			if _, err = pool.Exec(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
		sum := sha256.Sum256([]byte(tokens[i]))
		if _, err = pool.Exec(ctx, `INSERT INTO public.mindmax_sessions VALUES($1,$2,$3,CURRENT_TIMESTAMP+INTERVAL '1 day')`, sum[:], u, ws); err != nil {
			t.Fatal(err)
		}
	}
	create := func(owner, parent, title, text string) string {
		b, _ := json.Marshal(map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "attrs": map[string]any{"id": notes.NewID()}, "content": []any{map[string]any{"type": "text", "text": text}}}}})
		tx, _ := pool.Begin(ctx)
		defer tx.Rollback(ctx)
		id, _, err := notes.CreateChild(ctx, tx, owner, strings.Replace(owner, "user", "workspace", 1), parent, title, b)
		if err != nil {
			t.Fatal(err)
		}
		_ = tx.Commit(ctx)
		return id
	}
	p0 := identity.Principal{UserID: "user0", WorkspaceID: "workspace0"}
	p2 := identity.Principal{UserID: "user2", WorkspaceID: "workspace2"}
	p1 := identity.Principal{UserID: "user1", WorkspaceID: "workspace1"}
	plan := create("user0", "", "Launch plan", "We ship the beta on Friday.")
	secret := create("user0", "", "Private diary", "Nobody else may read this sentence.")
	child := create("user0", plan, "Launch details", "QA signs off on Thursday.")
	theirs := create("user1", "", "Their note", "Another account's text.")

	var mu sync.Mutex
	var prompts []string
	reply := `{"answer":"The beta ships on Friday [S1].","insufficient":false}`
	var block chan struct{}
	allowed, overBudget := true, false
	h := &Handler{Pool: pool,
		Config: func(context.Context, string) (meetings.ProviderConfig, error) {
			if !allowed {
				return meetings.ProviderConfig{}, meetings.Failure("consent_required", "Ask AI is off.")
			}
			return meetings.ProviderConfig{Model: "chat-1"}, nil
		},
		Chat: func(ctx context.Context, _ meetings.ProviderConfig, _, user string) (string, error) {
			if overBudget { // the provider's meter refuses before sending
				return "", meetings.Failure("budget_exceeded", "This month's transcript text budget in AI settings is used up.")
			}
			mu.Lock()
			prompts = append(prompts, user)
			b := block
			mu.Unlock()
			if b != nil {
				select {
				case <-b:
				case <-ctx.Done():
					return "", ctx.Err()
				}
			}
			return reply, nil
		}}
	sent := func() []string { mu.Lock(); defer mu.Unlock(); out := prompts; prompts = nil; return out }

	// Own notes: the answer cites the passage, and only selected notes are sent.
	a, err := h.Ask(ctx, p0, "When do we ship?", []Selected{{NoteID: plan}})
	if err != nil || a.Insufficient || len(a.Citations) != 1 || a.Citations[0].NoteID != plan || a.Model != "chat-1" {
		t.Fatalf("answer %+v %v", a, err)
	}
	if ps := sent(); len(ps) != 1 || !strings.Contains(ps[0], "Friday") || strings.Contains(ps[0], "Nobody else") || strings.Contains(ps[0], "QA signs") {
		t.Fatalf("only the selected note may be sent: %q", ps)
	}
	// Notes the person may not read are refused before anything is sent.
	for _, sel := range [][]Selected{{{NoteID: theirs}}, {{NoteID: plan}, {NoteID: theirs}}} {
		if _, err := h.Ask(ctx, p0, "x", sel); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("another account's note must be refused: %v", err)
		}
	}
	if _, err := h.Ask(ctx, p2, "x", []Selected{{NoteID: plan}}); !errors.Is(err, ErrUnavailable) {
		t.Fatal("a note must not be readable without a share")
	}
	// Shared notes: readable through a live share, sub-notes only when included, nothing after revocation.
	share := notes.NewID()
	if _, err := pool.Exec(ctx, `INSERT INTO public.mindmax_shares(id,owner_id,workspace_id,note_id,recipient_id,include_children) VALUES($1,'user0','workspace0',$2,'user2',false)`, share, plan); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Ask(ctx, p2, "When?", []Selected{{NoteID: plan, ShareID: share}}); err != nil {
		t.Fatalf("shared note: %v", err)
	}
	if _, err := h.Ask(ctx, p2, "When?", []Selected{{NoteID: child, ShareID: share}}); !errors.Is(err, ErrUnavailable) {
		t.Fatal("a sub-note needs a share that includes sub-notes")
	}
	if _, err := h.Ask(ctx, p2, "When?", []Selected{{NoteID: secret, ShareID: share}}); !errors.Is(err, ErrUnavailable) {
		t.Fatal("a share must not reach an unrelated note")
	}
	_, _ = pool.Exec(ctx, `UPDATE public.mindmax_shares SET include_children=true WHERE id=$1`, share)
	if _, err := h.Ask(ctx, p2, "When?", []Selected{{NoteID: child, ShareID: share}}); err != nil {
		t.Fatalf("an included sub-note: %v", err)
	}
	_, _ = pool.Exec(ctx, `UPDATE public.mindmax_shares SET revoked_at=now() WHERE id=$1`, share)
	sent()
	if _, err := h.Ask(ctx, p2, "When?", []Selected{{NoteID: plan, ShareID: share}}); !errors.Is(err, ErrUnavailable) || len(sent()) != 0 {
		t.Fatal("a revoked share must stop Ask AI before anything is sent")
	}
	// A project grant (P7.4): any live note of the project, nothing outside it, nothing after revoking.
	project, grant := notes.NewID(), notes.NewID()
	if _, err := pool.Exec(ctx, `INSERT INTO public.mindmax_projects(id,owner_id,workspace_id,name) VALUES($1,'user0','workspace0','Launch')`, project); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE public.mindmax_notes SET project_id=$1 WHERE id=ANY($2::uuid[])`, project, []string{plan, child}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO public.mindmax_project_shares(id,owner_id,workspace_id,project_id,recipient_id) VALUES($1,'user0','workspace0',$2,'user2')`, grant, project); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Ask(ctx, p2, "When?", []Selected{{NoteID: child, ShareID: grant}}); err != nil {
		t.Fatalf("a note of a shared project: %v", err)
	}
	if _, err := h.Ask(ctx, p2, "When?", []Selected{{NoteID: secret, ShareID: grant}}); !errors.Is(err, ErrUnavailable) {
		t.Fatal("a note outside the shared project must be refused")
	}
	if _, err := h.Ask(ctx, p1, "When?", []Selected{{NoteID: child, ShareID: grant}}); !errors.Is(err, ErrUnavailable) {
		t.Fatal("only the recipient may use a project grant")
	}
	_, _ = pool.Exec(ctx, `UPDATE public.mindmax_project_shares SET revoked_at=now() WHERE id=$1`, grant)
	sent()
	if _, err := h.Ask(ctx, p2, "When?", []Selected{{NoteID: child, ShareID: grant}}); !errors.Is(err, ErrUnavailable) || len(sent()) != 0 {
		t.Fatal("a revoked project grant must stop Ask AI before anything is sent")
	}
	// Trash, and consent off: nothing is sent.
	_, _ = pool.Exec(ctx, `UPDATE public.mindmax_notes SET deleted_at=now() WHERE id=$1`, secret)
	if _, err := h.Ask(ctx, p0, "x", []Selected{{NoteID: secret}}); !errors.Is(err, ErrUnavailable) {
		t.Fatal("a trashed note must be refused")
	}
	allowed = false
	if _, err := h.Ask(ctx, p0, "x", []Selected{{NoteID: plan}}); meetings.ErrorCode(err) != "consent_required" || len(sent()) != 0 {
		t.Fatalf("consent off must send nothing: %v", err)
	}
	allowed = true

	// Cancellation stops the provider call at once; a timeout answers 504 over HTTP.
	mu.Lock()
	block = make(chan struct{})
	mu.Unlock()
	cctx, ccancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { _, err := h.Ask(cctx, p0, "When?", []Selected{{NoteID: plan}}); done <- err }()
	time.Sleep(50 * time.Millisecond)
	ccancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a cancelled question must stop")
	}
	auth, err := identity.New(pool, "")
	if err != nil {
		t.Fatal(err)
	}
	h.Timeout = 100 * time.Millisecond
	routes := auth.RequireSession(h)
	body, _ := json.Marshal(map[string]any{"question": "When?", "sources": []Selected{{NoteID: plan}}})
	r := httptest.NewRequest("POST", "http://127.0.0.1:9766/api/v1/ask", bytes.NewReader(body))
	r.Header.Set("Origin", "http://127.0.0.1:9766")
	r.Header.Set("Content-Type", "application/json")
	r.AddCookie(&http.Cookie{Name: "mindmax_session", Value: tokens[0]})
	w := httptest.NewRecorder()
	overBudget = true
	routes.ServeHTTP(w, r)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "budget_exceeded") || !strings.Contains(w.Body.String(), "Ask AI counts against it") || strings.Contains(w.Body.String(), "transcript") {
		t.Fatalf("over budget: %d %s", w.Code, w.Body.String())
	}
	overBudget = false
	r = httptest.NewRequest("POST", "http://127.0.0.1:9766/api/v1/ask", bytes.NewReader(body))
	r.Header.Set("Origin", "http://127.0.0.1:9766")
	r.Header.Set("Content-Type", "application/json")
	r.AddCookie(&http.Cookie{Name: "mindmax_session", Value: tokens[0]})
	w = httptest.NewRecorder()
	routes.ServeHTTP(w, r)
	if w.Code != 504 || !strings.Contains(w.Body.String(), "took too long") {
		t.Fatalf("timeout: %d %s", w.Code, w.Body.String())
	}
	close(block)
}
