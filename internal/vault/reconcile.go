package vault

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"strings"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/notes"
)

type indexedDisk struct {
	diskIndex
	notes     map[string]*indexedNote
	projects  map[string]*indexedProject
	conflicts map[string]string
}

func readDiskIndex(ctx context.Context, tx *database.Tx, owner, workspace string, before, after manifest) (*indexedDisk, error) {
	d := &indexedDisk{
		diskIndex: diskIndex{byID: map[string]diskRecord{}, before: before, after: after},
		notes:     map[string]*indexedNote{}, projects: map[string]*indexedProject{}, conflicts: map[string]string{},
	}
	rows, err := tx.Query(ctx, `SELECT n.id,n.title,coalesce(n.parent_id,''),coalesce(n.project_id,''),v.path,
		coalesce(v.original_path,''),coalesce(n.icon,''),v.digest,v.is_folder,v.is_read_only,v.duplicate_id,
		n.is_templates,n.deleted_at IS NOT NULL,coalesce(v.missing_path,''),v.disk_conflict
		FROM mindmax_notes n JOIN mindmax_vault_notes v ON v.note_id=n.id WHERE n.owner_id=? AND n.workspace_id=?`, owner, workspace)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		n := &indexedNote{}
		var missing, conflict string
		if err := rows.Scan(&n.id, &n.title, &n.parent, &n.project, &n.path, &n.original, &n.icon, &n.digest, &n.folder, &n.readOnly, &n.duplicate,
			&n.templates, &n.deleted, &missing, &conflict); err != nil {
			rows.Close()
			return nil, err
		}
		n.path = filepath.FromSlash(n.path)
		d.byID[n.id] = diskRecord{id: n.id, path: n.path, missing: filepath.FromSlash(missing), digest: n.digest,
			duplicate: n.duplicate, trash: n.deleted && missing == ""}
		d.notes[n.id], d.conflicts[n.id] = n, conflict
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `SELECT p.id,coalesce(p.parent_id,''),v.path,coalesce(v.missing_path,'')
		FROM mindmax_projects p JOIN mindmax_vault_projects v ON v.project_id=p.id WHERE p.owner_id=? AND p.workspace_id=?`, owner, workspace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		p := &indexedProject{}
		var missing string
		if err := rows.Scan(&p.id, &p.parent, &p.path, &missing); err != nil {
			return nil, err
		}
		p.path = filepath.FromSlash(p.path)
		d.byID[p.id] = diskRecord{id: p.id, path: p.path, missing: filepath.FromSlash(missing), project: true}
		d.projects[p.id] = p
	}
	return d, rows.Err()
}

func (s *Service) reconcile(ctx context.Context, db *database.DB, folder string, observed, before manifest) error {
	var owner, workspace, operation string
	var generation int64
	var index *indexedDisk
	if err := db.Read(ctx, func(tx *database.Tx) error {
		err := tx.QueryRow(ctx, `SELECT owner_id,workspace_id,committed_operation,outside_generation
			FROM mindmax_vault_config WHERE singleton=1 AND folder=?`, folder).Scan(&owner, &workspace, &operation, &generation)
		if err != nil {
			return err
		}
		index, err = readDiskIndex(ctx, tx, owner, workspace, before, observed)
		return err
	}); err != nil {
		return err
	}

	// Parse outside the SQLite writer so an ordinary save can finish while
	// a large folder is being read. Revalidate both authorities before apply.
	scan, err := Open(folder)
	if err != nil {
		return err
	}
	entries, err := scan.scan(ctx, false, index.bind)
	scan.Close()
	if err != nil {
		return fmt.Errorf("read notes folder: %w", err)
	}
	return db.Write(ctx, func(tx *database.Tx) error {
		// A rollback can still be reversing files after releasing SQLite.
		s.mu.Lock()
		defer s.mu.Unlock()
		_, _, v, ns, committed, err := openConfigured(ctx, tx)
		if err != nil {
			return err
		}
		defer v.Close()
		var configured string
		var fresh int64
		if err := tx.QueryRow(ctx, `SELECT folder,outside_generation FROM mindmax_vault_config WHERE singleton=1`).Scan(&configured, &fresh); err != nil {
			return err
		}
		if configured != folder || committed != operation || fresh != generation {
			return ErrOutsideChange
		}
		if err := v.recoverJournals(filepath.Join(operations, ns), committed); err != nil {
			return err
		}
		after, err := v.manifest(ctx)
		if err != nil {
			return err
		}
		if !maps.Equal(observed, after) {
			return ErrOutsideChange
		}
		return index.apply(ctx, tx, v, entries, owner, workspace)
	})
}

func (d *indexedDisk) apply(ctx context.Context, tx *database.Tx, v *Vault, entries []Entry, owner, workspace string) error {
	newPaths := map[string]string{}
	template := ""
	for _, entry := range entries {
		newPaths[entry.ID] = entry.Path
		if entry.File != nil && entry.File.Meta.Templates && entry.ParentID == "" && entry.DiskConflict == "" {
			if template == "" || d.notes[entry.ID] != nil && d.notes[entry.ID].templates {
				template = entry.ID
			}
		}
	}
	changed := false
	now := time.Now()
	var added []Entry
	for id, old := range d.byID {
		if old.trash || old.missing != "" || newPaths[id] == old.path {
			continue
		}
		// Vacate paths first, so an external swap or a new file at a
		// removed note's address never violates the unique path indexes.
		path := filepath.ToSlash(filepath.Join(".mindmax", "missing", id))
		if old.project {
			_, err := tx.Exec(ctx, `UPDATE mindmax_vault_projects SET path=?,was_active=(SELECT archived_at IS NULL FROM mindmax_projects WHERE id=?) WHERE project_id=?`, path, id, id)
			if err != nil {
				return err
			}
		} else {
			_, err := tx.Exec(ctx, `UPDATE mindmax_vault_notes SET path=? WHERE note_id=?`, path, id)
			if err != nil {
				return err
			}
		}
		if newPaths[id] == "" {
			if err := markOutsideMissing(ctx, tx, old, now); err != nil {
				return err
			}
			changed = true
		}
	}
	for id, n := range d.notes {
		if n.templates && id != template && !d.byID[id].trash {
			if _, err := tx.Exec(ctx, `UPDATE mindmax_notes SET is_templates=0 WHERE id=?`, id); err != nil {
				return err
			}
			n.templates = false
		}
	}
	for _, entry := range entries {
		old, existing := d.byID[entry.ID]
		if entry.Project {
			if !existing {
				if err := insertProject(ctx, tx, entry, owner, workspace); err != nil {
					return err
				}
				changed = true
			} else if p := d.projects[entry.ID]; p.path != entry.Path || p.parent != entry.ParentID || old.missing != "" {
				if err := updateOutsideProject(ctx, tx, entry); err != nil {
					return err
				}
				changed = true
			}
			continue
		}
		if !existing {
			if err := insertNote(ctx, tx, entry, owner, workspace, entry.ID == template, now); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE mindmax_vault_notes SET outside_revision=1,disk_conflict=? WHERE note_id=?`, entry.DiskConflict, entry.ID); err != nil {
				return err
			}
			added = append(added, entry)
			changed = true
			continue
		}
		n := d.notes[entry.ID]
		icon := diskIcon(entry.File.Meta.Icon)
		contentChanged := !sameDigest(entry.Digest, n.digest)
		if !contentChanged && n.path == entry.Path && old.missing == "" {
			// The app can have a title or icon that an opaque front matter
			// block cannot store. An unchanged file preserves its app state.
			entry.Title, icon = n.title, n.icon
		}
		if len(n.digest) == 0 && entry.Digest == nil && entry.File.ReadOnly && d.before[entry.Path] != d.after[entry.Path] {
			contentChanged = true
		}
		if !contentChanged && n.path == entry.Path && n.title == diskTitle(entry.Title, 300) && n.parent == entry.ParentID &&
			n.project == entry.ProjectID && n.folder == entry.Folder && n.readOnly == entry.File.ReadOnly && n.icon == icon &&
			n.templates == (entry.ID == template) && n.duplicate == entry.DuplicateID && d.conflicts[entry.ID] == entry.DiskConflict && old.missing == "" {
			continue
		}
		if err := updateOutsideNote(ctx, tx, entry, icon, entry.ID == template, contentChanged || n.readOnly != entry.File.ReadOnly, now); err != nil {
			return err
		}
		if dir := assetDirectory(old); dir != filepath.Dir(entry.Path) {
			if err := repointAssets(ctx, tx, v, entry.ID, dir, filepath.Dir(entry.Path)); err != nil {
				return err
			}
		}
		changed = true
	}
	if err := v.indexAttachments(ctx, tx, added, owner, workspace); err != nil {
		return err
	}
	if err := v.indexMeetings(ctx, tx, added, owner, workspace); err != nil {
		return err
	}
	if changed {
		if _, err := tx.Exec(ctx, `UPDATE mindmax_vault_config SET outside_generation=outside_generation+1 WHERE singleton=1`); err != nil {
			return err
		}
	}
	// These writes were observed on disk. Keep search and sync triggers
	// active but never send the corresponding changes back to the folder.
	_, err := tx.Exec(ctx, `DELETE FROM mindmax_vault_pending`)
	return err
}

func diskTitle(title string, limit int) string {
	runes := []rune(strings.ReplaceAll(title, "\x00", "�"))
	return string(runes[:min(len(runes), limit)])
}

func diskIcon(icon string) string {
	if len(icon) > 64 || len([]rune(icon)) > 16 || strings.ContainsRune(icon, 0) {
		return ""
	}
	return icon
}

func markOutsideMissing(ctx context.Context, tx *database.Tx, old diskRecord, now time.Time) error {
	if old.project {
		if _, err := tx.Exec(ctx, `UPDATE mindmax_projects SET archived_at=coalesce(archived_at,mm_now()),parent_id=NULL,revision=revision+1,updated_at=mm_now() WHERE id=?`, old.id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE mindmax_vault_projects SET missing_path=? WHERE project_id=?`, filepath.ToSlash(old.path), old.id)
		return err
	}
	var rev int64
	err := tx.QueryRow(ctx, `UPDATE mindmax_notes SET deleted_at=?,parent_id=NULL,project_id=NULL,is_templates=0,revision=revision+1,
		updated_at=?,latest_mutation_id=? WHERE id=? RETURNING revision`, database.TS(now), database.TS(now), notes.NewID(), old.id).Scan(&rev)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE mindmax_vault_notes SET missing_path=?,outside_revision=? WHERE note_id=?`, filepath.ToSlash(old.path), rev, old.id)
	return err
}

func updateOutsideProject(ctx context.Context, tx *database.Tx, e Entry) error {
	_, err := tx.Exec(ctx, `UPDATE mindmax_projects SET name=?,parent_id=NULLIF(?,''),revision=revision+1,updated_at=mm_now(),
		archived_at=CASE WHEN EXISTS(SELECT 1 FROM mindmax_vault_projects WHERE project_id=? AND missing_path IS NOT NULL AND was_active) THEN NULL ELSE archived_at END
		WHERE id=?`, diskTitle(e.Title, 200), e.ParentID, e.ID, e.ID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE mindmax_vault_projects SET path=?,missing_path=NULL,was_active=0 WHERE project_id=?`, filepath.ToSlash(e.Path), e.ID)
	return err
}

func updateOutsideNote(ctx context.Context, tx *database.Tx, e Entry, icon string, templates, contentChanged bool, now time.Time) error {
	var rev int64
	var doc any
	if contentChanged {
		doc = string(e.File.Doc)
	}
	err := tx.QueryRow(ctx, `UPDATE mindmax_notes SET title=$1,content=coalesce($2,content),schema_version=CASE WHEN $2 IS NULL THEN schema_version ELSE $3 END,
		parent_id=NULLIF($4,''),project_id=NULLIF($5,''),icon=NULLIF($6,''),is_templates=$7,deleted_at=NULL,
		revision=revision+1,updated_at=$8,latest_mutation_id=$9 WHERE id=$10 RETURNING revision`,
		diskTitle(e.Title, 300), doc, e.File.Version, e.ParentID, e.ProjectID, icon, templates, database.TS(now), notes.NewID(), e.ID).Scan(&rev)
	if err != nil {
		return err
	}
	var digest []byte
	if e.Digest != nil {
		digest = e.Digest[:]
	}
	_, err = tx.Exec(ctx, `UPDATE mindmax_vault_notes SET path=?,digest=?,is_folder=?,is_read_only=?,duplicate_id=?,missing_path=NULL,
		outside_revision=?,disk_conflict=? WHERE note_id=?`, filepath.ToSlash(e.Path), digest, e.Folder, e.File.ReadOnly, e.DuplicateID, rev, e.DiskConflict, e.ID)
	return err
}

func assetDirectory(old diskRecord) string {
	if old.missing != "" {
		return filepath.Dir(old.missing)
	}
	return filepath.Dir(old.path)
}
