package vault

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/notes"
)

type folderActivity struct {
	Generation int64       `json:"generation"`
	Note       *notes.Note `json:"note,omitempty"`
	Removed    bool        `json:"removed,omitempty"`
}

// Activity carries outside changes even when local device storage is disabled.
// Its revision test is scoped to the selected note and the authenticated folder.
func Activity(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		p, ok := identity.PrincipalFromContext(r.Context())
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		query := r.URL.Query()
		id := strings.ToLower(query.Get("noteId"))
		var revision int64
		valid := len(query) == 0
		if id != "" && len(query) == 2 && len(query["noteId"]) == 1 && len(query["revision"]) == 1 {
			parsed, idErr := uuid.Parse(id)
			var revErr error
			revision, revErr = strconv.ParseInt(query.Get("revision"), 10, 64)
			valid = idErr == nil && parsed.String() == id && revErr == nil && revision > 0
		}
		if !valid {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var result folderActivity
		err := db.Read(r.Context(), func(tx *database.Tx) error {
			ctx := r.Context()
			err := tx.QueryRow(ctx, `SELECT outside_generation FROM mindmax_vault_config WHERE owner_id=? AND workspace_id=?`,
				p.UserID, p.WorkspaceID).Scan(&result.Generation)
			if err != nil || id == "" {
				return err
			}
			return readActivityNote(ctx, tx, p, id, revision, &result)
		})
		if errors.Is(err, database.ErrNoRows) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(result)
	}
}

func readActivityNote(ctx context.Context, tx *database.Tx, p identity.Principal, id string, revision int64, result *folderActivity) error {
	var n notes.Note
	var updated database.Time
	var content []byte
	var missing, trashed bool
	err := tx.QueryRow(ctx, `SELECT n.title,n.revision,n.updated_at,n.schema_version,n.content,v.is_read_only,
		v.disk_conflict,v.missing_path IS NOT NULL,n.deleted_at IS NOT NULL
		FROM mindmax_notes n JOIN mindmax_vault_notes v ON v.note_id=n.id
		WHERE n.id=? AND n.owner_id=? AND n.workspace_id=? AND v.outside_revision>?`,
		id, p.UserID, p.WorkspaceID, revision).Scan(&n.Title, &n.Revision, &updated, &n.SchemaVersion, &content, &n.ReadOnly, &n.DiskConflict, &missing, &trashed)
	if errors.Is(err, database.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if missing {
		result.Removed = true
		return nil
	}
	if !trashed {
		n.ID, n.UpdatedAt, n.Content, n.ChangedOnDisk = id, updated.Time, content, true
		result.Note = &n
	}
	return nil
}
