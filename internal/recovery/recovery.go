// Package recovery provides bounded previous content versions and reversible trash.
package recovery

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/grejojoby/mindmax/internal/attachments"
	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/meetings"
	"github.com/grejojoby/mindmax/internal/notes"
)

type Handler struct {
	pool  *database.DB
	files *attachments.Store
	audio *meetings.Store
}

func New(pool *database.DB) *Handler { return &Handler{pool: pool} }

type trashSummary struct {
	notes.Summary
	DeletedAt database.Time `json:"deletedAt"`
	// SubNotes went to the trash with it and come back with it.
	SubNotes int `json:"subNotes"`
}

func reply(w http.ResponseWriter, status int, v any) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int) {
	message := "Recovery is unavailable. Try again shortly."
	switch status {
	case 400:
		message = "Invalid recovery path or query."
	case 401:
		message = "Sign in to continue."
	case 404:
		message = "Note or version not found."
	case 409:
		message = "This note changed or the request identifier was already used."
	case 422:
		message = "Invalid or unsupported recovery request."
	case 405:
		message = "Method not allowed."
	}
	reply(w, status, map[string]string{"error": message})
}

const columns = `id,title,revision,updated_at,schema_version,content`

func scan(row *sql.Row) (notes.Note, error) {
	var n notes.Note
	var updated database.Time
	var content []byte
	err := row.Scan(&n.ID, &n.Title, &n.Revision, &updated, &n.SchemaVersion, &content)
	n.UpdatedAt, n.Content = updated.Time.UTC(), content
	return n, err
}
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	p, ok := identity.PrincipalFromContext(r.Context())
	if !ok {
		fail(w, 401)
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/api/v1/recovery/") {
		fail(w, 400)
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/recovery/"), "/")
	action, id := "", ""
	var revision int64
	if len(parts) == 1 && parts[0] == "trash" {
		action = "list-trash"
	} else if len(parts) == 2 && parts[0] == "trash" && (parts[1] == "purge-preview" || parts[1] == "empty") {
		action = "trash-" + parts[1]
	} else if len(parts) >= 2 && validUUID(parts[0]) {
		id = strings.ToLower(parts[0])
		action = parts[1]
		if action == "history" && len(parts) == 3 {
			var err error
			revision, err = strconv.ParseInt(parts[2], 10, 64)
			if err != nil || !positive(revision) {
				fail(w, 400)
				return
			}
		} else if len(parts) != 2 {
			fail(w, 400)
			return
		}
	} else {
		fail(w, 400)
		return
	}
	get := action == "history" || action == "list-trash" || action == "purge-preview" || action == "trash-purge-preview"
	if !get && action != "trash" && action != "restore-trash" && action != "restore-version" && action != "purge" && action != "trash-empty" {
		fail(w, 400)
		return
	}
	method := "POST"
	if get {
		method = "GET"
	}
	if r.Method != method {
		w.Header().Set("Allow", method)
		fail(w, 405)
		return
	}
	q, err := parseQuery(r, action)
	if err != nil || (revision > 0 && q != "") {
		fail(w, 400)
		return
	}
	var in mutationInput
	if !get {
		raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
		if e != nil {
			fail(w, 422)
			return
		}
		in, e = parseInput(raw, action)
		if e != nil {
			fail(w, 422)
			return
		}
	}
	if h.pool == nil {
		fail(w, 503)
		return
	}
	switch action {
	case "purge-preview", "trash-purge-preview":
		h.purgePreview(w, r, p, id)
	case "purge":
		h.purge(w, r, p, id, in)
	case "trash-empty":
		h.emptyTrash(w, r, p, in)
	default:
		if get {
			h.read(w, r, p, id, action, revision, q)
			return
		}
		h.mutate(w, r, p, id, action, in)
	}
}
func parseQuery(r *http.Request, action string) (string, error) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return "", err
	}
	if action == "list-trash" {
		if len(query) == 0 {
			return "", nil
		}
		if len(query) != 1 || len(query["cursor"]) != 1 || !validUUID(query.Get("cursor")) {
			return "", errors.New("query")
		}
		return strings.ToLower(query.Get("cursor")), nil
	}
	if action == "history" && len(query) == 1 && len(query["before"]) == 1 {
		before, err := strconv.ParseInt(query.Get("before"), 10, 64)
		if err == nil && positive(before) {
			return strconv.FormatInt(before, 10), nil
		}
	}
	if len(query) != 0 {
		return "", errors.New("query")
	}
	return "", nil
}
func (h *Handler) read(w http.ResponseWriter, r *http.Request, p identity.Principal, id, action string, revision int64, cursor string) {
	ctx := r.Context()
	if action == "list-trash" {
		var after any
		if cursor != "" {
			after = cursor
		}
		// Only the top of each trashed branch is listed; its sub-notes come back with it.
		rows, err := h.pool.Query(ctx, `SELECT n.id,n.title,n.revision,n.updated_at,n.deleted_at,
				(WITH RECURSIVE sub AS (SELECT c.id FROM mindmax_notes c WHERE c.parent_id=n.id AND c.deleted_at=n.deleted_at
					UNION SELECT c.id FROM mindmax_notes c JOIN sub ON c.parent_id=sub.id WHERE c.deleted_at=n.deleted_at) SELECT count(*) FROM sub)
			FROM mindmax_notes n WHERE n.owner_id=$1 AND n.workspace_id=$2 AND n.deleted_at IS NOT NULL AND ($3 IS NULL OR n.id>$3)
			AND NOT EXISTS(SELECT 1 FROM mindmax_vault_notes v WHERE v.note_id=n.id AND v.missing_path IS NOT NULL)
			AND NOT EXISTS(SELECT 1 FROM mindmax_notes p WHERE p.id=n.parent_id AND p.deleted_at IS NOT NULL)
			AND EXISTS(SELECT 1 FROM mindmax_memberships WHERE user_id=$1 AND workspace_id=$2) ORDER BY n.id LIMIT 51`, p.UserID, p.WorkspaceID, after)
		if err != nil {
			fail(w, 503)
			return
		}
		defer rows.Close()
		list := make([]trashSummary, 0)
		for rows.Next() {
			var n trashSummary
			var updated database.Time
			if rows.Scan(&n.ID, &n.Title, &n.Revision, &updated, &n.DeletedAt, &n.SubNotes) != nil {
				fail(w, 503)
				return
			}
			n.UpdatedAt = updated.Time.UTC()
			n.DeletedAt.Time = n.DeletedAt.Time.UTC()
			list = append(list, n)
		}
		if rows.Err() != nil {
			fail(w, 503)
			return
		}
		var next *string
		if len(list) > 50 {
			list = list[:50]
			next = &list[49].ID
		}
		reply(w, 200, map[string]any{"notes": list, "nextCursor": next})
		return
	}
	// Authorize within each history query so state/ownership never comes from IDs supplied by clients.
	auth := ` EXISTS(SELECT 1 FROM mindmax_notes n JOIN mindmax_memberships m ON m.user_id=n.owner_id AND m.workspace_id=n.workspace_id WHERE n.id=$1 AND n.owner_id=$2 AND n.workspace_id=$3 AND n.deleted_at IS NULL)`
	keep := `(COALESCE(captured_at,updated_at) > $5 OR NOT EXISTS(SELECT 1 FROM mindmax_vault_notes v WHERE v.note_id=$1))`
	expires := database.TS(time.Now().Add(-historyLifetime))
	if revision > 0 {
		n, err := scan(h.pool.QueryRow(ctx, `SELECT note_id,title,revision,updated_at,schema_version,content FROM mindmax_note_versions WHERE note_id=$1 AND owner_id=$2 AND workspace_id=$3 AND revision=$4 AND `+keep+` AND`+auth, id, p.UserID, p.WorkspaceID, revision, expires))
		if errors.Is(err, database.ErrNoRows) {
			fail(w, 404)
			return
		}
		if err != nil {
			fail(w, 503)
			return
		}
		reply(w, 200, map[string]any{"note": n})
		return
	}
	var exists bool
	if err := h.pool.QueryRow(ctx, `SELECT`+auth, id, p.UserID, p.WorkspaceID).Scan(&exists); err != nil {
		fail(w, 503)
		return
	}
	if !exists {
		fail(w, 404)
		return
	}
	var before any
	if cursor != "" {
		before, _ = strconv.ParseInt(cursor, 10, 64)
	}
	rows, err := h.pool.Query(ctx, `SELECT note_id,title,revision,updated_at,source FROM mindmax_note_versions
		WHERE note_id=$1 AND owner_id=$2 AND workspace_id=$3 AND ($4 IS NULL OR revision<$4) AND `+keep+` AND`+auth+
		` ORDER BY revision DESC LIMIT 21`, id, p.UserID, p.WorkspaceID, before, expires)
	if err != nil {
		fail(w, 503)
		return
	}
	defer rows.Close()
	type versionSummary struct {
		notes.Summary
		Source string `json:"source,omitempty"`
	}
	list := make([]versionSummary, 0)
	for rows.Next() {
		var n versionSummary
		var updated database.Time
		if rows.Scan(&n.ID, &n.Title, &n.Revision, &updated, &n.Source) != nil {
			fail(w, 503)
			return
		}
		n.UpdatedAt = updated.Time.UTC()
		list = append(list, n)
	}
	if rows.Err() != nil {
		fail(w, 503)
		return
	}
	out := map[string]any{"versions": list, "limit": 20}
	if len(list) > 20 {
		out["versions"], out["nextCursor"] = list[:20], list[19].Revision
	}
	reply(w, 200, out)
}
func (h *Handler) mutate(w http.ResponseWriter, r *http.Request, p identity.Principal, id, action string, in mutationInput) {
	ctx := r.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		fail(w, 503)
		return
	}
	defer tx.Rollback()
	var member string
	err = tx.QueryRow(ctx, `SELECT user_id FROM mindmax_memberships WHERE user_id=$1 AND workspace_id=$2`, p.UserID, p.WorkspaceID).Scan(&member)
	if errors.Is(err, database.ErrNoRows) {
		fail(w, 401)
		return
	}
	if err != nil {
		fail(w, 503)
		return
	}
	var n notes.Note
	var owner, workspace, mutation string
	var receipt []byte
	var deleted database.NullTime
	var updated database.Time
	var content []byte
	err = tx.QueryRow(ctx, `SELECT `+columns+`,owner_id,workspace_id,latest_mutation_id,latest_payload_hash,deleted_at FROM mindmax_notes WHERE id=$1
		AND NOT EXISTS(SELECT 1 FROM mindmax_vault_notes v WHERE v.note_id=mindmax_notes.id AND v.missing_path IS NOT NULL)`, id).Scan(&n.ID, &n.Title, &n.Revision, &updated, &n.SchemaVersion, &content, &owner, &workspace, &mutation, &receipt, &deleted)
	if errors.Is(err, database.ErrNoRows) || (err == nil && (owner != p.UserID || workspace != p.WorkspaceID)) {
		fail(w, 404)
		return
	}
	if err != nil {
		fail(w, 503)
		return
	}
	n.UpdatedAt, n.Content = updated.Time.UTC(), content
	hash := mutationHash(action, in)
	respond := func() {
		out := map[string]any{"note": n}
		if action == "trash" && deleted.Valid {
			out["deletedAt"] = deleted.Time.UTC()
		}
		reply(w, 200, out)
	}
	if mutation == in.MutationID {
		if !bytes.Equal(receipt, hash[:]) {
			fail(w, 409)
			return
		}
		respond()
		return
	}
	if n.Revision != in.ExpectedRevision {
		fail(w, 409)
		return
	}
	if (action == "restore-trash") != deleted.Valid {
		fail(w, 404)
		return
	}
	switch action {
	case "restore-version":
		old, e := scan(tx.QueryRow(ctx, `SELECT note_id,title,revision,updated_at,schema_version,content FROM mindmax_note_versions WHERE owner_id=$1 AND workspace_id=$2 AND note_id=$3 AND revision=$4
			AND (COALESCE(captured_at,updated_at) > $5 OR NOT EXISTS(SELECT 1 FROM mindmax_vault_notes WHERE note_id=$3))`, p.UserID, p.WorkspaceID, id, in.Revision, database.TS(time.Now().Add(-historyLifetime))))
		if errors.Is(e, database.ErrNoRows) {
			fail(w, 404)
			return
		}
		if e != nil {
			fail(w, 503)
			return
		}
		if notes.ValidateContent(old.Title, old.SchemaVersion, old.Content) != nil {
			fail(w, 422)
			return
		}
		if in.Block != nil {
			old, e = restoreBlock(n, old, *in.Block)
			if e != nil {
				fail(w, 422)
				return
			}
		}
		if notes.SnapshotPrevious(ctx, tx, id) != nil {
			fail(w, 503)
			return
		}
		n, err = scan(tx.QueryRow(ctx, `UPDATE mindmax_notes SET title=$2,schema_version=$3,content=$4,revision=revision+1,updated_at=mm_now(),latest_mutation_id=$5,latest_payload_hash=$6 WHERE id=$1 RETURNING `+columns, id, old.Title, old.SchemaVersion, string(old.Content), in.MutationID, hash[:]))
	case "trash":
		var at time.Time
		n, at, err = notes.Trash(ctx, tx, p.UserID, p.WorkspaceID, id, in.MutationID, hash[:])
		deleted = database.NullTime{Time: at, Valid: true}
	case "restore-trash":
		// Sub-notes trashed together with it come back in place under it.
		if _, err = notes.RestoreSubNotes(ctx, tx, p.UserID, p.WorkspaceID, id, deleted.Time); err != nil {
			break
		}
		n, err = scan(tx.QueryRow(ctx, `UPDATE mindmax_notes SET deleted_at=NULL,parent_id=NULL,favorite=0,last_viewed_at=NULL,revision=revision+1,updated_at=mm_now(),latest_mutation_id=$2,latest_payload_hash=$3 WHERE id=$1 RETURNING `+columns, id, in.MutationID, hash[:]))
	}
	if err == nil {
		err = tx.Commit()
	}
	var conflict *notes.FileConflict
	switch {
	case errors.As(err, &conflict):
		fail(w, 409)
		return
	case errors.Is(err, notes.ErrFileReadOnly):
		fail(w, 422)
		return
	case err != nil:
		fail(w, 503)
		return
	}
	n.UpdatedAt = n.UpdatedAt.UTC()
	respond()
}
