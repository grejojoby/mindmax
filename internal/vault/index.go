package vault

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/notes"
)

// BuildIndex populates an empty SQLite note and project index for an existing
// membership. It never edits source files and refuses to merge with an existing
// workspace. Account setup and migration of older database notes are separate.
func (v *Vault) BuildIndex(ctx context.Context, db *database.DB, owner, workspace string) error {
	entries, err := v.Scan(ctx)
	if err != nil {
		return err
	}
	return db.Write(ctx, func(tx *database.Tx) error {
		if err := v.buildIndex(ctx, tx, entries, owner, workspace); err != nil {
			return err
		}
		if err := v.indexAttachments(ctx, tx, entries, owner, workspace); err != nil {
			return err
		}
		return v.indexMeetings(ctx, tx, entries, owner, workspace)
	})
}

func (v *Vault) buildIndex(ctx context.Context, tx *database.Tx, entries []Entry, owner, workspace string) error {
	var member string
	if err := tx.QueryRow(ctx, `SELECT user_id FROM mindmax_memberships WHERE user_id=? AND workspace_id=?`, owner, workspace).Scan(&member); err != nil {
		return err
	}
	var empty bool
	err := tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM mindmax_notes WHERE owner_id=$1 AND workspace_id=$2)
			AND NOT EXISTS(SELECT 1 FROM mindmax_projects WHERE owner_id=$1 AND workspace_id=$2)`, owner, workspace).Scan(&empty)
	if err != nil {
		return err
	}
	if !empty {
		return errors.New("cannot rebuild over an existing note or project index")
	}
	var templates bool
	now := time.Now()
	for _, entry := range entries {
		if entry.Project {
			if err := insertProject(ctx, tx, entry, owner, workspace); err != nil {
				return err
			}
			continue
		}
		useTemplates := entry.File.Meta.Templates && entry.ParentID == "" && entry.OriginalPath == "" && !templates
		templates = templates || useTemplates
		if err := insertNote(ctx, tx, entry, owner, workspace, useTemplates, now); err != nil {
			return err
		}
	}
	return nil
}

func insertProject(ctx context.Context, tx *database.Tx, entry Entry, owner, workspace string) error {
	title := diskTitle(entry.Title, 200)
	_, err := tx.Exec(ctx, `INSERT INTO mindmax_projects(id,owner_id,workspace_id,name,parent_id)
		VALUES(?,?,?,?,NULLIF(?,''))`, entry.ID, owner, workspace, title, entry.ParentID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO mindmax_vault_projects(project_id,owner_id,workspace_id,path) VALUES(?,?,?,?)`,
		entry.ID, owner, workspace, filepath.ToSlash(entry.Path))
	return err
}

func insertNote(ctx context.Context, tx *database.Tx, entry Entry, owner, workspace string, templates bool, now time.Time) error {
	modified := entry.Modified
	if modified.IsZero() {
		modified = now
	}
	hash := Digest{}
	if entry.Digest != nil {
		hash = *entry.Digest
	}
	icon := diskIcon(entry.File.Meta.Icon)
	title := diskTitle(entry.Title, 300)
	var deleted any
	if !entry.Trashed.IsZero() {
		deleted = database.TS(entry.Trashed)
	}
	_, err := tx.Exec(ctx, `INSERT INTO mindmax_notes(id,owner_id,workspace_id,title,schema_version,content,
			revision,latest_mutation_id,latest_payload_hash,updated_at,parent_id,project_id,is_templates,icon,deleted_at)
		VALUES(?,?,?,?,?,?,1,?,?,?,NULLIF(?,''),NULLIF(?,''),?,NULLIF(?,''),?)`,
		entry.ID, owner, workspace, title, entry.File.Version, string(entry.File.Doc),
		notes.NewID(), hash[:], database.TS(modified), entry.ParentID, entry.ProjectID, templates, icon, deleted)
	if err != nil {
		return err
	}
	var storedHash []byte
	if entry.Digest != nil {
		storedHash = entry.Digest[:]
	}
	_, err = tx.Exec(ctx, `INSERT INTO mindmax_vault_notes(note_id,owner_id,workspace_id,path,digest,is_folder,is_read_only,duplicate_id,original_path)
		VALUES(?,?,?,?,?,?,?,?,NULLIF(?,''))`, entry.ID, owner, workspace, filepath.ToSlash(entry.Path), storedHash, entry.Folder,
		entry.File.ReadOnly, entry.DuplicateID, filepath.ToSlash(entry.OriginalPath))
	return err
}
