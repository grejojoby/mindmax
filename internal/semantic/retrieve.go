package semantic

import (
	"context"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/meetings"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Hit is one chunk that matches a query by meaning: an exact source for a citation.
type Hit struct {
	NoteID     string
	ChunkIndex int
	Text       string
	Score      float64 // cosine similarity, -1..1
}

// Retriever finds the chunks closest to a query by exact cosine similarity over the person's own live notes at their
// current revision and the current model. Shared notes are not searched by meaning: their vectors may come from
// another workspace's model.
type Retriever struct {
	Pool   *pgxpool.Pool
	Config func(ctx context.Context, workspace string) (meetings.ProviderConfig, error)
	Embed  func(ctx context.Context, cfg meetings.ProviderConfig, inputs []string) ([][]float32, error)
	// MaxCandidates bounds the chunks compared per query (default 20,000).
	MaxCandidates int

	mu    sync.Mutex
	cache map[string]cached // query vectors, so repeating a search sends nothing
}

type cached struct {
	vector []float32
	at     time.Time
}

// ErrTooMany reports that the person has more chunks than one exact query compares; meaning search is skipped.
var ErrTooMany = errors.New("too many chunks for exact meaning search")

// Normalize scales a vector to unit length, so a dot product is the cosine.
func Normalize(v []float32) []float32 {
	var s float64
	for _, x := range v {
		s += float64(x) * float64(x)
	}
	if s == 0 {
		return v
	}
	n := float32(1 / math.Sqrt(s))
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = x * n
	}
	return out
}

func (r *Retriever) queryVector(ctx context.Context, workspace string, cfg meetings.ProviderConfig, q string) ([]float32, error) {
	key := workspace + "\x00" + cfg.Model + "\x00" + q
	r.mu.Lock()
	if c, ok := r.cache[key]; ok && time.Since(c.at) < time.Hour {
		r.mu.Unlock()
		return c.vector, nil
	}
	r.mu.Unlock()
	vs, err := r.Embed(ctx, cfg, []string{q})
	if err != nil {
		return nil, err
	}
	v := Normalize(vs[0])
	r.mu.Lock()
	if r.cache == nil || len(r.cache) > 500 {
		r.cache = map[string]cached{}
	}
	r.cache[key] = cached{v, time.Now()}
	r.mu.Unlock()
	return v, nil
}

// Search returns up to limit chunks, best first.
func (r *Retriever) Search(ctx context.Context, p identity.Principal, q string, limit int) ([]Hit, error) {
	cfg, err := r.Config(ctx, p.WorkspaceID)
	if err != nil {
		return nil, err
	}
	qv, err := r.queryVector(ctx, p.WorkspaceID, cfg, q)
	if err != nil {
		return nil, err
	}
	maxC := r.MaxCandidates
	if maxC <= 0 {
		maxC = 20000
	}
	const current = ` FROM public.mindmax_note_chunks c JOIN public.mindmax_notes n ON n.id=c.note_id AND n.revision=c.note_revision AND n.deleted_at IS NULL
		WHERE c.owner_id=$1 AND c.workspace_id=$2 AND c.model=$3 AND public.vector_dims(c.embedding)=$4`
	var count int
	if err := r.Pool.QueryRow(ctx, `SELECT count(*)`+current, p.UserID, p.WorkspaceID, cfg.Model, len(qv)).Scan(&count); err != nil {
		return nil, err
	}
	if count > maxC {
		return nil, ErrTooMany
	}
	rows, err := r.Pool.Query(ctx, `SELECT c.note_id::text, c.chunk_index, c.text,
		(-(c.embedding OPERATOR(public.<#>) $5::real[]::public.halfvec))::float8 AS score`+current+` ORDER BY score DESC LIMIT $6`,
		p.UserID, p.WorkspaceID, cfg.Model, len(qv), qv, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Hit
	for rows.Next() {
		var h Hit
		if err := rows.Scan(&h.NoteID, &h.ChunkIndex, &h.Text, &h.Score); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
