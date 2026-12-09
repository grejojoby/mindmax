package syncfeed

import (
	"context"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
)

// Compact deletes feed events that a later event for the same note supersedes.
// It is lossless: a device resolves each changed note's current state from the
// server, so it only needs the latest event per note after any cursor it holds.
// The feed is therefore bounded by the number of notes, and no cursor expires.
// Writers serialise behind the single writer, so each compaction is one short write.
func Compact(ctx context.Context, db *database.DB) (int64, error) {
	res, err := db.Exec(ctx, `DELETE FROM mindmax_sync_changes WHERE "cursor" < (
		SELECT max(l."cursor") FROM mindmax_sync_changes l WHERE l.owner_id=mindmax_sync_changes.owner_id AND l.workspace_id=mindmax_sync_changes.workspace_id AND l.note_id=mindmax_sync_changes.note_id)`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// PurgeMarkerRetention is how long a purge marker stays in the feed (decision 0004, R1.1).
const PurgeMarkerRetention = 90 * 24 * time.Hour

// ExpirePurgeMarkers deletes purge markers older than the retention and raises each affected workspace's floor
// cursor to the newest one removed, in one transaction. A device whose cursor is below the floor receives 410
// "expired" and resynchronizes, so it never silently misses a purge.
func ExpirePurgeMarkers(ctx context.Context, db *database.DB, olderThan time.Duration) (int64, error) {
	cutoff := database.TS(time.Now().Add(-olderThan))
	var removed int64
	err := db.Write(ctx, func(tx *database.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE mindmax_sync_counters SET floor_cursor=max(floor_cursor, COALESCE((
			SELECT max(g."cursor") FROM mindmax_sync_changes g WHERE g.purged AND g.recorded_at < $1 AND g.owner_id=mindmax_sync_counters.owner_id AND g.workspace_id=mindmax_sync_counters.workspace_id),0))`, cutoff); err != nil {
			return err
		}
		res, err := tx.Exec(ctx, `DELETE FROM mindmax_sync_changes WHERE purged AND recorded_at < $1`, cutoff)
		if err != nil {
			return err
		}
		removed, err = res.RowsAffected()
		return err
	})
	return removed, err
}

// RunCompaction compacts shortly after start and then every interval until ctx
// ends. Failures are retried at the next interval; compaction is only housekeeping.
func RunCompaction(ctx context.Context, db *database.DB, interval time.Duration) {
	wait := time.Minute
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		run, cancel := context.WithTimeout(ctx, 10*time.Minute)
		_, _ = Compact(run, db)
		_, _ = ExpirePurgeMarkers(run, db, PurgeMarkerRetention)
		cancel()
		wait = interval
	}
}
