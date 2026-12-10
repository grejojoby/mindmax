package vault

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"path/filepath"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
)

const (
	watchTick   = 200 * time.Millisecond
	rescanEvery = 2 * time.Second
	settleFor   = 700 * time.Millisecond
)

type fileStamp struct {
	id          [2]uint64
	size        int64
	mod, change time.Time
	dir         bool
}

type manifest map[string]fileStamp

func stamp(info fs.FileInfo) fileStamp {
	result := fileStamp{id: fileIdentity(info), dir: info.IsDir()}
	if !result.dir {
		result.size, result.mod, result.change = info.Size(), info.ModTime(), fileChangeTime(info)
	}
	return result
}

func (v *Vault) manifest(ctx context.Context) (manifest, error) {
	out := manifest{}
	err := fs.WalkDir(v.root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path != "." && hidden(entry.Name()) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !entry.IsDir() && (!entry.Type().IsRegular() || !isMarkdown(entry.Name())) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		out[filepath.FromSlash(path)] = stamp(info)
		return nil
	})
	return out, err
}

type folderEvents interface {
	changed() bool
	close()
}

// Watch reconciles only stable folder observations. Notifications reduce
// latency, and the periodic stat pass covers missed events and remounted roots.
func (s *Service) Watch(ctx context.Context, db *database.DB, report func(error)) {
	ticker := time.NewTicker(watchTick)
	defer ticker.Stop()
	var events folderEvents
	defer func() {
		if events != nil {
			events.close()
		}
	}()
	var observation, indexed manifest
	var previousFolder, lastError string
	var stableAt, nextScan time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		now := time.Now()
		if events != nil && events.changed() {
			nextScan = now
		}
		if now.Before(nextScan) {
			continue
		}
		nextScan = now.Add(rescanEvery)
		var folder, ns string
		err := db.QueryRow(ctx, `SELECT folder,journal_namespace FROM mindmax_vault_config WHERE singleton=1`).Scan(&folder, &ns)
		if err != nil {
			continue
		}
		if folder != previousFolder {
			if events != nil {
				events.close()
				events = nil
			}
			observation, indexed = nil, nil
			previousFolder = folder
		}
		v, err := Open(folder)
		if err == nil {
			var observed manifest
			info, statErr := v.root.Lstat(filepath.Join(operations, ns))
			if statErr != nil || !info.IsDir() {
				err = errors.New("notes folder is not mounted")
			} else {
				observed, err = v.manifest(ctx)
			}
			if err == nil {
				switch {
				case !maps.Equal(observation, observed):
					if events != nil {
						events.close()
					}
					events = watchTree(folder, observed)
					observation = observed
					stableAt = now.Add(settleFor)
					nextScan = stableAt
				case !maps.Equal(indexed, observed) && now.Before(stableAt):
					nextScan = stableAt
				case !maps.Equal(indexed, observed):
					err = s.reconcile(ctx, db, folder, observed, indexed)
					if err == nil {
						indexed = observed
					}
					if errors.Is(err, ErrOutsideChange) {
						nextScan = now.Add(watchTick)
					}
				}
			} else {
				observation = nil
			}
			v.Close()
		} else {
			observation = nil
		}
		if err == nil {
			lastError = ""
		} else if report != nil && !errors.Is(err, ErrOutsideChange) && ctx.Err() == nil && err.Error() != lastError {
			lastError = err.Error()
			report(err)
		}
	}
}
