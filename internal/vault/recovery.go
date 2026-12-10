package vault

import (
	"errors"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

const trashDir = ".mindmax/trash"

func (l *layout) moveToTrash() error {
	ids := slices.Collect(maps.Keys(l.notes))
	slices.SortFunc(ids, func(a, b string) int {
		return len(l.notes[a].path) - len(l.notes[b].path)
	})
	for _, id := range ids {
		n := l.notes[id]
		if !n.deleted || n.original != "" || n.path == "" {
			continue
		}
		dir := filepath.Join(trashDir, n.id)
		if err := l.j.mkdir(dir); err != nil {
			return err
		}
		from := n.path
		if err := l.j.publishNew(filepath.Join(dir, "original-path"), []byte(from)); err != nil {
			return err
		}
		n.original = from
		if n.folder {
			prefix := filepath.Dir(from) + string(filepath.Separator)
			for _, child := range l.notes {
				if child.original == "" && strings.HasPrefix(child.path, prefix) {
					child.original = child.path
				}
			}
			if err := l.moveTree(filepath.Dir(from), filepath.Join(dir, "note")); err != nil {
				return err
			}
		} else {
			to := filepath.Join(dir, "note.md")
			if len(n.digest) != 0 || n.readOnly {
				if err := l.j.rename(from, to); err != nil {
					return err
				}
			}
			n.path = to
		}
	}
	for _, n := range l.notes {
		if n.deleted && n.original != "" {
			if err := l.moveAttachments(n); err != nil {
				return err
			}
			if err := l.storeNote(n); err != nil {
				return err
			}
		}
	}
	return nil
}

func (l *layout) restoreParent(n *indexedNote) error {
	dir := filepath.Dir(branchPath(n.original, n.folder))
	parent, project := "", ""
	for id, note := range l.notes {
		if id != n.id && !note.deleted && note.folder && filepath.Dir(note.path) == dir {
			parent, project = id, note.project
			break
		}
	}
	if parent == "" {
		for id, p := range l.projects {
			if p.path == dir {
				project = id
				break
			}
		}
	}
	n.parent, n.project = parent, project
	_, err := l.tx.Exec(l.ctx, `UPDATE mindmax_notes SET parent_id=NULLIF(?,''),project_id=NULLIF(?,'') WHERE id=?`, parent, project, n.id)
	return err
}

func (l *layout) purge() error {
	for kind, pending := range []map[string]changes{l.pending.attachments, l.pending.meetings, l.pending.notes, l.pending.projects} {
		// Descendants first. Moving a root before its child would invalidate
		// the child's recorded path.
		list := []string{}
		for _, c := range pending {
			if c.removed != nil {
				list = append(list, filepath.FromSlash(*c.removed))
			}
		}
		slices.SortFunc(list, func(a, b string) int { return len(b) - len(a) })
		for _, path := range list {
			if kind == 0 {
				var used bool
				if err := l.tx.QueryRow(l.ctx, `SELECT EXISTS(SELECT 1 FROM mindmax_vault_attachments WHERE path=?)`, filepath.ToSlash(path)).Scan(&used); err != nil {
					return err
				}
				if used {
					continue
				}
			}
			if kind == 3 {
				dir, err := l.j.v.root.Open(path)
				if errors.Is(err, fs.ErrNotExist) {
					continue
				}
				if err != nil {
					return err
				}
				names, err := dir.Readdirnames(-1)
				dir.Close()
				if err != nil {
					return err
				}
				if len(names) > 0 {
					to := filepath.Join(".mindmax", "removed-projects", filepath.Base(path)+"-"+l.j.id)
					if err := l.j.rename(path, to); err != nil {
						return err
					}
					continue
				}
			}
			if strings.HasPrefix(path, trashDir+"/") {
				dir := filepath.Dir(path)
				if filepath.Base(dir) == "note" {
					dir = filepath.Dir(dir)
				}
				if filepath.Dir(dir) == trashDir && (filepath.Base(path) == "note.md" || stringsEqualIndex(path)) {
					path = dir
				} else if stringsEqualIndex(path) {
					path = branchPath(path, true)
				}
			}
			if err := l.j.stash(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}
