package semantic

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/meetings"
	"github.com/grejojoby/mindmax/internal/notes"
	"github.com/jackc/pgx/v5/pgxpool"
)

func disposableDB(t *testing.T) (context.Context, *pgxpool.Pool) {
	t.Helper()
	databaseURL := os.Getenv("MINDMAX_SEMANTIC_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set MINDMAX_SEMANTIC_TEST_DATABASE_URL to a disposable empty database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	store, err := database.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	pool := store.IdentityPool()
	var count int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("refusing a nonempty public schema (%d, %v)", count, err)
	}
	t.Cleanup(func() {
		c, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if _, err := pool.Exec(c, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
			t.Error(err)
		}
	})
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO public.mindmax_users(id,name,email,password_salt,password_hash) VALUES('user0','u','u@example.invalid','x','x')`,
		`INSERT INTO public.mindmax_workspaces(id,name) VALUES('workspace0','w')`,
		`INSERT INTO public.mindmax_memberships VALUES('user0','workspace0','owner')`,
	} {
		if _, err = pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	return ctx, pool
}

// fakeEmbedder records every input it is sent and returns a vector derived from the text.
type fakeEmbedder struct {
	mu      sync.Mutex
	inputs  []string
	fail    int
	during  func() // runs inside Embed, to change the note while it is being embedded
	allowed bool
	model   string
}

func (f *fakeEmbedder) config(_ context.Context, _ string) (meetings.ProviderConfig, error) {
	if !f.allowed {
		return meetings.ProviderConfig{}, meetings.Failure("consent_required", "off")
	}
	return meetings.ProviderConfig{Model: f.model}, nil
}

func (f *fakeEmbedder) embed(_ context.Context, _ meetings.ProviderConfig, in []string) ([][]float32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.during != nil {
		d := f.during
		f.during = nil
		d()
	}
	if f.fail > 0 {
		f.fail--
		return nil, errors.New("provider down")
	}
	f.inputs = append(f.inputs, in...)
	out := make([][]float32, len(in))
	for i, s := range in {
		out[i] = []float32{float32(len(s)), 1}
	}
	return out, nil
}

func (f *fakeEmbedder) take() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	in := f.inputs
	f.inputs = nil
	return in
}

func TestIndexerIntegration(t *testing.T) {
	ctx, pool := disposableDB(t)
	f := &fakeEmbedder{model: "embed-1"}
	ix := &Indexer{Pool: pool, Config: f.config, Embed: f.embed, Lease: time.Minute}
	drain := func() {
		t.Helper()
		// Make everything due, then run until nothing is left to claim.
		if _, err := pool.Exec(ctx, `UPDATE public.mindmax_embedding_queue SET not_before=clock_timestamp()`); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 50; i++ {
			found, err := ix.RunOnce(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if !found {
				return
			}
		}
		t.Fatal("the queue did not drain")
	}
	doc := func(paras ...string) json.RawMessage {
		var blocks []any
		for _, p := range paras {
			blocks = append(blocks, map[string]any{"type": "paragraph", "attrs": map[string]any{"id": notes.NewID()}, "content": []any{map[string]any{"type": "text", "text": p}}})
		}
		b, _ := json.Marshal(map[string]any{"type": "doc", "content": blocks})
		return b
	}
	save := func(id, title string, rev int64, paras ...string) int64 {
		t.Helper()
		tx, _ := pool.Begin(ctx)
		defer tx.Rollback(ctx)
		if id == "" {
			nid, nrev, err := notes.CreateChild(ctx, tx, "user0", "workspace0", "", title, doc(paras...))
			if err != nil {
				t.Fatal(err)
			}
			_ = tx.Commit(ctx)
			lastID = nid
			return nrev
		}
		next, ok, err := notes.ReplaceIfRevision(ctx, tx, "user0", "workspace0", id, rev, title, doc(paras...))
		if err != nil || !ok {
			t.Fatalf("save %v %v", ok, err)
		}
		_ = tx.Commit(ctx)
		return next
	}
	chunks := func(id string) (n int, model string) {
		_ = pool.QueryRow(ctx, `SELECT count(*), coalesce(max(model),'') FROM public.mindmax_note_chunks WHERE note_id=$1`, id).Scan(&n, &model)
		return
	}
	long := strings.Repeat("The budget for the launch was discussed in detail. ", 60) // about three chunks

	rev := save("", "Plan", 0, long)
	plan := lastID

	// Consent off: nothing is sent and the note stays queued.
	drain()
	if len(f.take()) != 0 {
		t.Fatal("nothing may be sent without consent")
	}
	var queued int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_embedding_queue WHERE note_id=$1`, plan).Scan(&queued)
	if queued != 1 {
		t.Fatal("the note must stay queued until embeddings are allowed")
	}

	// Allowed: every chunk is embedded once.
	f.allowed = true
	drain()
	first := f.take()
	n, model := chunks(plan)
	if n < 2 || len(first) != n || model != "embed-1" {
		t.Fatalf("first index: %d chunks, %d inputs, model %q", n, len(first), model)
	}
	// Nothing changed: nothing is sent again.
	drain()
	if len(f.take()) != 0 {
		t.Fatal("an unchanged note must not be embedded again")
	}
	// Editing the end of the note re-embeds only the chunk that changed.
	rev = save(plan, "Plan", rev, long+"A new closing sentence.")
	drain()
	if got := f.take(); len(got) != 1 || !strings.Contains(got[0], "A new closing sentence.") {
		t.Fatalf("only the changed chunk may be sent: %d inputs", len(got))
	}

	// A provider failure keeps the old chunks, counts an attempt and backs off; a retry succeeds.
	rev = save(plan, "Plan", rev, long+"Second ending.")
	f.fail = 1
	drain()
	var attempts int
	var lastError string
	_ = pool.QueryRow(ctx, `SELECT attempts,last_error FROM public.mindmax_embedding_queue WHERE note_id=$1`, plan).Scan(&attempts, &lastError)
	if attempts != 1 || !strings.Contains(lastError, "provider down") {
		t.Fatalf("failure must be recorded: %d %q", attempts, lastError)
	}
	if n2, _ := chunks(plan); n2 != n {
		t.Fatal("a failed run must keep the previous chunks")
	}
	drain()
	var stillQueued int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM public.mindmax_embedding_queue`).Scan(&stillQueued)
	if stillQueued != 0 {
		t.Fatal("the retry must finish the job")
	}
	f.take()

	// A change made while the note is being embedded makes that result stale: it is not written, and the newer
	// revision is indexed next.
	f.during = func() { rev = save(plan, "Plan", rev, long+"Changed during embedding.") }
	rev = save(plan, "Plan", rev, long+"Before the race.")
	drain()
	var text string
	_ = pool.QueryRow(ctx, `SELECT string_agg(text,' ') FROM public.mindmax_note_chunks WHERE note_id=$1`, plan).Scan(&text)
	var noteRev, chunkRev int64
	_ = pool.QueryRow(ctx, `SELECT revision FROM public.mindmax_notes WHERE id=$1`, plan).Scan(&noteRev)
	_ = pool.QueryRow(ctx, `SELECT max(note_revision) FROM public.mindmax_note_chunks WHERE note_id=$1`, plan).Scan(&chunkRev)
	if !strings.Contains(text, "Changed during embedding.") || strings.Contains(text, "Before the race.") || chunkRev != noteRev {
		t.Fatalf("stale result written: rev %d vs chunks %d: %q", noteRev, chunkRev, text[len(text)-60:])
	}
	f.take()

	// Two workers never index the same note at once, and nothing is embedded twice.
	save("", "Other", 0, "Vendor quotes are due Friday.")
	other := lastID
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = ix.RunOnce(ctx) }()
	}
	wg.Wait()
	drain()
	if got := f.take(); len(got) != 1 {
		t.Fatalf("one new chunk must be embedded exactly once: %d", len(got))
	}

	// A model change re-embeds everything; trash removes a note's chunks; restoring would re-queue it.
	f.model = "embed-2"
	if _, err := pool.Exec(ctx, `INSERT INTO public.mindmax_embedding_queue(note_id,owner_id,workspace_id) SELECT id,owner_id,workspace_id FROM public.mindmax_notes ON CONFLICT(note_id) DO UPDATE SET not_before=clock_timestamp()`); err != nil {
		t.Fatal(err)
	}
	drain()
	if n3, m3 := chunks(plan); len(f.take()) == 0 || m3 != "embed-2" || n3 == 0 {
		t.Fatalf("a model change must re-embed: %d %q", n3, m3)
	}
	if _, err := pool.Exec(ctx, `UPDATE public.mindmax_notes SET deleted_at=now() WHERE id=$1`, other); err != nil {
		t.Fatal(err)
	}
	drain()
	if n4, _ := chunks(other); n4 != 0 || len(f.take()) != 0 {
		t.Fatal("a trashed note must leave the index without anything being sent")
	}
}

var lastID string
