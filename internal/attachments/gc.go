package attachments

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
)

type GCCounts struct {
	Scanned int `json:"scanned"`
	Removed int `json:"removed"`
}

// CollectGarbage removes only generated regular files older than a day with no
// committed metadata reference. This write transaction waits for every
// finalizer (and unknown commit outcome) before references are read or removed.
func CollectGarbage(ctx context.Context, db *database.DB, store *Store) (counts GCCounts, err error) {
	if db == nil || store == nil {
		return counts, errors.New("attachment maintenance unavailable")
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return counts, errors.New("attachment maintenance unavailable")
	}
	defer rollback(tx)
	// The single writer serialises this write transaction with every upload finalizer, so no upload can reference a blob between the read and the delete.
	dir, err := store.root.Open(".")
	if err != nil {
		return counts, errors.New("attachment maintenance directory unavailable")
	}
	defer dir.Close()
	cutoff := time.Now().Add(-24 * time.Hour)
	for {
		entries, readErr := dir.ReadDir(128)
		if readErr != nil && readErr != io.EOF {
			return counts, errors.New("attachment maintenance scan failed")
		}
		for _, entry := range entries {
			if err = ctx.Err(); err != nil {
				return counts, err
			}
			key := entry.Name()
			if !generatedKey.MatchString(key) {
				continue
			}
			info, statErr := store.root.Lstat(key)
			if statErr != nil {
				return counts, errors.New("attachment maintenance scan failed")
			}
			if !info.Mode().IsRegular() {
				continue
			}
			counts.Scanned++
			if !info.ModTime().Before(cutoff) {
				continue
			}
			var referenced bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM mindmax_attachments WHERE storage_key=$1)`, key).Scan(&referenced); err != nil {
				return counts, errors.New("attachment maintenance references unavailable")
			}
			if referenced {
				continue
			}
			if err = store.remove(key); err != nil {
				return counts, errors.New("attachment maintenance removal failed")
			}
			counts.Removed++
		}
		if readErr == io.EOF {
			break
		}
	}
	if err = tx.Commit(); err != nil {
		return counts, errors.New("attachment maintenance completion unavailable")
	}
	return counts, nil
}

// RunGarbageCollection runs CollectGarbage an hour after start and then every interval until ctx ends. It is
// housekeeping: failures wait for the next run, and `mindmax files-gc` still runs it on demand.
func RunGarbageCollection(ctx context.Context, db *database.DB, store *Store, interval time.Duration) {
	wait := time.Hour
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		run, cancel := context.WithTimeout(ctx, 10*time.Minute)
		_, _ = CollectGarbage(run, db, store)
		cancel()
		wait = interval
	}
}
