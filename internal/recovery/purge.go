package recovery

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/grejojoby/mindmax/internal/attachments"
	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/meetings"
)

// trashedBranch selects a trashed note ($3) and every trashed note under it, for owner $1 and workspace $2.
const trashedBranch = `WITH RECURSIVE tb AS (SELECT t.id FROM mindmax_notes t WHERE t.id=$3 AND t.owner_id=$1 AND t.workspace_id=$2 AND t.deleted_at IS NOT NULL
	UNION SELECT c.id FROM mindmax_notes c JOIN tb ON c.parent_id=tb.id WHERE c.owner_id=$1 AND c.workspace_id=$2 AND c.deleted_at IS NOT NULL) SELECT id FROM tb`

// emptyBatch bounds one Empty trash request; the client repeats until nothing remains.
const emptyBatch = 50

// WithStores lets permanent deletion remove file and meeting audio bytes right after commit. Without them, bytes
// are left for `mindmax files-gc` and the meeting orphan sweep.
func (h *Handler) WithStores(files *attachments.Store, audio *meetings.Store) *Handler {
	h.files, h.audio = files, audio
	return h
}

// PurgePreview counts what deleting forever would remove; it never returns note content.
type PurgePreview struct {
	Versions   int64 `json:"versions"`
	Files      int64 `json:"files"`
	FileBytes  int64 `json:"fileBytes"`
	Meetings   int64 `json:"meetings"`
	AudioBytes int64 `json:"audioBytes"`
	Shares     int64 `json:"shares"`
}

// The counted notes are those selected by `where` over n (owner $1, workspace $2).
func previewSQL(where string) string {
	return `SELECT count(*),
		COALESCE(sum((SELECT count(*) FROM mindmax_note_versions v WHERE v.owner_id=n.owner_id AND v.workspace_id=n.workspace_id AND v.note_id=n.id)),0),
		COALESCE(sum((SELECT count(*) FROM mindmax_attachments a WHERE a.owner_id=n.owner_id AND a.workspace_id=n.workspace_id AND a.note_id=n.id)),0),
		COALESCE(sum((SELECT COALESCE(sum(a.size),0) FROM mindmax_attachments a WHERE a.owner_id=n.owner_id AND a.workspace_id=n.workspace_id AND a.note_id=n.id)),0),
		COALESCE(sum((SELECT count(*) FROM mindmax_meetings m WHERE m.owner_id=n.owner_id AND m.workspace_id=n.workspace_id AND m.note_id=n.id)),0),
		COALESCE(sum((SELECT COALESCE(sum(m.audio_bytes),0) FROM mindmax_meetings m WHERE m.owner_id=n.owner_id AND m.workspace_id=n.workspace_id AND m.note_id=n.id)),0),
		COALESCE(sum((SELECT count(*) FROM mindmax_shares s WHERE s.owner_id=n.owner_id AND s.workspace_id=n.workspace_id AND s.note_id=n.id AND s.revoked_at IS NULL)),0),
		max(n.deleted_at)
		FROM mindmax_notes n WHERE n.owner_id=$1 AND n.workspace_id=$2 AND n.deleted_at IS NOT NULL
		AND NOT EXISTS(SELECT 1 FROM mindmax_vault_notes v WHERE v.note_id=n.id AND v.missing_path IS NOT NULL) ` + where + `
		AND EXISTS(SELECT 1 FROM mindmax_memberships WHERE user_id=$1 AND workspace_id=$2)`
}

func (h *Handler) purgePreview(w http.ResponseWriter, r *http.Request, p identity.Principal, id string) {
	var count int64
	var out PurgePreview
	var newest database.NullTime
	where, args := "", []any{p.UserID, p.WorkspaceID}
	if id != "" {
		// The note and the sub-notes trashed with it (they are deleted with it).
		where, args = "AND n.id IN ("+trashedBranch+")", append(args, id)
	}
	err := h.pool.QueryRow(r.Context(), previewSQL(where), args...).Scan(&count, &out.Versions, &out.Files, &out.FileBytes, &out.Meetings, &out.AudioBytes, &out.Shares, &newest)
	if err != nil {
		fail(w, 503)
		return
	}
	if id != "" {
		if count < 1 {
			fail(w, 404)
			return
		}
		var n trashSummary
		var updated database.Time
		err = h.pool.QueryRow(r.Context(), `SELECT id,title,revision,updated_at,deleted_at FROM mindmax_notes WHERE id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NOT NULL
			AND NOT EXISTS(SELECT 1 FROM mindmax_vault_notes v WHERE v.note_id=mindmax_notes.id AND v.missing_path IS NOT NULL)`, id, p.UserID, p.WorkspaceID).Scan(&n.ID, &n.Title, &n.Revision, &updated, &n.DeletedAt)
		if errors.Is(err, database.ErrNoRows) {
			fail(w, 404)
			return
		}
		if err != nil {
			fail(w, 503)
			return
		}
		n.UpdatedAt, n.DeletedAt.Time = updated.Time.UTC(), n.DeletedAt.Time.UTC()
		reply(w, 200, map[string]any{"note": n, "preview": out, "notes": count})
		return
	}
	// asOf is the newest deletion time counted. Empty trash removes notes trashed at or before it, so a note moved
	// to trash after the dialog opened is not included.
	var asOf *string
	if newest.Valid {
		s := newest.Time.UTC().Format(time.RFC3339Nano)
		asOf = &s
	}
	reply(w, 200, map[string]any{"notes": count, "preview": out, "asOf": asOf})
}

// purgeNotes removes the notes and everything that belongs only to them inside tx, and records each note's purge.
// The caller holds the membership lock and has checked that every note is trashed and owned. It returns the bytes
// freed and a function that removes the files once tx has committed.
func (h *Handler) purgeNotes(ctx context.Context, tx *database.Tx, owner, workspace string, ids []string, mutation string, hash []byte) (int64, func(), error) {
	// Defensive: trash promotes children to root and moves into trash are refused, so no child should remain.
	// If one does, it moves to root rather than being deleted with its parent.
	if _, err := tx.Exec(ctx, `UPDATE mindmax_notes SET parent_id=NULL WHERE owner_id=$1 AND workspace_id=$2 AND parent_id IN (SELECT value FROM json_each($3)) AND id NOT IN (SELECT value FROM json_each($3))`, owner, workspace, database.JSONList(ids)); err != nil {
		return 0, nil, err
	}
	audio, _, audioBytes, err := meetings.PurgeNotes(ctx, tx, owner, workspace, ids)
	if err != nil {
		return 0, nil, err
	}
	files, _, fileBytes, err := attachments.PurgeNotes(ctx, tx, owner, workspace, ids)
	if err != nil {
		return 0, nil, err
	}
	steps := []string{
		`DELETE FROM mindmax_shares WHERE owner_id=$1 AND workspace_id=$2 AND note_id IN (SELECT value FROM json_each($3))`,
		`DELETE FROM mindmax_note_versions WHERE owner_id=$1 AND workspace_id=$2 AND note_id IN (SELECT value FROM json_each($3))`,
		`DELETE FROM mindmax_embedding_queue WHERE owner_id=$1 AND workspace_id=$2 AND note_id IN (SELECT value FROM json_each($3))`,
		`UPDATE mindmax_imports SET report_note_id=NULL WHERE owner_id=$1 AND workspace_id=$2 AND report_note_id IN (SELECT value FROM json_each($3))`,
		`UPDATE mindmax_import_items SET note_id=NULL WHERE import_id IN (SELECT id FROM mindmax_imports WHERE owner_id=$1 AND workspace_id=$2) AND note_id IN (SELECT value FROM json_each($3))`,
		`UPDATE mindmax_agent_runs SET context_note_id=NULL WHERE owner_id=$1 AND workspace_id=$2 AND context_note_id IN (SELECT value FROM json_each($3))`,
	}
	for _, q := range steps {
		if _, err = tx.Exec(ctx, q, owner, workspace, database.JSONList(ids)); err != nil {
			return 0, nil, err
		}
	}
	freed := audioBytes + fileBytes
	// One registry row per note: the final revision (the feed marker's), and the receipt for an exact retry.
	if _, err = tx.Exec(ctx, `INSERT INTO mindmax_purged_notes(owner_id,workspace_id,note_id,revision,mutation_id,payload_hash,freed_bytes)
		SELECT owner_id,workspace_id,id,revision+1,$4,$5,$6 FROM mindmax_notes WHERE owner_id=$1 AND workspace_id=$2 AND id IN (SELECT value FROM json_each($3))`,
		owner, workspace, database.JSONList(ids), mutation, hash, freed); err != nil {
		return 0, nil, err
	}
	// Semantic chunks cascade; the delete trigger records the purge marker in the change feed.
	tag, err := tx.Exec(ctx, `DELETE FROM mindmax_notes WHERE owner_id=$1 AND workspace_id=$2 AND id IN (SELECT value FROM json_each($3)) AND deleted_at IS NOT NULL`, owner, workspace, database.JSONList(ids))
	if err != nil {
		return 0, nil, err
	}
	if n, _ := tag.RowsAffected(); n != int64(len(ids)) {
		return 0, nil, errors.New("purge changed an unexpected number of notes")
	}
	return freed, func() { h.files.RemoveFiles(files); h.audio.RemoveAudio(audio) }, nil
}

func lockMembership(ctx context.Context, tx *database.Tx, p identity.Principal) (int, error) {
	var member string
	err := tx.QueryRow(ctx, `SELECT user_id FROM mindmax_memberships WHERE user_id=$1 AND workspace_id=$2`, p.UserID, p.WorkspaceID).Scan(&member)
	if errors.Is(err, database.ErrNoRows) {
		return 401, err
	}
	if err != nil {
		return 503, err
	}
	return 0, nil
}

func busy(w http.ResponseWriter) {
	reply(w, 409, map[string]string{"error": "A meeting in this note is being processed. Delete it forever when processing has finished.", "code": "meeting-busy"})
}

func (h *Handler) purge(w http.ResponseWriter, r *http.Request, p identity.Principal, id string, in mutationInput) {
	ctx := r.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		fail(w, 503)
		return
	}
	defer tx.Rollback()
	if status, err := lockMembership(ctx, tx, p); err != nil {
		fail(w, status)
		return
	}
	hash := mutationHash("purge", in)
	// An exact retry after the note is gone replays the recorded result.
	var mutation string
	var receipt []byte
	var freed int64
	err = tx.QueryRow(ctx, `SELECT mutation_id,payload_hash,freed_bytes FROM mindmax_purged_notes WHERE owner_id=$1 AND workspace_id=$2 AND note_id=$3`, p.UserID, p.WorkspaceID, id).Scan(&mutation, &receipt, &freed)
	if err == nil {
		if mutation == in.MutationID && bytes.Equal(receipt, hash[:]) {
			reply(w, 200, map[string]any{"noteId": id, "freedBytes": freed})
			return
		}
		fail(w, 404)
		return
	}
	if !errors.Is(err, database.ErrNoRows) {
		fail(w, 503)
		return
	}
	var owner, workspace string
	var revision int64
	var deleted database.NullTime
	err = tx.QueryRow(ctx, `SELECT owner_id,workspace_id,revision,deleted_at FROM mindmax_notes WHERE id=$1 AND NOT EXISTS(SELECT 1 FROM mindmax_vault_notes v WHERE v.note_id=mindmax_notes.id AND v.missing_path IS NOT NULL)`, id).Scan(&owner, &workspace, &revision, &deleted)
	if errors.Is(err, database.ErrNoRows) || (err == nil && (owner != p.UserID || workspace != p.WorkspaceID)) {
		fail(w, 404)
		return
	}
	if err != nil {
		fail(w, 503)
		return
	}
	if revision != in.ExpectedRevision {
		fail(w, 409)
		return
	}
	if !deleted.Valid {
		fail(w, 404)
		return
	}
	// The note goes with every sub-note in the trash under it.
	rows, err := tx.Query(ctx, `SELECT id FROM (`+trashedBranch+`)`, p.UserID, p.WorkspaceID, id)
	if err != nil {
		fail(w, 503)
		return
	}
	ids, err := database.Collect(rows, func(r *sql.Rows) (string, error) { var s string; return s, r.Scan(&s) })
	if err != nil || len(ids) == 0 {
		fail(w, 503)
		return
	}
	freed, cleanup, err := h.purgeNotes(ctx, tx, p.UserID, p.WorkspaceID, ids, in.MutationID, hash[:])
	if errors.Is(err, meetings.ErrPurgeBusy) {
		busy(w)
		return
	}
	if err != nil || tx.Commit() != nil {
		// An unknown commit outcome keeps every byte: the sweeps remove them later if the commit did happen.
		fail(w, 503)
		return
	}
	cleanup()
	reply(w, 200, map[string]any{"noteId": id, "freedBytes": freed})
}

func (h *Handler) emptyTrash(w http.ResponseWriter, r *http.Request, p identity.Principal, in mutationInput) {
	asOf, err := time.Parse(time.RFC3339Nano, in.AsOf)
	if err != nil {
		fail(w, 422)
		return
	}
	ctx := r.Context()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		fail(w, 503)
		return
	}
	defer tx.Rollback()
	if status, err := lockMembership(ctx, tx, p); err != nil {
		fail(w, status)
		return
	}
	hash := mutationHash("trash-empty", in)
	var receipt []byte
	var deleted int
	var freed int64
	var remaining bool
	err = tx.QueryRow(ctx, `SELECT payload_hash,deleted,freed_bytes,remaining FROM mindmax_trash_empty_receipts WHERE owner_id=$1 AND workspace_id=$2 AND mutation_id=$3`, p.UserID, p.WorkspaceID, in.MutationID).Scan(&receipt, &deleted, &freed, &remaining)
	if err == nil {
		if !bytes.Equal(receipt, hash[:]) {
			fail(w, 409)
			return
		}
		reply(w, 200, map[string]any{"deleted": deleted, "freedBytes": freed, "remaining": remaining})
		return
	}
	if !errors.Is(err, database.ErrNoRows) {
		fail(w, 503)
		return
	}
	rows, err := tx.Query(ctx, `SELECT id FROM mindmax_notes WHERE owner_id=$1 AND workspace_id=$2 AND deleted_at IS NOT NULL AND deleted_at<=$3 AND NOT EXISTS(SELECT 1 FROM mindmax_vault_notes v WHERE v.note_id=mindmax_notes.id AND v.missing_path IS NOT NULL) ORDER BY deleted_at,id LIMIT $4`, p.UserID, p.WorkspaceID, database.TS(asOf), emptyBatch+1)
	if err != nil {
		fail(w, 503)
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			break
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err != nil || rows.Err() != nil {
		fail(w, 503)
		return
	}
	remaining = len(ids) > emptyBatch
	if remaining {
		ids = ids[:emptyBatch]
	}
	cleanup := func() {}
	if len(ids) > 0 {
		freed, cleanup, err = h.purgeNotes(ctx, tx, p.UserID, p.WorkspaceID, ids, in.MutationID, hash[:])
		if errors.Is(err, meetings.ErrPurgeBusy) {
			busy(w)
			return
		}
		if err != nil {
			fail(w, 503)
			return
		}
	}
	if _, err = tx.Exec(ctx, `DELETE FROM mindmax_trash_empty_receipts WHERE owner_id=$1 AND workspace_id=$2 AND created_at<$3`, p.UserID, p.WorkspaceID, database.TS(time.Now().Add(-24*time.Hour))); err != nil {
		fail(w, 503)
		return
	}
	if _, err = tx.Exec(ctx, `INSERT INTO mindmax_trash_empty_receipts(owner_id,workspace_id,mutation_id,payload_hash,deleted,freed_bytes,remaining) VALUES($1,$2,$3,$4,$5,$6,$7)`, p.UserID, p.WorkspaceID, in.MutationID, hash[:], len(ids), freed, remaining); err != nil {
		fail(w, 503)
		return
	}
	if tx.Commit() != nil {
		fail(w, 503)
		return
	}
	cleanup()
	reply(w, 200, map[string]any{"deleted": len(ids), "freedBytes": freed, "remaining": remaining})
}
