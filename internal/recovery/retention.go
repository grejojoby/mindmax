package recovery

import (
	"context"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
)

const historyLifetime = 90 * 24 * time.Hour

// RunHistoryRetention prunes inactive notes too. Each statement holds the
// SQLite writer for only a batch of note IDs.
func RunHistoryRetention(ctx context.Context, db *database.DB, report func(error)) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		if err := pruneHistory(ctx, db, time.Now()); err != nil && ctx.Err() == nil {
			report(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func pruneHistory(ctx context.Context, db *database.DB, now time.Time) error {
	var after string
	day := database.TS(now.Add(-24 * time.Hour))
	week := database.TS(now.Add(-7 * 24 * time.Hour))
	expired := database.TS(now.Add(-historyLifetime))
	for {
		var last string
		if err := db.QueryRow(ctx, `SELECT COALESCE(max(note_id),'') FROM (
			SELECT note_id FROM mindmax_vault_notes WHERE note_id > $1 ORDER BY note_id LIMIT 256
		)`, after).Scan(&last); err != nil {
			return err
		}
		if last == "" {
			return nil
		}
		_, err := db.Exec(ctx, `WITH snapshots AS (
			SELECT v.note_id,v.revision,COALESCE(v.captured_at,v.updated_at) AS captured_at
			FROM mindmax_vault_notes f JOIN mindmax_note_versions v ON v.note_id=f.note_id
			WHERE f.note_id > $1 AND f.note_id <= $2 AND COALESCE(v.captured_at,v.updated_at) <= $3
		), ranked AS (
			SELECT note_id,revision,captured_at,row_number() OVER (
				PARTITION BY note_id, CASE WHEN captured_at > $4 THEN 0 ELSE 1 END,
				CAST(unixepoch(captured_at) / CASE WHEN captured_at > $4 THEN 3600 ELSE 86400 END AS INTEGER)
				ORDER BY captured_at DESC,revision DESC
			) AS position
			FROM snapshots
		)
		DELETE FROM mindmax_note_versions WHERE (note_id,revision) IN (
			SELECT note_id,revision FROM ranked WHERE captured_at <= $5 OR position > 1
		)`, after, last, day, week, expired)
		if err != nil {
			return err
		}
		after = last
	}
}
