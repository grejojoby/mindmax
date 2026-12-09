package attachments

import (
	"context"

	"github.com/grejojoby/mindmax/internal/database"
)

// FileRemoval lists the stored files a committed purge leaves to remove.
type FileRemoval struct{ keys []string }

// PurgeNotes deletes, inside the caller's transaction, the metadata of every file attached to the notes (their
// extracted text cascades). The caller must hold the workspace membership lock, which also serializes it with upload
// finalization. Storage keys are random and never reused, so removing them after commit cannot hit a newer file.
func PurgeNotes(ctx context.Context, tx *database.Tx, owner, workspace string, notes []string) (FileRemoval, int, int64, error) {
	var removal FileRemoval
	rows, err := tx.Query(ctx, `DELETE FROM mindmax_attachments WHERE owner_id=$1 AND workspace_id=$2 AND note_id IN (SELECT value FROM json_each($3)) RETURNING storage_key,size`, owner, workspace, database.JSONList(notes))
	if err != nil {
		return removal, 0, 0, err
	}
	defer rows.Close()
	var total int64
	for rows.Next() {
		var key string
		var size int64
		if err = rows.Scan(&key, &size); err != nil {
			return removal, 0, 0, err
		}
		removal.keys = append(removal.keys, key)
		total += size
	}
	return removal, len(removal.keys), total, rows.Err()
}

// RemoveFiles removes the files of a committed purge. Anything left by a crash before this runs is an unreferenced
// file that `mindmax files-gc` removes.
func (s *Store) RemoveFiles(r FileRemoval) {
	if s == nil {
		return
	}
	for _, key := range r.keys {
		_ = s.remove(key)
	}
}
