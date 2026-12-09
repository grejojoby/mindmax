package meetings

import (
	"context"
	"errors"

	"github.com/grejojoby/mindmax/internal/database"
)

// ErrPurgeBusy means a meeting in a note being deleted forever is being processed right now.
var ErrPurgeBusy = errors.New("a meeting in this note is being processed")

// AudioRemoval lists the audio chunk files a committed purge leaves to remove.
type AudioRemoval struct{ chunks map[string][]chunkKey }

// PurgeNotes deletes, inside the caller's transaction, every meeting whose block lives in one of the notes (their
// chunks and jobs cascade) and detaches meetings whose minutes note is one of them; those meetings stay. The caller
// must hold the workspace membership lock. It reports the meetings removed and their stored audio bytes. Files are
// removed only after the caller commits, through Store.RemoveAudio.
func PurgeNotes(ctx context.Context, tx *database.Tx, owner, workspace string, notes []string) (AudioRemoval, int, int64, error) {
	removal := AudioRemoval{chunks: map[string][]chunkKey{}}
	rows, err := tx.Query(ctx, `SELECT m.id,m.audio_bytes,EXISTS(SELECT 1 FROM mindmax_meeting_jobs j WHERE j.meeting_id=m.id AND j.state='running')
		FROM mindmax_meetings m WHERE m.owner_id=$1 AND m.workspace_id=$2 AND m.note_id IN (SELECT value FROM json_each($3))`, owner, workspace, database.JSONList(notes))
	if err != nil {
		return removal, 0, 0, err
	}
	var ids []string
	var audio int64
	busy := false
	for rows.Next() {
		var id string
		var size int64
		var running bool
		if err = rows.Scan(&id, &size, &running); err != nil {
			rows.Close()
			return removal, 0, 0, err
		}
		ids = append(ids, id)
		audio += size
		busy = busy || running
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return removal, 0, 0, err
	}
	if busy {
		return removal, 0, 0, ErrPurgeBusy
	}
	for _, id := range ids {
		keys, e := chunkKeys(ctx, tx, id)
		if e != nil {
			return removal, 0, 0, e
		}
		removal.chunks[id] = keys
	}
	if len(ids) > 0 {
		if _, err = tx.Exec(ctx, `DELETE FROM mindmax_meetings WHERE id IN (SELECT value FROM json_each($1))`, database.JSONList(ids)); err != nil {
			return removal, 0, 0, err
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE mindmax_meetings SET minutes_note_id=NULL,minutes_note_revision=NULL,updated_at=mm_now()
		WHERE owner_id=$1 AND workspace_id=$2 AND minutes_note_id IN (SELECT value FROM json_each($3))`, owner, workspace, database.JSONList(notes)); err != nil {
		return removal, 0, 0, err
	}
	return removal, len(ids), audio, nil
}

// RemoveAudio removes the audio files of meetings a committed purge deleted. Files left by a crash before this runs
// are removed by the hourly orphan sweep.
func (s *Store) RemoveAudio(r AudioRemoval) {
	if s == nil {
		return
	}
	for id, keys := range r.chunks {
		s.removeChunks(id, keys)
	}
}
