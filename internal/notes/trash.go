package notes

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Trash moves a note and every note under it to the trash in the caller's transaction (review, 30 November 2026;
// before, direct sub-notes moved to the top level). All of them get the same deleted_at, which is how a restore finds
// the sub-notes that went with it. The note itself loses its place, favorite, Templates marker (D4) and recent entry; sub-notes keep their
// place under it. Every revision advances, so the change reaches the sync feed and stale editors cannot write. Callers
// hold the membership and note row locks and have checked ownership.
func Trash(ctx context.Context, tx pgx.Tx, owner, workspace, id, mutationID string, hash []byte) (Note, time.Time, error) {
	var n Note
	var deleted time.Time
	if err := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&deleted); err != nil {
		return n, deleted, err
	}
	if _, err := tx.Exec(ctx, `WITH RECURSIVE sub AS (
			SELECT id FROM public.mindmax_notes WHERE parent_id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at IS NULL
			UNION SELECT c.id FROM public.mindmax_notes c JOIN sub ON c.parent_id=sub.id WHERE c.owner_id=$2 AND c.workspace_id=$3 AND c.deleted_at IS NULL)
		UPDATE public.mindmax_notes SET deleted_at=$4,favorite=false,last_viewed_at=NULL,revision=revision+1,updated_at=clock_timestamp()
		WHERE id IN (SELECT id FROM sub)`, id, owner, workspace, deleted); err != nil {
		return n, deleted, err
	}
	err := tx.QueryRow(ctx, `UPDATE public.mindmax_notes SET deleted_at=$4,parent_id=NULL,favorite=false,is_templates=false,last_viewed_at=NULL,revision=revision+1,updated_at=clock_timestamp(),latest_mutation_id=$2,latest_payload_hash=$3 WHERE id=$1 RETURNING id::text,title,revision,updated_at,schema_version,content,deleted_at`, id, mutationID, hash, deleted).
		Scan(&n.ID, &n.Title, &n.Revision, &n.UpdatedAt, &n.SchemaVersion, &n.Content, &deleted)
	return n, deleted, err
}

// RestoreSubNotes brings back, in place, the sub-notes that were trashed together with note id at deletedAt. A
// sub-note trashed on its own earlier (another deleted_at) stays in the trash.
func RestoreSubNotes(ctx context.Context, tx pgx.Tx, owner, workspace, id string, deletedAt time.Time) (int64, error) {
	tag, err := tx.Exec(ctx, `WITH RECURSIVE sub AS (
			SELECT id FROM public.mindmax_notes WHERE parent_id=$1 AND owner_id=$2 AND workspace_id=$3 AND deleted_at=$4
			UNION SELECT c.id FROM public.mindmax_notes c JOIN sub ON c.parent_id=sub.id WHERE c.owner_id=$2 AND c.workspace_id=$3 AND c.deleted_at=$4)
		UPDATE public.mindmax_notes SET deleted_at=NULL,revision=revision+1,updated_at=clock_timestamp()
		WHERE id IN (SELECT id FROM sub)`, id, owner, workspace, deletedAt)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
