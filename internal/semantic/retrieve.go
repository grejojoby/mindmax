package semantic

import (
	"container/heap"
	"context"
	"errors"
	"math"
	"sort"
	"sync"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/meetings"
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
	Pool   *database.DB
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
	// One read snapshot, so the count and the candidates agree.
	tx, err := r.Pool.BeginRead(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	const current = ` FROM mindmax_note_chunks c JOIN mindmax_notes n ON n.id=c.note_id AND n.revision=c.note_revision AND n.deleted_at IS NULL
		WHERE c.owner_id=$1 AND c.workspace_id=$2 AND c.model=$3 AND length(c.embedding)=$4`
	// The stored vector is little-endian float32, so its dimension is the byte length divided by four.
	dimBytes := 4 * len(qv)
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*)`+current, p.UserID, p.WorkspaceID, cfg.Model, dimBytes).Scan(&count); err != nil {
		return nil, err
	}
	if count > maxC {
		return nil, ErrTooMany
	}
	rows, err := tx.Query(ctx, `SELECT c.note_id, c.chunk_index, c.text, c.embedding`+current, p.UserID, p.WorkspaceID, cfg.Model, dimBytes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	// Exact inner product in Go (the vectors are normalised, so it is the cosine). A min-heap keeps the best `limit`.
	top := &hitHeap{}
	for rows.Next() {
		var h Hit
		var raw []byte
		if err := rows.Scan(&h.NoteID, &h.ChunkIndex, &h.Text, &raw); err != nil {
			return nil, err
		}
		v, err := decodeVector(raw)
		if err != nil {
			return nil, err
		}
		h.Score = dot(qv, v)
		if limit <= 0 {
			continue
		}
		pushTop(top, h, limit)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []Hit(*top)
	sort.Slice(out, func(i, j int) bool { return better(out[i], out[j]) })
	return out, nil
}

// better orders hits by score, highest first. Ties break by note and chunk so results are stable.
func better(a, b Hit) bool {
	if a.Score != b.Score {
		return a.Score > b.Score
	}
	if a.NoteID != b.NoteID {
		return a.NoteID < b.NoteID
	}
	return a.ChunkIndex < b.ChunkIndex
}

// pushTop keeps the best limit hits in the heap.
func pushTop(top *hitHeap, h Hit, limit int) {
	if top.Len() < limit {
		heap.Push(top, h)
	} else if better(h, (*top)[0]) {
		(*top)[0] = h
		heap.Fix(top, 0)
	}
}

// hitHeap is a min-heap by quality: the root is the worst hit kept.
type hitHeap []Hit

func (h hitHeap) Len() int           { return len(h) }
func (h hitHeap) Less(i, j int) bool { return better(h[j], h[i]) }
func (h hitHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *hitHeap) Push(x any)        { *h = append(*h, x.(Hit)) }
func (h *hitHeap) Pop() any {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}
