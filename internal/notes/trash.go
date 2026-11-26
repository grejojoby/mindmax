package notes

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Trash moves a note to the trash in the caller's transaction, as the Trash action does: its direct sub-notes move to
// the top level, and the note loses its place, favorite and recent entry. The revision advances and the change
// reaches the sync feed. Callers hold the membership and note row locks and have checked ownership.
func Trash(ctx context.Context, tx pgx.Tx, owner, workspace, id, mutationID string, hash []byte) (Note, time.Time, error) {
	var n Note
	var deleted time.Time
	if _, err := tx.Exec(ctx, `UPDATE public.mindmax_notes SET parent_id=NULL WHERE parent_id=$1 AND owner_id=$2 AND workspace_id=$3`, id, owner, workspace); err != nil {
		return n, deleted, err
	}
	err := tx.QueryRow(ctx, `UPDATE public.mindmax_notes SET deleted_at=clock_timestamp(),parent_id=NULL,favorite=false,last_viewed_at=NULL,revision=revision+1,updated_at=clock_timestamp(),latest_mutation_id=$2,latest_payload_hash=$3 WHERE id=$1 RETURNING id::text,title,revision,updated_at,schema_version,content,deleted_at`, id, mutationID, hash).
		Scan(&n.ID, &n.Title, &n.Revision, &n.UpdatedAt, &n.SchemaVersion, &n.Content, &deleted)
	return n, deleted, err
}
