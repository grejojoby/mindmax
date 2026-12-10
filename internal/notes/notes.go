// Package notes stores bounded, versioned editor documents for a session owner.
package notes

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
)

type Handler struct {
	pool               *database.DB
	acceptFileConflict func(context.Context, identity.Principal, *FileConflict) (Note, error)
}

func New(pool *database.DB) *Handler { return &Handler{pool: pool} }

func (h *Handler) WithFileConflicts(accept func(context.Context, identity.Principal, *FileConflict) (Note, error)) *Handler {
	h.acceptFileConflict = accept
	return h
}

type Summary struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Revision  int64     `json:"revision"`
	UpdatedAt time.Time `json:"updatedAt"`
}
type Note struct {
	Summary
	SchemaVersion     int             `json:"schemaVersion"`
	Content           json.RawMessage `json:"content"`
	ReadOnly          bool            `json:"readOnly,omitempty"`
	FileConflictDraft string          `json:"fileConflictDraft,omitempty"`
	DiskConflict      string          `json:"diskConflict,omitempty"`
	ChangedOnDisk     bool            `json:"changedOnDisk,omitempty"`
}

type FileConflict struct {
	ID, Draft string
	Cause     error
}

func (c *FileConflict) Error() string { return "the note file changed on disk" }
func (c *FileConflict) Unwrap() error { return c.Cause }

var ErrFileReadOnly = errors.New("the note file is read-only")

type saveInput struct {
	MutationID       string          `json:"mutationId"`
	ExpectedRevision int64           `json:"expectedRevision"`
	Title            string          `json:"title"`
	SchemaVersion    int             `json:"schemaVersion"`
	Content          json.RawMessage `json:"content"`
	// ProjectID (P7.1) places a new note in one of the person's active projects; it is ignored for an existing note
	// and an unknown or archived project leaves the note in no project. Omitted, the request hashes as before.
	ProjectID *string `json:"projectId,omitempty"`
	// Templates (D4) marks a new top-level note as the member's Templates note; it is ignored for an existing note and
	// when another note is already marked. Omitted, the request hashes as before.
	Templates *bool `json:"templates,omitempty"`
}

func reply(w http.ResponseWriter, status int, v any) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func failure(w http.ResponseWriter, status int, message string) {
	reply(w, status, map[string]string{"error": message})
}
func unavailable(w http.ResponseWriter) { failure(w, 503, "Notes are unavailable. Try again shortly.") }
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	p, ok := identity.PrincipalFromContext(r.Context())
	if !ok {
		failure(w, 401, "Sign in to continue.")
		return
	}
	base := r.URL.Path == "/api/v1/notes"
	id := strings.TrimPrefix(r.URL.Path, "/api/v1/notes/")
	if !base && (!strings.HasPrefix(r.URL.Path, "/api/v1/notes/") || !validUUID(id)) {
		failure(w, 400, "Invalid note ID.")
		return
	}
	if (base && r.Method != "GET") || (!base && r.Method != "GET" && r.Method != "PUT") {
		if base {
			w.Header().Set("Allow", "GET")
		} else {
			w.Header().Set("Allow", "GET, PUT")
		}
		failure(w, 405, "Method not allowed.")
		return
	}
	if base {
		q := r.URL.Query()
		cursor := q.Get("cursor")
		if (cursor != "" && !validUUID(cursor)) || len(q["cursor"]) > 1 {
			failure(w, 400, "Invalid note cursor.")
			return
		}
		if h.pool == nil {
			unavailable(w)
			return
		}
		h.list(w, r, p, cursor)
		return
	}
	if r.Method == "GET" {
		if h.pool == nil {
			unavailable(w)
			return
		}
		h.get(w, r, p, id)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxContentBytes))
	if err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			failure(w, 413, "Note exceeds the request limit.")
		} else {
			failure(w, 422, "Invalid note request.")
		}
		return
	}
	var fields map[string]json.RawMessage
	if strictJSON(raw, &fields) != nil {
		failure(w, 422, "Invalid note request.")
		return
	}
	for _, key := range []string{"mutationId", "expectedRevision", "title", "schemaVersion", "content"} {
		if value, ok := fields[key]; !ok || string(value) == "null" {
			failure(w, 422, "Missing note fields.")
			return
		}
	}
	var in saveInput
	if strictJSON(raw, &in) != nil || !validUUID(in.MutationID) || in.ExpectedRevision < 0 || in.ExpectedRevision >= 9007199254740991 || !utf8.ValidString(in.Title) || strings.ContainsRune(in.Title, 0) || utf8.RuneCountInString(in.Title) > 300 || !documentMatchesSchema(in.Content, in.SchemaVersion) {
		failure(w, 422, "The note contains invalid or unsupported content.")
		return
	}
	// Decode and re-encode JSON so insignificant whitespace and object key order do
	// not turn a transport retry into a different mutation payload.
	var content any
	_ = json.Unmarshal(in.Content, &content)
	in.Content, _ = json.Marshal(content)
	in.MutationID = strings.ToLower(in.MutationID)
	if in.ProjectID != nil {
		if !validUUID(*in.ProjectID) {
			failure(w, 422, "The note contains invalid or unsupported content.")
			return
		}
		lower := strings.ToLower(*in.ProjectID)
		in.ProjectID = &lower
	}
	canonical, _ := json.Marshal(in)
	hash := sha256.Sum256(canonical)
	if h.pool == nil {
		unavailable(w)
		return
	}
	h.save(w, r, p, strings.ToLower(id), in, hash[:])
}

const noteColumns = `id,title,revision,updated_at,schema_version,content`

func scanNote(row interface{ Scan(...any) error }) (Note, error) {
	var n Note
	var updated database.Time
	var content []byte
	err := row.Scan(&n.ID, &n.Title, &n.Revision, &updated, &n.SchemaVersion, &content)
	n.UpdatedAt = updated.Time.UTC()
	n.Content = content
	return n, err
}
func (h *Handler) get(w http.ResponseWriter, r *http.Request, p identity.Principal, id string) {
	n, err := scanNote(h.pool.QueryRow(r.Context(), `SELECT `+noteColumns+` FROM mindmax_notes n WHERE deleted_at IS NULL AND id=$1 AND owner_id=$2 AND workspace_id=$3 AND EXISTS(SELECT 1 FROM mindmax_memberships m WHERE m.user_id=$2 AND m.workspace_id=$3)`, id, p.UserID, p.WorkspaceID))
	if errors.Is(err, database.ErrNoRows) {
		failure(w, 404, "Note not found.")
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	_ = h.pool.QueryRow(r.Context(), `SELECT is_read_only,disk_conflict FROM mindmax_vault_notes WHERE note_id=?`, id).Scan(&n.ReadOnly, &n.DiskConflict)
	// L3: name the last editor when someone with an edit share saved the latest revision.
	var editor string
	if h.pool.QueryRow(r.Context(), `SELECT u.name FROM mindmax_notes n JOIN mindmax_users u ON u.id=n.edited_by WHERE n.id=$1`, id).Scan(&editor) == nil && editor != "" {
		reply(w, 200, map[string]any{"note": n, "lastEditedBy": editor})
		return
	}
	reply(w, 200, map[string]any{"note": n})
}
func (h *Handler) list(w http.ResponseWriter, r *http.Request, p identity.Principal, cursor string) {
	var after any
	if cursor != "" {
		after = cursor
	}
	rows, err := h.pool.Query(r.Context(), `SELECT id,title,revision,updated_at FROM mindmax_notes n WHERE deleted_at IS NULL AND owner_id=$1 AND workspace_id=$2 AND ($3 IS NULL OR id>$3) AND EXISTS(SELECT 1 FROM mindmax_memberships m WHERE m.user_id=$1 AND m.workspace_id=$2) ORDER BY id LIMIT 51`, p.UserID, p.WorkspaceID, after)
	if err != nil {
		unavailable(w)
		return
	}
	defer rows.Close()
	notes := make([]Summary, 0, 50)
	for rows.Next() {
		var n Summary
		var updated database.Time
		if rows.Scan(&n.ID, &n.Title, &n.Revision, &updated) != nil {
			unavailable(w)
			return
		}
		n.UpdatedAt = updated.Time.UTC()
		notes = append(notes, n)
	}
	if rows.Err() != nil {
		unavailable(w)
		return
	}
	var next *string
	if len(notes) > 50 {
		notes = notes[:50]
		last := notes[49].ID
		next = &last
	}
	reply(w, 200, map[string]any{"notes": notes, "nextCursor": next})
}
func (h *Handler) save(w http.ResponseWriter, r *http.Request, p identity.Principal, id string, in saveInput, hash []byte) {
	ctx := r.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback()
	// The single writer serialises creation, updates and membership deletion, so the
	// membership check needs no row lock.
	var member string
	err = tx.QueryRow(ctx, `SELECT user_id FROM mindmax_memberships WHERE user_id=$1 AND workspace_id=$2`, p.UserID, p.WorkspaceID).Scan(&member)
	if errors.Is(err, database.ErrNoRows) {
		failure(w, 401, "Your session has expired. Sign in again.")
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	var n Note
	var owner, workspace, mutation string
	var receipt, content []byte
	var updated database.Time
	var deleted database.NullTime
	err = tx.QueryRow(ctx, `SELECT `+noteColumns+`,owner_id,workspace_id,latest_mutation_id,latest_payload_hash,deleted_at FROM mindmax_notes WHERE id=$1`, id).Scan(&n.ID, &n.Title, &n.Revision, &updated, &n.SchemaVersion, &content, &owner, &workspace, &mutation, &receipt, &deleted)
	if err != nil && !errors.Is(err, database.ErrNoRows) {
		unavailable(w)
		return
	}
	if err == nil {
		n.UpdatedAt = updated.Time.UTC()
		n.Content = content
		if owner != p.UserID || workspace != p.WorkspaceID {
			failure(w, 404, "Note not found.")
			return
		}
		if deleted.Valid {
			failure(w, 404, "Note not found.")
			return
		}
		if mutation == in.MutationID {
			if !bytes.Equal(receipt, hash) {
				failure(w, 409, "This save identifier was already used for different content.")
				return
			}
			reply(w, 200, map[string]any{"note": n})
			return
		}
		if n.Revision != in.ExpectedRevision {
			_ = tx.QueryRow(ctx, `SELECT is_read_only,disk_conflict,outside_revision>? FROM mindmax_vault_notes WHERE note_id=?`, in.ExpectedRevision, id).
				Scan(&n.ReadOnly, &n.DiskConflict, &n.ChangedOnDisk)
			reply(w, 409, map[string]any{"error": "The server has a newer version of this note.", "note": n})
			return
		}
		if SnapshotPrevious(ctx, tx, id) != nil {
			unavailable(w)
			return
		}
		n, err = scanNote(tx.QueryRow(ctx, `UPDATE mindmax_notes SET title=$2,schema_version=$3,content=$4,revision=revision+1,updated_at=mm_now(),latest_mutation_id=$5,latest_payload_hash=$6 WHERE id=$1 RETURNING `+noteColumns, id, in.Title, in.SchemaVersion, string(in.Content), in.MutationID, hash))
	} else {
		if in.ExpectedRevision != 0 {
			failure(w, 404, "Note not found.")
			return
		}
		templates := in.Templates != nil && *in.Templates
		n, err = scanNote(tx.QueryRow(ctx, `INSERT INTO mindmax_notes(id,owner_id,workspace_id,title,schema_version,content,revision,latest_mutation_id,latest_payload_hash,project_id,is_templates)
			SELECT $1,$2,$3,$4,$5,$6,1,$7,$8,(SELECT id FROM mindmax_projects WHERE id=$9 AND owner_id=$2 AND workspace_id=$3 AND archived_at IS NULL),
				($10 AND NOT EXISTS(SELECT 1 FROM mindmax_notes o WHERE o.owner_id=$2 AND o.workspace_id=$3 AND o.is_templates))
			-- A note deleted forever is never re-created by a late retry of its original create (R1.1).
			WHERE NOT EXISTS(SELECT 1 FROM mindmax_purged_notes WHERE owner_id=$2 AND workspace_id=$3 AND note_id=$1)
			ON CONFLICT(id) DO NOTHING RETURNING `+noteColumns, id, p.UserID, p.WorkspaceID, in.Title, in.SchemaVersion, string(in.Content), in.MutationID, hash, in.ProjectID, templates))
		if errors.Is(err, database.ErrNoRows) {
			failure(w, 404, "Note not found.")
			return
		}
	}
	if err == nil {
		err = tx.Commit()
	}
	var disk *FileConflict
	if errors.As(err, &disk) && disk.ID == id && h.acceptFileConflict != nil {
		outside, acceptErr := h.acceptFileConflict(ctx, p, disk)
		if errors.Is(acceptErr, database.ErrNoRows) {
			failure(w, 404, "The Markdown file is missing. Your draft is in the notes folder's conflict directory.")
			return
		}
		if acceptErr == nil {
			reply(w, 409, map[string]any{"error": "This Markdown file changed on disk.", "note": outside})
			return
		}
	}
	if errors.Is(err, ErrFileReadOnly) {
		failure(w, 422, "This Markdown file is read-only.")
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	reply(w, 200, map[string]any{"note": n})
}

// documentMatchesSchema reports whether content is valid and the stated schema
// version is exactly the one its nodes require.
func documentMatchesSchema(content json.RawMessage, stated int) bool {
	required, err := documentSchema(content)
	return err == nil && required == stated
}
