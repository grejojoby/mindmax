// Package search answers keyword searches over the notes a person may read (P3.2): their own live notes
// and notes live-shared with them (with sub-notes when the share includes them). It uses PostgreSQL full
// text search on the generated notes.search_vector column (migration 0018): every typed word must match
// as a prefix in the language-neutral index, or the whole query must match the English stemmed index.
// Results carry a short snippet with the matched words marked.
package search

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Handler struct{ Pool *pgxpool.Pool }

// Mark brackets a matched word in a snippet: Start ... End. They are control characters, so a snippet
// carries no markup and the client renders it as text.
const (
	MarkStart = "\x02"
	MarkEnd   = "\x03"
)

type Result struct {
	NoteID    string    `json:"noteId"`
	Title     string    `json:"title"`
	Snippet   string    `json:"snippet"`
	UpdatedAt time.Time `json:"updatedAt"`
	ShareID   string    `json:"shareId,omitempty"`   // set for a note shared with the person
	OwnerName string    `json:"ownerName,omitempty"` // its owner
	rank      float64
}

const (
	maxWords     = 8
	maxWordRunes = 64
	maxLimit     = 50
)

// Words splits a query into words: runs of letters, combining marks (Devanagari vowel signs) and digits.
func Words(q string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(q, func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r))
	}) {
		if utf8.RuneCountInString(w) > maxWordRunes {
			w = string([]rune(w)[:maxWordRunes])
		}
		out = append(out, strings.ToLower(w))
		if len(out) == maxWords {
			break
		}
	}
	return out
}

// prefixQuery is a to_tsquery expression that is safe by construction: only letters, marks and digits
// reach it, each as a prefix term, all required.
func prefixQuery(words []string) string {
	parts := make([]string, len(words))
	for i, w := range words {
		parts[i] = w + ":*"
	}
	return strings.Join(parts, " & ")
}

const headline = `ts_headline('simple', replace(replace(left(public.mindmax_note_text(n.content), 20000), chr(2), ''), chr(3), ''), q.query,
	'StartSel=' || chr(2) || ', StopSel=' || chr(3) || ', MaxWords=24, MinWords=10, MaxFragments=2, FragmentDelimiter=" … "')`

const queryCTE = `WITH q AS (SELECT to_tsquery('simple', $3) || websearch_to_tsquery('english', $4) AS query)`

// Search returns up to limit results, best first.
func (h *Handler) Search(ctx context.Context, p identity.Principal, raw string, limit int) ([]Result, error) {
	words := Words(raw)
	if len(words) == 0 {
		return []Result{}, nil
	}
	if limit <= 0 || limit > maxLimit {
		limit = 20
	}
	pq, wq := prefixQuery(words), strings.Join(words, " ")
	var out []Result

	// Own notes: rank first, then make snippets for the top rows only.
	rows, err := h.Pool.Query(ctx, queryCTE+`,
		top AS (SELECT n.id, ts_rank_cd(n.search_vector, q.query) AS rank FROM public.mindmax_notes n, q
			WHERE n.owner_id=$1 AND n.workspace_id=$2 AND n.deleted_at IS NULL AND n.search_vector @@ q.query
			AND EXISTS(SELECT 1 FROM public.mindmax_memberships m WHERE m.user_id=$1 AND m.workspace_id=$2)
			ORDER BY rank DESC, n.updated_at DESC LIMIT $5)
		SELECT n.id::text, n.title, n.updated_at, top.rank, `+headline+`
		FROM top JOIN public.mindmax_notes n ON n.id=top.id, q ORDER BY top.rank DESC, n.updated_at DESC`,
		p.UserID, p.WorkspaceID, pq, wq, limit)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var r Result
		if err := rows.Scan(&r.NoteID, &r.Title, &r.UpdatedAt, &r.rank, &r.Snippet); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Notes shared with the person: live shares from active owners, the shared note and, when the share
	// includes them, its live descendants. Revoking a share removes them on the next search.
	shared, err := h.shared(ctx, p, pq, wq, limit)
	if err != nil {
		return nil, err
	}
	out = append(out, shared...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].rank != out[j].rank {
			return out[i].rank > out[j].rank
		}
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (h *Handler) shared(ctx context.Context, p identity.Principal, pq, wq string, limit int) ([]Result, error) {
	rows, err := h.Pool.Query(ctx, `WITH RECURSIVE q AS (SELECT to_tsquery('simple', $2) || websearch_to_tsquery('english', $3) AS query),
		roots AS (SELECT s.id AS share_id, s.note_id, s.owner_id, s.workspace_id, s.include_children, u.name AS owner_name
			FROM public.mindmax_shares s JOIN public.mindmax_users u ON u.id=s.owner_id
			JOIN public.mindmax_notes r ON r.id=s.note_id AND r.owner_id=s.owner_id AND r.workspace_id=s.workspace_id
			WHERE s.recipient_id=$1 AND s.revoked_at IS NULL AND u.disabled_at IS NULL AND r.deleted_at IS NULL),
		visible(share_id, id, owner_id, workspace_id, owner_name, include, depth) AS (
			SELECT share_id, note_id, owner_id, workspace_id, owner_name, include_children, 0 FROM roots
			UNION ALL
			SELECT v.share_id, n.id, v.owner_id, v.workspace_id, v.owner_name, v.include, v.depth+1
			FROM visible v JOIN public.mindmax_notes n ON n.parent_id=v.id AND n.owner_id=v.owner_id AND n.workspace_id=v.workspace_id
			WHERE v.include AND n.deleted_at IS NULL AND v.depth<64),
		top AS (SELECT DISTINCT ON (n.id) n.id, v.share_id, v.owner_name, ts_rank_cd(n.search_vector, q.query) AS rank
			FROM visible v JOIN public.mindmax_notes n ON n.id=v.id, q
			WHERE n.deleted_at IS NULL AND n.search_vector @@ q.query ORDER BY n.id, v.share_id)
		SELECT n.id::text, n.title, n.updated_at, top.rank, top.share_id::text, top.owner_name, `+headline+`
		FROM (SELECT * FROM top ORDER BY rank DESC LIMIT $4) top JOIN public.mindmax_notes n ON n.id=top.id, q`,
		p.UserID, pq, wq, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Result
	for rows.Next() {
		var r Result
		if err := rows.Scan(&r.NoteID, &r.Title, &r.UpdatedAt, &r.rank, &r.ShareID, &r.OwnerName, &r.Snippet); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ServeHTTP serves GET /api/v1/search?q=…&limit=…; wrap it with the session middleware.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	p, ok := identity.PrincipalFromContext(r.Context())
	if !ok {
		w.WriteHeader(401)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "Sign in to continue."})
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		w.WriteHeader(405)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "Method not allowed."})
		return
	}
	q := r.URL.Query().Get("q")
	if len(q) > 500 {
		q = q[:500]
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	results, err := h.Search(ctx, p, q, limit)
	if err != nil {
		w.WriteHeader(503)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "Search is unavailable. Try again."})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"results": results, "words": Words(q)})
}
