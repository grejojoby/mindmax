package attachments

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type GCCounts struct {
	Scanned int `json:"scanned"`
	Removed int `json:"removed"`
}

// CollectGarbage removes only generated regular files older than a day with no
// committed metadata reference. An exclusive transaction lock waits for every
// finalizer (and unknown commit outcome) before references are read or removed.
func CollectGarbage(ctx context.Context, pool *pgxpool.Pool, store *Store) (counts GCCounts, err error) {
	if pool == nil || store == nil {
		return counts, errors.New("attachment maintenance unavailable")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return counts, errors.New("attachment maintenance unavailable")
	}
	defer rollback(tx)
	if _, err = tx.Exec(ctx, `SELECT pg_catalog.pg_advisory_xact_lock($1)`, gcLock); err != nil {
		return counts, errors.New("attachment maintenance lock unavailable")
	}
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
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.mindmax_attachments WHERE storage_key=$1)`, key).Scan(&referenced); err != nil {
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
	if err = tx.Commit(ctx); err != nil {
		return counts, errors.New("attachment maintenance completion unavailable")
	}
	return counts, nil
}
