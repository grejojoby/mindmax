package syncfeed

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/notes"
)

var noteID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// State reads the latest owned note or its tombstone in one database snapshot.
// It allows an older feed event to reconcile safely when the note has since
// been trashed or restored. Tombstones deliberately contain no note content.
func (h *Handler) State(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		fail(w, 405, "Method not allowed.")
		return
	}
	p, ok := identity.PrincipalFromContext(r.Context())
	if !ok {
		fail(w, 401, "Sign in to continue.")
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/v1/sync/state/")
	if !strings.HasPrefix(r.URL.Path, "/api/v1/sync/state/") || !noteID.MatchString(id) || r.URL.RawQuery != "" {
		fail(w, 400, "Invalid note ID or query.")
		return
	}
	if h.db == nil {
		fail(w, 503, "Changes are unavailable. Try again shortly.")
		return
	}
	var revision int64
	var deleted bool
	var title sql.NullString
	var updated database.NullTime
	var version sql.NullInt32
	var content []byte
	err := h.db.QueryRow(r.Context(), `SELECT revision,deleted_at IS NOT NULL,CASE WHEN deleted_at IS NULL THEN title END,CASE WHEN deleted_at IS NULL THEN updated_at END,CASE WHEN deleted_at IS NULL THEN schema_version END,CASE WHEN deleted_at IS NULL THEN content END FROM mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND EXISTS(SELECT 1 FROM mindmax_memberships WHERE user_id=$2 AND workspace_id=$3)`, id, p.UserID, p.WorkspaceID).Scan(&revision, &deleted, &title, &updated, &version, &content)
	if errors.Is(err, database.ErrNoRows) {
		// A note deleted forever answers as a trash tombstone marked purged, so older clients treat it as trashed.
		err = h.db.QueryRow(r.Context(), `SELECT revision FROM mindmax_purged_notes WHERE note_id=$1 AND owner_id=$2 AND workspace_id=$3 AND EXISTS(SELECT 1 FROM mindmax_memberships WHERE user_id=$2 AND workspace_id=$3)`, id, p.UserID, p.WorkspaceID).Scan(&revision)
		if errors.Is(err, database.ErrNoRows) {
			fail(w, 404, "Note not found.")
			return
		}
		if err != nil {
			fail(w, 503, "Changes are unavailable. Try again shortly.")
			return
		}
		_ = json.NewEncoder(w).Encode(struct {
			Kind     string `json:"kind"`
			NoteID   string `json:"noteId"`
			Revision int64  `json:"revision"`
			Purged   bool   `json:"purged"`
		}{"trash", strings.ToLower(id), revision, true})
		return
	}
	if err != nil {
		fail(w, 503, "Changes are unavailable. Try again shortly.")
		return
	}
	if deleted {
		var outside bool
		_ = h.db.QueryRow(r.Context(), `SELECT missing_path IS NOT NULL FROM mindmax_vault_notes WHERE note_id=?`, id).Scan(&outside)
		_ = json.NewEncoder(w).Encode(struct {
			Kind     string `json:"kind"`
			NoteID   string `json:"noteId"`
			Revision int64  `json:"revision"`
			Outside  bool   `json:"outside,omitempty"`
		}{"trash", strings.ToLower(id), revision, outside})
		return
	}
	if !title.Valid || !updated.Valid || !version.Valid || !json.Valid(content) {
		fail(w, 503, "Changes are unavailable. Try again shortly.")
		return
	}
	note := notes.Note{Summary: notes.Summary{ID: strings.ToLower(id), Title: title.String, Revision: revision, UpdatedAt: updated.Time}, SchemaVersion: int(version.Int32), Content: json.RawMessage(content)}
	_ = h.db.QueryRow(r.Context(), `SELECT is_read_only,disk_conflict FROM mindmax_vault_notes WHERE note_id=?`, id).Scan(&note.ReadOnly, &note.DiskConflict)
	_ = json.NewEncoder(w).Encode(struct {
		Kind string     `json:"kind"`
		Note notes.Note `json:"note"`
	}{"upsert", note})
}
