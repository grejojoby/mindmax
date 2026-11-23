package syncfeed

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Compact deletes feed events that a later event for the same note supersedes.
// It is lossless: a device resolves each changed note's current state from the
// server, so it only needs the latest event per note after any cursor it holds.
// The feed is therefore bounded by the number of notes, and no cursor expires.
// It takes no table lock; concurrent writers keep appending newer events.
func Compact(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	tag, err := pool.Exec(ctx, `DELETE FROM public.mindmax_sync_changes c USING (
		SELECT owner_id,workspace_id,note_id,max(cursor) AS newest FROM public.mindmax_sync_changes GROUP BY owner_id,workspace_id,note_id
	) latest WHERE c.owner_id=latest.owner_id AND c.workspace_id=latest.workspace_id AND c.note_id=latest.note_id AND c.cursor<latest.newest`)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// RunCompaction compacts shortly after start and then every interval until ctx
// ends. Failures are retried at the next interval; compaction is only housekeeping.
func RunCompaction(ctx context.Context, pool *pgxpool.Pool, interval time.Duration) {
	wait := time.Minute
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		run, cancel := context.WithTimeout(ctx, 10*time.Minute)
		_, _ = Compact(run, pool)
		cancel()
		wait = interval
	}
}
