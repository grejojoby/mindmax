// Package search answers keyword searches over the notes a person may read (P3.2): their own live notes
// and notes live-shared with them (with sub-notes when the share includes them). It uses SQLite full
// text search (FTS5 tables kept by triggers): every typed word must match as a prefix in the
// language-neutral index, or the whole query must match the English (porter) stemmed index.
// Results carry a short snippet with the matched words marked.
package search

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/meetings"
	"github.com/grejojoby/mindmax/internal/semantic"
)

type Handler struct {
	Pool *database.DB
	// Meaning finds chunks by meaning (semantic.Retriever.Search); nil means keyword search only.
	Meaning func(ctx context.Context, p identity.Principal, q string, limit int) ([]semantic.Hit, error)
}

// Source cites the exact chunk of a note that matched a query by meaning.
type Source struct {
	ChunkIndex int     `json:"chunkIndex"`
	Text       string  `json:"text"`
	Score      float64 `json:"score"`
}

// rrfK is the reciprocal-rank-fusion constant: a note's merged score is the sum of 1/(rrfK+rank) over the
// keyword and meaning lists it appears in. 60 is the common default; it has not been tuned on real notes.
const rrfK = 60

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
	Match     string    `json:"match"`               // keyword, meaning or both
	File      string    `json:"file,omitempty"`      // L5: the matched words are in this attached file, not the note text
	Sources   []Source  `json:"sources,omitempty"`   // the chunks that matched by meaning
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

// quote makes one word a safe FTS5 string: it is quoted and any quote inside is doubled.
func quote(w string) string { return `"` + strings.ReplaceAll(w, `"`, `""`) + `"` }

// prefixQuery is an FTS5 expression that is safe by construction: only letters, marks and digits reach it,
// each as a quoted prefix term, all required.
func prefixQuery(words []string) string {
	parts := make([]string, len(words))
	for i, w := range words {
		parts[i] = quote(w) + "*"
	}
	return strings.Join(parts, " AND ")
}

// stemQuery requires every word, for the porter-stemmed (English) index.
func stemQuery(words []string) string {
	parts := make([]string, len(words))
	for i, w := range words {
		parts[i] = quote(w)
	}
	return strings.Join(parts, " AND ")
}

// noteMatches is a CTE pair (fm, best): every note matching the prefix query s or the stemmed query e, once, with
// its best bm25 (lower is better; the title weighs ten times the body) and the index it came from (0 simple, 1 stemmed).
func noteMatches(s, e string) string {
	return `fm AS (SELECT k.note_id AS id, bm25(mindmax_notes_fts, 10.0, 1.0) AS rank, 0 AS en
			FROM mindmax_notes_fts JOIN mindmax_notes_search_keys k ON k.id=mindmax_notes_fts.rowid WHERE mindmax_notes_fts MATCH ` + s + `
			UNION ALL SELECT k.note_id, bm25(mindmax_notes_fts_en, 10.0, 1.0), 1
			FROM mindmax_notes_fts_en JOIN mindmax_notes_search_keys k ON k.id=mindmax_notes_fts_en.rowid WHERE mindmax_notes_fts_en MATCH ` + e + `),
		best AS (SELECT id, rank, en FROM (SELECT id, rank, en, ROW_NUMBER() OVER (PARTITION BY id ORDER BY rank, en) AS rn FROM fm) WHERE rn=1)`
}

// noteSnippet is the body snippet, marked with chr(2)/chr(3), from the index the note matched in (top.en).
func noteSnippet(key, s, e string) string {
	return `CASE WHEN top.en=0 THEN (SELECT snippet(mindmax_notes_fts, 1, char(2), char(3), ' … ', 24) FROM mindmax_notes_fts WHERE rowid=` + key + ` AND mindmax_notes_fts MATCH ` + s + `)
			ELSE (SELECT snippet(mindmax_notes_fts_en, 1, char(2), char(3), ' … ', 24) FROM mindmax_notes_fts_en WHERE rowid=` + key + ` AND mindmax_notes_fts_en MATCH ` + e + `) END`
}

// projectBranch is a SELECT of the ids of a project (a column or placeholder) and every project under it, to depth 16.
func projectBranch(root string) string {
	return `WITH RECURSIVE branch(id,depth) AS (SELECT ` + root + `,0
		UNION ALL SELECT p.id,b.depth+1 FROM mindmax_projects p JOIN branch b ON p.parent_id=b.id WHERE b.depth<16) SELECT id FROM branch`
}

// Scope limits a search to one project (P7.4): "" searches everything the person may read, "none" their notes in no
// project, a project id that project's notes. A scoped search leaves out notes shared with the person.
type Scope struct{ Project string }

// condition is the SQL that keeps a note n in scope; $param holds the project id. Project ids are validated UUIDs.
func (s Scope) condition(param int) string {
	switch s.Project {
	case "":
		return "true"
	case "none":
		return "n.project_id IS NULL"
	}
	// A project's scope is its whole branch: searching a parent includes its sub-projects (nested projects, rule 2).
	return "n.project_id IN (" + projectBranch("$"+strconv.Itoa(param)) + ")"
}

func (s Scope) arg() any {
	if s.Project == "" || s.Project == "none" {
		return nil
	}
	return s.Project
}

// Search returns up to limit results, best first.
func (h *Handler) Search(ctx context.Context, p identity.Principal, raw string, limit int) ([]Result, error) {
	return h.SearchIn(ctx, p, raw, limit, Scope{})
}

// SearchIn is Search limited to a scope.
func (h *Handler) SearchIn(ctx context.Context, p identity.Principal, raw string, limit int, scope Scope) ([]Result, error) {
	words := Words(raw)
	if len(words) == 0 {
		return []Result{}, nil
	}
	if limit <= 0 || limit > maxLimit {
		limit = 20
	}
	pq, wq := prefixQuery(words), stemQuery(words)
	var out []Result

	// Own notes: rank first, then make snippets for the top rows only.
	rows, err := h.Pool.Query(ctx, `WITH `+noteMatches("$3", "$4")+`,
		top AS (SELECT n.id, -best.rank AS rank, best.en, n.updated_at FROM best JOIN mindmax_notes n ON n.id=best.id
			WHERE n.owner_id=$1 AND n.workspace_id=$2 AND n.deleted_at IS NULL AND `+scope.condition(6)+` AND ($6 IS NULL OR true)
			AND EXISTS(SELECT 1 FROM mindmax_memberships m WHERE m.user_id=$1 AND m.workspace_id=$2)
			ORDER BY rank DESC, n.updated_at DESC LIMIT $5)
		SELECT n.id, n.title, n.updated_at, top.rank, `+noteSnippet("k.id", "$3", "$4")+`
		FROM top JOIN mindmax_notes n ON n.id=top.id JOIN mindmax_notes_search_keys k ON k.note_id=n.id ORDER BY top.rank DESC, n.updated_at DESC`,
		p.UserID, p.WorkspaceID, pq, wq, limit, scope.arg())
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var r Result
		var at database.Time
		if err := rows.Scan(&r.NoteID, &r.Title, &at, &r.rank, &r.Snippet); err != nil {
			rows.Close()
			return nil, err
		}
		r.UpdatedAt = at.Time
		out = append(out, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	files, err := h.ownFiles(ctx, p, pq, wq, limit, scope)
	if err != nil {
		return nil, err
	}
	matched := map[string]bool{}
	for _, r := range out {
		matched[r.NoteID] = true
	}
	for _, r := range files {
		if !matched[r.NoteID] {
			matched[r.NoteID] = true
			out = append(out, r)
		}
	}

	// Notes shared with the person: live shares from active owners, the shared note and, when the share
	// includes them, its live descendants. Revoking a share removes them on the next search.
	if scope.Project == "" {
		shared, err := h.shared(ctx, p, pq, wq, limit)
		if err != nil {
			return nil, err
		}
		out = append(out, shared...)
		// Notes of projects shared with the person (P7.4); a note also reachable through a note share is listed once.
		granted, err := h.sharedProjects(ctx, p, pq, wq, limit)
		if err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		for _, r := range shared {
			seen[r.NoteID] = true
		}
		for _, r := range granted {
			if !seen[r.NoteID] {
				out = append(out, r)
			}
		}
	}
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

// ownFiles finds the person's own live notes whose attached files contain the words (L5 stage 1; text extracted on
// this server, migration 0032). A file match ranks a little below the same match in note text, and its snippet
// comes from the file. Files of notes shared with the person are not searched yet.
func (h *Handler) ownFiles(ctx context.Context, p identity.Principal, pq, wq string, limit int, scope Scope) ([]Result, error) {
	rows, err := h.Pool.Query(ctx, `WITH fm AS (SELECT k.attachment_id AS aid, bm25(mindmax_attachment_text_fts) AS rank, 0 AS en
			FROM mindmax_attachment_text_fts JOIN mindmax_attachment_text_search_keys k ON k.id=mindmax_attachment_text_fts.rowid WHERE mindmax_attachment_text_fts MATCH $3
			UNION ALL SELECT k.attachment_id, bm25(mindmax_attachment_text_fts_en), 1
			FROM mindmax_attachment_text_fts_en JOIN mindmax_attachment_text_search_keys k ON k.id=mindmax_attachment_text_fts_en.rowid WHERE mindmax_attachment_text_fts_en MATCH $4),
		fbest AS (SELECT aid, rank, en FROM (SELECT aid, rank, en, ROW_NUMBER() OVER (PARTITION BY aid ORDER BY rank, en) AS rn FROM fm) WHERE rn=1),
		top AS (SELECT note_id, name, attachment_id, rank, en FROM (
			SELECT a.note_id, a.name, t.attachment_id, -f.rank AS rank, f.en, ROW_NUMBER() OVER (PARTITION BY a.note_id ORDER BY f.rank) AS rn
			FROM fbest f JOIN mindmax_attachment_text t ON t.attachment_id=f.aid JOIN mindmax_attachments a ON a.id=t.attachment_id
			JOIN mindmax_notes n ON n.id=a.note_id AND n.owner_id=t.owner_id AND n.workspace_id=t.workspace_id
			WHERE t.owner_id=$1 AND t.workspace_id=$2 AND t.status='indexed' AND n.deleted_at IS NULL AND `+scope.condition(6)+` AND ($6 IS NULL OR true)
			AND EXISTS(SELECT 1 FROM mindmax_memberships m WHERE m.user_id=$1 AND m.workspace_id=$2)) WHERE rn=1),
		best AS (SELECT * FROM top ORDER BY rank DESC LIMIT $5)
		SELECT n.id, n.title, n.updated_at, best.rank*0.8, best.name,
			CASE WHEN best.en=0 THEN (SELECT snippet(mindmax_attachment_text_fts, 0, char(2), char(3), ' … ', 24) FROM mindmax_attachment_text_fts WHERE rowid=k.id AND mindmax_attachment_text_fts MATCH $3)
			ELSE (SELECT snippet(mindmax_attachment_text_fts_en, 0, char(2), char(3), ' … ', 24) FROM mindmax_attachment_text_fts_en WHERE rowid=k.id AND mindmax_attachment_text_fts_en MATCH $4) END
		FROM best JOIN mindmax_notes n ON n.id=best.note_id JOIN mindmax_attachment_text_search_keys k ON k.attachment_id=best.attachment_id
		ORDER BY best.rank DESC, n.updated_at DESC`,
		p.UserID, p.WorkspaceID, pq, wq, limit, scope.arg())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Result
	for rows.Next() {
		var r Result
		var at database.Time
		if err := rows.Scan(&r.NoteID, &r.Title, &at, &r.rank, &r.File, &r.Snippet); err != nil {
			return nil, err
		}
		r.UpdatedAt = at.Time
		out = append(out, r)
	}
	return out, rows.Err()
}

func (h *Handler) shared(ctx context.Context, p identity.Principal, pq, wq string, limit int) ([]Result, error) {
	rows, err := h.Pool.Query(ctx, `WITH RECURSIVE roots AS (SELECT s.id AS share_id, s.note_id, s.owner_id, s.workspace_id, s.include_children, u.name AS owner_name
			FROM mindmax_shares s JOIN mindmax_users u ON u.id=s.owner_id
			JOIN mindmax_notes r ON r.id=s.note_id AND r.owner_id=s.owner_id AND r.workspace_id=s.workspace_id
			WHERE s.recipient_id=$1 AND s.revoked_at IS NULL AND u.disabled_at IS NULL AND r.deleted_at IS NULL),
		visible(share_id, id, owner_id, workspace_id, owner_name, include, depth) AS (
			SELECT share_id, note_id, owner_id, workspace_id, owner_name, include_children, 0 FROM roots
			UNION ALL
			SELECT v.share_id, n.id, v.owner_id, v.workspace_id, v.owner_name, v.include, v.depth+1
			FROM visible v JOIN mindmax_notes n ON n.parent_id=v.id AND n.owner_id=v.owner_id AND n.workspace_id=v.workspace_id
			WHERE v.include AND n.deleted_at IS NULL AND v.depth<64),
		`+noteMatches("$2", "$3")+`,
		top AS (SELECT id, share_id, owner_name, rank, en FROM (
			SELECT n.id, v.share_id, v.owner_name, -b.rank AS rank, b.en, ROW_NUMBER() OVER (PARTITION BY n.id ORDER BY v.share_id) AS rn
			FROM visible v JOIN mindmax_notes n ON n.id=v.id JOIN best b ON b.id=n.id WHERE n.deleted_at IS NULL) WHERE rn=1)
		SELECT n.id, n.title, n.updated_at, top.rank, top.share_id, top.owner_name, `+noteSnippet("k.id", "$2", "$3")+`
		FROM (SELECT * FROM top ORDER BY rank DESC LIMIT $4) top JOIN mindmax_notes n ON n.id=top.id JOIN mindmax_notes_search_keys k ON k.note_id=n.id`,
		p.UserID, pq, wq, limit)
	if err != nil {
		return nil, err
	}
	return scanShared(rows)
}

// sharedProjects finds live notes of projects shared with the person through live grants from active owners.
func (h *Handler) sharedProjects(ctx context.Context, p identity.Principal, pq, wq string, limit int) ([]Result, error) {
	rows, err := h.Pool.Query(ctx, `WITH g AS (SELECT s.id AS share_id, s.project_id, s.owner_id, s.workspace_id, u.name AS owner_name
			FROM mindmax_project_shares s JOIN mindmax_users u ON u.id=s.owner_id
			WHERE s.recipient_id=$1 AND s.revoked_at IS NULL AND u.disabled_at IS NULL),
		`+noteMatches("$2", "$3")+`,
		top AS (SELECT id, share_id, owner_name, rank, en FROM (
			SELECT n.id, g.share_id, g.owner_name, -b.rank AS rank, b.en, ROW_NUMBER() OVER (PARTITION BY n.id ORDER BY g.share_id) AS rn
			FROM g JOIN mindmax_notes n ON n.project_id IN (`+projectBranch("g.project_id")+`) AND n.owner_id=g.owner_id AND n.workspace_id=g.workspace_id
			JOIN best b ON b.id=n.id WHERE n.deleted_at IS NULL) WHERE rn=1)
		SELECT n.id, n.title, n.updated_at, top.rank, top.share_id, top.owner_name, `+noteSnippet("k.id", "$2", "$3")+`
		FROM (SELECT * FROM top ORDER BY rank DESC LIMIT $4) top JOIN mindmax_notes n ON n.id=top.id JOIN mindmax_notes_search_keys k ON k.note_id=n.id`,
		p.UserID, pq, wq, limit)
	if err != nil {
		return nil, err
	}
	return scanShared(rows)
}

func scanShared(rows *sql.Rows) ([]Result, error) {
	defer rows.Close()
	var out []Result
	for rows.Next() {
		var r Result
		var at database.Time
		if err := rows.Scan(&r.NoteID, &r.Title, &at, &r.rank, &r.ShareID, &r.OwnerName, &r.Snippet); err != nil {
			return nil, err
		}
		r.UpdatedAt = at.Time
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
	var scope Scope
	if project := r.URL.Query().Get("project"); project != "" {
		project = strings.ToLower(project)
		if project != "none" && !validProject(project) {
			w.WriteHeader(400)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "Invalid project."})
			return
		}
		scope.Project = project
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	results, err := h.SearchIn(ctx, p, q, limit, scope)
	if err != nil {
		w.WriteHeader(503)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "Search is unavailable. Try again."})
		return
	}
	for i := range results {
		results[i].Match = "keyword"
	}
	out := map[string]any{"results": results, "words": Words(q)}
	if r.URL.Query().Get("mode") == "meaning" {
		merged, status := h.withMeaning(r.Context(), p, q, results, limit, scope)
		out["results"], out["meaning"] = merged, status
	}
	_ = json.NewEncoder(w).Encode(out)
}

// MeaningStatus says whether meaning search contributed, and if not, why (keyword results are always returned).
type MeaningStatus struct {
	Status string `json:"status"` // used, off or unavailable
	Reason string `json:"reason,omitempty"`
}

// withMeaning merges keyword results with notes found by meaning (reciprocal rank fusion). Any failure falls back to
// the keyword results with a reason.
func (h *Handler) withMeaning(parent context.Context, p identity.Principal, q string, keyword []Result, limit int, scope Scope) ([]Result, MeaningStatus) {
	if h.Meaning == nil {
		return keyword, MeaningStatus{"unavailable", "Meaning search is not set up on this server."}
	}
	if limit <= 0 || limit > maxLimit {
		limit = 20
	}
	ctx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()
	hits, err := h.Meaning(ctx, p, strings.TrimSpace(q), limit*3)
	if err != nil {
		switch {
		case meetings.ErrorCode(err) == "consent_required":
			return keyword, MeaningStatus{"off", "Meaning search is off. Allow note text for embeddings in AI settings."}
		case meetings.ErrorCode(err) == "not_configured":
			return keyword, MeaningStatus{"off", "Set an embedding model and key in AI settings to search by meaning."}
		case meetings.ErrorCode(err) == "budget_exceeded":
			return keyword, MeaningStatus{"unavailable", "This month's embedding budget is used up."}
		case err == semantic.ErrTooMany:
			return keyword, MeaningStatus{"unavailable", "There are too many notes for meaning search on this server yet."}
		}
		return keyword, MeaningStatus{"unavailable", "Meaning search could not reach the provider. Showing keyword results."}
	}
	// A scoped search keeps only hits on notes in scope.
	if scope.Project != "" && len(hits) > 0 {
		ids := make([]string, 0, len(hits))
		for _, hit := range hits {
			ids = append(ids, hit.NoteID)
		}
		rows, err := h.Pool.Query(ctx, `SELECT n.id FROM mindmax_notes n WHERE n.id IN (SELECT value FROM json_each($1)) AND n.owner_id=$2 AND n.workspace_id=$3 AND `+scope.condition(4)+` AND ($4 IS NULL OR true)`, database.JSONList(ids), p.UserID, p.WorkspaceID, scope.arg())
		if err != nil {
			return keyword, MeaningStatus{"unavailable", "Meaning search could not reach the provider. Showing keyword results."}
		}
		in := map[string]bool{}
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				in[id] = true
			}
		}
		rows.Close()
		kept := hits[:0]
		for _, hit := range hits {
			if in[hit.NoteID] {
				kept = append(kept, hit)
			}
		}
		hits = kept
	}
	// Best chunk rank per note, and every matching chunk as a source.
	type entry struct {
		res          Result
		kRank, mRank int
		sources      []Source
	}
	byNote := map[string]*entry{}
	var order []string
	for i, r := range keyword {
		if r.ShareID != "" {
			continue // shared notes are merged below as keyword-only
		}
		byNote[r.NoteID] = &entry{res: r, kRank: i + 1}
		order = append(order, r.NoteID)
	}
	var missing []string
	rank := 0
	for _, hit := range hits {
		e := byNote[hit.NoteID]
		if e == nil {
			e = &entry{res: Result{NoteID: hit.NoteID}}
			byNote[hit.NoteID] = e
			order = append(order, hit.NoteID)
			missing = append(missing, hit.NoteID)
		}
		if e.mRank == 0 {
			rank++
			e.mRank = rank
		}
		if len(e.sources) < 3 {
			text := hit.Text
			if r := []rune(text); len(r) > 280 {
				text = string(r[:280]) + "…"
			}
			e.sources = append(e.sources, Source{ChunkIndex: hit.ChunkIndex, Text: text, Score: hit.Score})
		}
	}
	if len(missing) > 0 {
		rows, err := h.Pool.Query(ctx, `SELECT id,title,updated_at FROM mindmax_notes WHERE id IN (SELECT value FROM json_each($1)) AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL`, database.JSONList(missing), p.UserID, p.WorkspaceID)
		if err == nil {
			for rows.Next() {
				var id, title string
				var at database.Time
				if rows.Scan(&id, &title, &at) == nil {
					byNote[id].res.Title, byNote[id].res.UpdatedAt = title, at.Time
				}
			}
			rows.Close()
		}
	}
	var out []Result
	for _, id := range order {
		e := byNote[id]
		if e.res.Title == "" && e.kRank == 0 && e.res.UpdatedAt.IsZero() {
			continue // vanished meanwhile
		}
		score := 0.0
		if e.kRank > 0 {
			score += 1 / float64(rrfK+e.kRank)
		}
		if e.mRank > 0 {
			score += 1 / float64(rrfK+e.mRank)
		}
		r := e.res
		r.rank, r.Sources = score, e.sources
		switch {
		case e.kRank > 0 && e.mRank > 0:
			r.Match = "both"
		case e.mRank > 0:
			r.Match = "meaning"
		default:
			r.Match = "keyword"
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].rank > out[j].rank })
	for _, r := range keyword {
		if r.ShareID != "" {
			out = append(out, r)
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, MeaningStatus{Status: "used"}
}

func validProject(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch {
		case i == 8 || i == 13 || i == 18 || i == 23:
			if c != '-' {
				return false
			}
		case !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f'):
			return false
		}
	}
	return true
}
