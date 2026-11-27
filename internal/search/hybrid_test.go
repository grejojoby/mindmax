package search

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/meetings"
	"github.com/grejojoby/mindmax/internal/notes"
	"github.com/grejojoby/mindmax/internal/semantic"
)

type evalSet struct {
	Notes   []struct{ Title, Text string } `json:"notes"`
	Queries []struct {
		Q        string   `json:"q"`
		Relevant []string `json:"relevant"`
		Kind     string   `json:"kind"`
	} `json:"queries"`
}

// conceptEmbed stands in for a multilingual embedding model: words in any of the three languages map to shared
// concepts. It makes the merge mechanics testable without a provider; it says nothing about a real model's quality.
var concepts = map[string]int{
	"budget": 0, "बजट": 0, "पैसे": 0, "पैसा": 0, "paisa": 0, "खर्च": 0, "kharcha": 0, "spend": 0, "money": 0,
	"meeting": 1, "बैठक": 1, "standup": 1,
	"hire": 2, "hiring": 2, "भर्ती": 2, "engineers": 2, "इंजीनियर": 2, "designer": 2, "डिज़ाइनर": 2,
	"launch": 3, "लॉन्च": 3, "release": 3, "deadline": 3, "date": 3, "go-live": 3,
	"rice": 4, "dal": 4, "recipe": 4,
}

func conceptEmbed(_ context.Context, _ meetings.ProviderConfig, in []string) ([][]float32, error) {
	out := make([][]float32, len(in))
	for i, s := range in {
		v := make([]float32, 6)
		v[5] = 0.05
		for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return strings.ContainsRune(" ,.।\n", r) }) {
			if c, ok := concepts[w]; ok {
				v[c]++
			}
		}
		out[i] = v
	}
	return out, nil
}

func TestHybridIntegration(t *testing.T) {
	ctx, pool := disposableDB(t)
	p := identity.Principal{UserID: "user0", WorkspaceID: "workspace0"}
	allowed := func(context.Context, string) (meetings.ProviderConfig, error) {
		return meetings.ProviderConfig{Model: "concept-1"}, nil
	}
	ix := &semantic.Indexer{Pool: pool, Config: allowed, Embed: conceptEmbedFunc}
	ret := &semantic.Retriever{Pool: pool, Config: allowed, Embed: conceptEmbedFunc}
	h := &Handler{Pool: pool, Meaning: ret.Search}

	var set evalSet
	raw, _ := os.ReadFile("testdata/eval.json")
	if err := json.Unmarshal(raw, &set); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, n := range set.Notes {
		b, _ := json.Marshal(map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "attrs": map[string]any{"id": notes.NewID()}, "content": []any{map[string]any{"type": "text", "text": n.Text}}}}})
		tx, _ := pool.Begin(ctx)
		id, _, err := notes.CreateChild(ctx, tx, p.UserID, p.WorkspaceID, "", n.Title, b)
		if err != nil {
			t.Fatal(err)
		}
		_ = tx.Commit(ctx)
		ids[n.Title] = id
	}
	for {
		found, err := ix.RunOnce(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !found {
			break
		}
	}
	titleOf := map[string]string{}
	for t, id := range ids {
		titleOf[id] = t
	}

	// Measure keyword-only against hybrid on the labelled queries: recall@5 and mean reciprocal rank.
	type metric struct{ recall, mrr float64 }
	measure := func(hybrid bool) (metric, []string) {
		var m metric
		var lines []string
		for _, q := range set.Queries {
			kw, err := h.Search(ctx, p, q.Q, 10)
			if err != nil {
				t.Fatal(err)
			}
			res := kw
			if hybrid {
				var st MeaningStatus
				res, st = h.withMeaning(ctx, p, q.Q, kw, 10, Scope{})
				if st.Status != "used" {
					t.Fatalf("meaning not used: %+v", st)
				}
			}
			rel := map[string]bool{}
			for _, r := range q.Relevant {
				rel[r] = true
			}
			hits, first := 0, 0
			for i, r := range res {
				if i < 5 && rel[titleOf[r.NoteID]] {
					hits++
				}
				if first == 0 && rel[titleOf[r.NoteID]] {
					first = i + 1
				}
			}
			m.recall += float64(hits) / float64(min(5, len(q.Relevant)))
			if first > 0 {
				m.mrr += 1 / float64(first)
			}
			lines = append(lines, fmt.Sprintf("%-14s %-26s recall@5 %.2f", q.Q, q.Kind, float64(hits)/float64(min(5, len(q.Relevant)))))
		}
		n := float64(len(set.Queries))
		return metric{m.recall / n, m.mrr / n}, lines
	}
	kw, kwLines := measure(false)
	hy, hyLines := measure(true)
	t.Logf("keyword-only: recall@5 %.3f, MRR %.3f\n%s", kw.recall, kw.mrr, strings.Join(kwLines, "\n"))
	t.Logf("hybrid (RRF k=%d, concept stand-in model): recall@5 %.3f, MRR %.3f\n%s", rrfK, hy.recall, hy.mrr, strings.Join(hyLines, "\n"))
	if hy.recall <= kw.recall || hy.mrr < kw.mrr {
		t.Fatalf("hybrid must not be worse and must add cross-language matches: keyword %+v, hybrid %+v", kw, hy)
	}

	// Citations point at the exact stored chunk, and meaning-only results say so.
	res, st := h.withMeaning(ctx, p, "बजट", nil, 10, Scope{})
	if st.Status != "used" || len(res) == 0 {
		t.Fatalf("%+v %+v", st, res)
	}
	var cited bool
	for _, r := range res {
		if titleOf[r.NoteID] == "Q3 budget review" {
			if r.Match != "meaning" || len(r.Sources) == 0 {
				t.Fatalf("cross-language result must be a meaning match with sources: %+v", r)
			}
			var stored string
			_ = pool.QueryRow(ctx, `SELECT text FROM public.mindmax_note_chunks WHERE note_id=$1 AND chunk_index=$2`, r.NoteID, r.Sources[0].ChunkIndex).Scan(&stored)
			if !strings.HasPrefix(stored, strings.TrimSuffix(r.Sources[0].Text, "…")) {
				t.Fatalf("the citation must match the stored chunk: %q vs %q", r.Sources[0].Text, stored)
			}
			cited = true
		}
	}
	if !cited {
		t.Fatal("the English budget note must be found from a Hindi query")
	}
	// A project scope (P7.4) drops meaning hits outside the project.
	var budgetNote string
	for id, title := range titleOf {
		if title == "Q3 budget review" {
			budgetNote = id
		}
	}
	project := notes.NewID()
	if _, err := pool.Exec(ctx, `INSERT INTO public.mindmax_projects(id,owner_id,workspace_id,name) VALUES($1,$2,$3,'Finance')`, project, p.UserID, p.WorkspaceID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE public.mindmax_notes SET project_id=$1 WHERE id=$2`, project, budgetNote); err != nil {
		t.Fatal(err)
	}
	inside, st := h.withMeaning(ctx, p, "बजट", nil, 10, Scope{Project: project})
	if st.Status != "used" || len(inside) != 1 || inside[0].NoteID != budgetNote {
		t.Fatalf("a project scope must keep only the project's notes: %+v", inside)
	}
	outside, _ := h.withMeaning(ctx, p, "बजट", nil, 10, Scope{Project: "none"})
	for _, r := range outside {
		if r.NoteID == budgetNote {
			t.Fatal("the no-project scope must leave out project notes")
		}
	}

	// An edited note's old chunks are never cited until it is re-indexed; a trashed note never.
	budget := ids["Q3 budget review"]
	tx, _ := pool.Begin(ctx)
	var rev int64
	_ = tx.QueryRow(ctx, `SELECT revision FROM public.mindmax_notes WHERE id=$1`, budget).Scan(&rev)
	b, _ := json.Marshal(map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "attrs": map[string]any{"id": notes.NewID()}, "content": []any{map[string]any{"type": "text", "text": "Rewritten about rice."}}}}})
	if _, ok, err := notes.ReplaceIfRevision(ctx, tx, p.UserID, p.WorkspaceID, budget, rev, "Q3 budget review", b); err != nil || !ok {
		t.Fatal(err)
	}
	_ = tx.Commit(ctx)
	hits, err := ret.Search(ctx, p, "budget", 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, hit := range hits {
		if hit.NoteID == budget {
			t.Fatal("chunks of an older revision must not be returned")
		}
	}

	// Bounded: more candidates than allowed skips meaning search.
	small := &semantic.Retriever{Pool: pool, Config: allowed, Embed: conceptEmbedFunc, MaxCandidates: 2}
	if _, err := small.Search(ctx, p, "budget", 5); !errors.Is(err, semantic.ErrTooMany) {
		t.Fatalf("the candidate bound must hold: %v", err)
	}

	// Fallbacks: every failure keeps keyword results and says why.
	kwOnly, _ := h.Search(ctx, p, "launch", 10)
	for _, c := range []struct {
		err    error
		status string
	}{
		{meetings.Failure("consent_required", "off"), "off"},
		{meetings.Failure("not_configured", "x"), "off"},
		{meetings.Failure("budget_exceeded", "x"), "unavailable"},
		{semantic.ErrTooMany, "unavailable"},
		{errors.New("provider timeout"), "unavailable"},
	} {
		failing := &Handler{Pool: pool, Meaning: func(context.Context, identity.Principal, string, int) ([]semantic.Hit, error) { return nil, c.err }}
		res, st := failing.withMeaning(ctx, p, "launch", kwOnly, 10, Scope{})
		if st.Status != c.status || st.Reason == "" || len(res) != len(kwOnly) {
			t.Fatalf("%v: %+v (%d results)", c.err, st, len(res))
		}
	}
}

// TestHybridEvaluationLive runs the labelled queries against a real embedding model. It is opt-in: set
// MINDMAX_EVAL_EMBEDDING_URL, _KEY and _MODEL (and MINDMAX_SEARCH_TEST_DATABASE_URL). It sends the fixture text to
// that provider.
func TestHybridEvaluationLive(t *testing.T) {
	base, key, model := os.Getenv("MINDMAX_EVAL_EMBEDDING_URL"), os.Getenv("MINDMAX_EVAL_EMBEDDING_KEY"), os.Getenv("MINDMAX_EVAL_EMBEDDING_MODEL")
	if base == "" || key == "" || model == "" {
		t.Skip("opt-in: set MINDMAX_EVAL_EMBEDDING_URL, _KEY and _MODEL to evaluate a real model")
	}
	provider := meetings.NewProvider()
	cfg := meetings.ProviderConfig{BaseURL: base, Key: key, Model: model}
	real := func(ctx context.Context, _ meetings.ProviderConfig, in []string) ([][]float32, error) { return provider.Embed(ctx, cfg, in) }
	conceptEmbedSaved := conceptEmbedFunc
	conceptEmbedFunc = real
	defer func() { conceptEmbedFunc = conceptEmbedSaved }()
	TestHybridIntegration(t)
}

var conceptEmbedFunc = conceptEmbed
