package vault

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/notefile"
	"github.com/grejojoby/mindmax/internal/notes"
)

func (l *layout) conflict(n *indexedNote, err error) error {
	var draft *Conflict
	if errors.As(err, &draft) {
		return &notes.FileConflict{ID: n.id, Draft: filepath.ToSlash(draft.Draft), Cause: err}
	}
	return err
}

// AcceptConflict refreshes the rejected save's index baseline from disk. It
// does not write the file and keeps the pending editor version in recovery.
func (s *Service) AcceptConflict(ctx context.Context, db *database.DB, p identity.Principal, conflict *notes.FileConflict) (notes.Note, error) {
	var out notes.Note
	err := db.Write(ctx, func(tx *database.Tx) error {
		owner, workspace, v, _, _, err := openConfigured(ctx, tx)
		if err != nil {
			return err
		}
		defer v.Close()
		if owner != p.UserID || workspace != p.WorkspaceID {
			return database.ErrNoRows
		}
		l, err := loadLayout(ctx, tx, owner, workspace, pendingChanges{}, nil)
		if err != nil {
			return err
		}
		n := l.notes[conflict.ID]
		if n == nil || n.deleted {
			return database.ErrNoRows
		}
		link := l.linkIndex(true)
		link.from = n.path
		snapshot, err := v.ReadNote(n.path, notefile.Options{Links: link})
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrOutsideChange) {
			return database.ErrNoRows
		}
		if err != nil {
			return err
		}
		title := []rune(strings.ReplaceAll(snapshot.File.Title, "\x00", "�"))
		out = notes.Note{Summary: notes.Summary{ID: n.id, Title: string(title[:min(len(title), 300)]), UpdatedAt: time.Now().UTC()},
			SchemaVersion: snapshot.File.Version, Content: snapshot.File.Doc, ReadOnly: snapshot.File.ReadOnly, FileConflictDraft: conflict.Draft, ChangedOnDisk: true, DiskConflict: snapshot.DiskConflict}
		n.readOnly = out.ReadOnly
		n.digest = nil
		if snapshot.Digest != nil {
			n.digest = snapshot.Digest[:]
		}
		if err := tx.QueryRow(ctx, `UPDATE mindmax_notes SET title=?,schema_version=?,content=?,revision=revision+1,updated_at=? WHERE id=? RETURNING revision`,
			out.Title, out.SchemaVersion, string(out.Content), database.TS(out.UpdatedAt), out.ID).Scan(&out.Revision); err != nil {
			return err
		}
		if err := l.storeNote(n); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE mindmax_vault_notes SET outside_revision=?,disk_conflict=CASE WHEN ?<>'' THEN ? WHEN duplicate_id THEN 'copy' ELSE '' END
			WHERE note_id=?`, out.Revision, out.DiskConflict, out.DiskConflict, n.id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE mindmax_vault_config SET outside_generation=outside_generation+1 WHERE singleton=1`); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM mindmax_vault_pending WHERE kind='note' AND id=?`, n.id)
		return err
	})
	return out, err
}
