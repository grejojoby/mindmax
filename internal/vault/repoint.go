package vault

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"path/filepath"

	"github.com/grejojoby/mindmax/internal/database"
)

// Reuse existing asset IDs when an outside folder move carried the assets
// along. Leaving a relative reference in place never moves bytes on disk.
func repointAssets(ctx context.Context, tx *database.Tx, v *Vault, note, from, to string) error {
	type location struct{ id, path string }
	for _, kind := range []struct {
		query, update string
		dir           bool
	}{
		{`SELECT a.id,v.path FROM mindmax_attachments a JOIN mindmax_vault_attachments v ON v.attachment_id=a.id WHERE a.note_id=?`,
			`UPDATE mindmax_vault_attachments SET path=? WHERE attachment_id=?`, false},
		{`SELECT m.id,v.path FROM mindmax_meetings m JOIN mindmax_vault_meetings v ON v.meeting_id=m.id WHERE m.note_id=?`,
			`UPDATE mindmax_vault_meetings SET path=? WHERE meeting_id=?`, true},
	} {
		rows, err := tx.Query(ctx, kind.query, note)
		if err != nil {
			return err
		}
		assets, err := database.Collect(rows, func(row *sql.Rows) (location, error) {
			var loc location
			err := row.Scan(&loc.id, &loc.path)
			return loc, err
		})
		if err != nil {
			return err
		}
		for _, asset := range assets {
			path := filepath.FromSlash(asset.path)
			rel, err := filepath.Rel(from, path)
			if err != nil || !filepath.IsLocal(rel) {
				continue
			}
			if _, err := v.root.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
				continue
			}
			dest := filepath.Join(to, rel)
			info, err := v.root.Lstat(dest)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			if (kind.dir && info.IsDir()) || (!kind.dir && info.Mode().IsRegular()) {
				if _, err := tx.Exec(ctx, kind.update, filepath.ToSlash(dest), asset.id); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
