package vault

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/filenames"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/notefile"
	"github.com/grejojoby/mindmax/internal/notes"
)

type indexedNote struct {
	id, title, parent, project, path, original, icon string
	digest                                           []byte
	folder, readOnly, duplicate, templates, deleted  bool
}

type indexedProject struct {
	id, title, parent, path string
}

type layout struct {
	ctx                                 context.Context
	tx                                  *database.Tx
	owner, workspace, blobDir, audioDir string
	pending                             pendingChanges
	j                                   *journal
	notes                               map[string]*indexedNote
	projects                            map[string]*indexedProject
	oldLinks, links                     fileLinks
	placedNotes, placedProjects         map[string]bool
	rewriteLinks                        bool
	restored                            []string
	legacyFiles                         []string
}

func loadLayout(ctx context.Context, tx *database.Tx, owner, workspace string, pending pendingChanges, j *journal) (*layout, error) {
	l := &layout{ctx: ctx, tx: tx, owner: owner, workspace: workspace, pending: pending, j: j,
		notes: map[string]*indexedNote{}, projects: map[string]*indexedProject{},
		placedNotes: map[string]bool{}, placedProjects: map[string]bool{}}
	rows, err := tx.Query(ctx, `SELECT n.id,n.title,coalesce(n.parent_id,''),coalesce(n.project_id,''),coalesce(v.path,''),
		coalesce(v.original_path,''),coalesce(n.icon,''),v.digest,coalesce(v.is_folder,0),coalesce(v.is_read_only,0),
		coalesce(v.duplicate_id,0),n.is_templates,n.deleted_at IS NOT NULL
		FROM mindmax_notes n LEFT JOIN mindmax_vault_notes v ON v.note_id=n.id WHERE n.owner_id=? AND n.workspace_id=? AND v.missing_path IS NULL`, owner, workspace)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		n := &indexedNote{}
		if err := rows.Scan(&n.id, &n.title, &n.parent, &n.project, &n.path, &n.original, &n.icon, &n.digest, &n.folder, &n.readOnly, &n.duplicate, &n.templates, &n.deleted); err != nil {
			rows.Close()
			return nil, err
		}
		n.path, n.original = filepath.FromSlash(n.path), filepath.FromSlash(n.original)
		l.notes[n.id] = n
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	rows, err = tx.Query(ctx, `SELECT p.id,p.name,coalesce(p.parent_id,''),coalesce(v.path,'')
		FROM mindmax_projects p LEFT JOIN mindmax_vault_projects v ON v.project_id=p.id WHERE p.owner_id=? AND p.workspace_id=? AND v.missing_path IS NULL`, owner, workspace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		p := &indexedProject{}
		if err := rows.Scan(&p.id, &p.title, &p.parent, &p.path); err != nil {
			return nil, err
		}
		p.path = filepath.FromSlash(p.path)
		l.projects[p.id] = p
	}
	l.oldLinks = l.linkIndex(true)
	return l, rows.Err()
}

func (l *layout) linkIndex(previous bool) fileLinks {
	link := fileLinks{byPath: map[string]string{}, byTitle: map[string]string{}, paths: map[string]string{}, titles: map[string]string{}}
	for _, n := range l.notes {
		path := n.path
		if previous && !n.deleted && n.original != "" {
			path = n.original
		}
		if path == "" || n.deleted && (!previous || n.original != "") {
			continue
		}
		indexLink(link.byPath, filenames.Key(path), n.id)
		if n.folder {
			indexLink(link.byPath, filenames.Key(filepath.Dir(path)), n.id)
		}
		title := n.title
		if change := l.pending.notes[n.id]; previous && change.title != nil {
			title = *change.title
		}
		indexLink(link.byTitle, filenames.Key(title), n.id)
		link.paths[n.id], link.titles[n.id] = path, title
	}
	return link
}

func (l *layout) apply() error {
	if err := l.moveToTrash(); err != nil {
		return err
	}
	for _, id := range slices.Sorted(maps.Keys(l.projects)) {
		if err := l.placeProject(l.projects[id], 0); err != nil {
			return err
		}
	}
	for _, id := range slices.Sorted(maps.Keys(l.notes)) {
		if err := l.placeNote(l.notes[id], 0); err != nil {
			return err
		}
	}
	if err := l.placeMeetings(); err != nil {
		return err
	}
	for _, root := range l.restored {
		if err := l.j.stash(root); err != nil {
			return err
		}
	}
	if err := l.purge(); err != nil {
		return err
	}
	l.links = l.linkIndex(false)
	for _, id := range slices.Sorted(maps.Keys(l.notes)) {
		n := l.notes[id]
		if n.deleted {
			continue
		}
		if !l.pending.notes[id].rewrite && !l.rewriteLinks {
			continue
		}
		if err := l.writeNote(n); err != nil {
			return fmt.Errorf("save Markdown: %w", err)
		}
	}
	return nil
}

func (l *layout) placeProject(p *indexedProject, depth int) error {
	if l.placedProjects[p.id] {
		return nil
	}
	if depth > 6 {
		return errors.New("invalid project tree")
	}
	dir := "."
	if parent := l.projects[p.parent]; parent != nil {
		if err := l.placeProject(parent, depth+1); err != nil {
			return err
		}
		dir = parent.path
	}
	if p.path == "" || filepath.Dir(p.path) != dir || l.pending.projects[p.id].rename {
		stem, err := l.j.v.Available(dir, p.title, p.path)
		if err != nil {
			return err
		}
		next := filepath.Join(dir, stem)
		if p.path == "" {
			if err := l.j.createDirectory(next); err != nil {
				return err
			}
		} else if err := l.moveTree(p.path, next); err != nil {
			return err
		}
		p.path = next
	}
	l.placedProjects[p.id] = true
	_, err := l.tx.Exec(l.ctx, `INSERT INTO mindmax_vault_projects(project_id,owner_id,workspace_id,path) VALUES(?,?,?,?)
		ON CONFLICT(project_id) DO UPDATE SET path=excluded.path WHERE path IS NOT excluded.path`, p.id, l.owner, l.workspace, filepath.ToSlash(p.path))
	return err
}

func (l *layout) placeNote(n *indexedNote, depth int) error {
	if n.deleted || l.placedNotes[n.id] {
		return nil
	}
	if depth > 32 {
		return errors.New("invalid note tree")
	}
	dir := "."
	if n.original != "" && n.parent == "" {
		if err := l.restoreParent(n); err != nil {
			return err
		}
	}
	if parent := l.notes[n.parent]; parent != nil {
		if err := l.placeNote(parent, depth+1); err != nil {
			return err
		}
		if err := l.promote(parent); err != nil {
			return err
		}
		dir = filepath.Dir(parent.path)
	} else if p := l.projects[n.project]; p != nil {
		dir = p.path
	}
	current := n.path
	if current != "" && n.folder {
		current = filepath.Dir(current)
	}
	restore := n.original != ""
	if restore || current == "" || filepath.Dir(current) != dir || l.pending.notes[n.id].rename {
		var reserved []string
		for _, other := range l.notes {
			if other.id == n.id || other.path == "" || other.deleted {
				continue
			}
			occupied := branchPath(other.path, other.folder)
			if filepath.Dir(occupied) == dir {
				if !other.folder {
					occupied = trimMarkdown(occupied)
				}
				reserved = append(reserved, filepath.Base(occupied))
			}
		}
		stem, err := l.j.v.Available(dir, n.title, current, reserved...)
		if err != nil {
			return err
		}
		to := filepath.Join(dir, stem+".md")
		if n.folder {
			to = filepath.Join(dir, stem, "index.md")
		}
		if restore && filepath.Dir(branchPath(n.original, n.folder)) == dir {
			original := branchPath(n.original, n.folder)
			if _, err := l.j.v.root.Lstat(original); errors.Is(err, fs.ErrNotExist) || original == current {
				to = n.original
			}
		}
		if current != "" && to != n.path {
			switch {
			case n.folder:
				if err := l.moveTree(current, filepath.Dir(to)); err != nil {
					return err
				}
			case len(n.digest) != 0 || n.readOnly:
				if err := l.j.rename(n.path, to); err != nil {
					return err
				}
			}
			l.rewriteLinks = true
		}
		n.path = to
	}
	if restore {
		trashRoot := filepath.Join(trashDir, n.id)
		if err := l.moveAttachments(n); err != nil {
			return err
		}
		l.restored = append(l.restored, trashRoot)
		n.original = ""
		l.rewriteLinks = true
	}
	l.placedNotes[n.id] = true
	return l.storeNote(n)
}

func branchPath(path string, folder bool) string {
	if folder {
		return filepath.Dir(path)
	}
	return path
}

func (l *layout) promote(n *indexedNote) error {
	if n.folder {
		return nil
	}
	dir := trimMarkdown(n.path)
	if err := l.j.createDirectory(dir); err != nil {
		return err
	}
	to := filepath.Join(dir, "index.md")
	if len(n.digest) != 0 || n.readOnly {
		if err := l.j.rename(n.path, to); err != nil {
			return err
		}
	}
	n.path, n.folder = to, true
	l.rewriteLinks = true
	return l.storeNote(n)
}

func (l *layout) moveTree(from, to string) error {
	if from == to {
		return nil
	}
	if err := l.j.rename(from, to); err != nil {
		return err
	}
	l.rewriteLinks = true
	prefix := from + string(filepath.Separator)
	for _, n := range l.notes {
		if strings.HasPrefix(n.path, prefix) {
			n.path = filepath.Join(to, strings.TrimPrefix(n.path, prefix))
		}
	}
	for _, p := range l.projects {
		if p.path == from || strings.HasPrefix(p.path, prefix) {
			p.path = filepath.Join(to, strings.TrimPrefix(strings.TrimPrefix(p.path, from), string(filepath.Separator)))
		}
	}
	// Attachments under a moved folder follow that folder as one operation.
	from = filepath.ToSlash(from) + "/"
	to = filepath.ToSlash(to) + "/"
	if _, err := l.tx.Exec(l.ctx, `UPDATE mindmax_vault_attachments SET path=$2 || substr(path,length($1)+1) WHERE substr(path,1,length($1))=$1`, from, to); err != nil {
		return err
	}
	_, err := l.tx.Exec(l.ctx, `UPDATE mindmax_vault_meetings SET path=$2 || substr(path,length($1)+1) WHERE substr(path,1,length($1))=$1`, from, to)
	return err
}

func (l *layout) storeNote(n *indexedNote) error {
	_, err := l.tx.Exec(l.ctx, `INSERT INTO mindmax_vault_notes(note_id,owner_id,workspace_id,path,digest,is_folder,is_read_only,duplicate_id,original_path)
		VALUES(?,?,?,?,?,?,?,?,NULLIF(?,'')) ON CONFLICT(note_id) DO UPDATE SET path=excluded.path,digest=excluded.digest,
		is_folder=excluded.is_folder,is_read_only=excluded.is_read_only,duplicate_id=excluded.duplicate_id,original_path=excluded.original_path
		WHERE path IS NOT excluded.path OR digest IS NOT excluded.digest OR is_folder IS NOT excluded.is_folder
		OR is_read_only IS NOT excluded.is_read_only OR duplicate_id IS NOT excluded.duplicate_id OR original_path IS NOT excluded.original_path`,
		n.id, l.owner, l.workspace, filepath.ToSlash(n.path), n.digest, n.folder, n.readOnly, n.duplicate, filepath.ToSlash(n.original))
	return err
}

func (l *layout) writeNote(n *indexedNote) error {
	dirty := l.pending.notes[n.id]
	oldPath := l.oldLinks.paths[n.id]
	if oldPath == "" {
		oldPath = n.path
	}
	oldLinks, links := l.oldLinks, l.links
	oldLinks.from, links.from = oldPath, n.path
	oldOptions, options := notefile.Options{Links: oldLinks}, notefile.Options{Links: links}
	meetingRefs, err := l.meetingReferences(n)
	if err != nil {
		return err
	}
	options.MeetingFiles = func(id string) string { return meetingRefs[id] }
	oldOptions.MeetingFiles = options.MeetingFiles
	var doc json.RawMessage
	var content string
	if err := l.tx.QueryRow(l.ctx, `SELECT content FROM mindmax_notes WHERE id=?`, n.id).Scan(&content); err != nil {
		return err
	}
	doc = json.RawMessage(content)
	if !dirty.rewrite && oldPath == n.path &&
		(!strings.Contains(content, "#note=") || !notefile.LinkPathsChanged(doc, oldOptions, options)) {
		return nil
	}
	if !dirty.rewrite && identity.HasUnsavedNote(l.ctx, n.id) {
		return l.warnLink(n.id, "has unsaved changes")
	}
	if n.readOnly {
		if dirty.rewrite {
			return notes.ErrFileReadOnly
		}
		return l.warnLink(n.id, "is read-only")
	}
	meta := notefile.Meta{ID: n.id, Icon: n.icon, Templates: n.templates}
	title := trimMarkdown(filepath.Base(branchPath(n.path, n.folder)))
	if n.folder {
		title = filepath.Base(filepath.Dir(n.path))
	}
	if title != n.title {
		meta.Title = n.title
	}
	attachments, err := l.noteAttachments(n)
	if err != nil {
		return err
	}
	meta.Attachments = attachments
	var oldRaw, raw []byte
	var expected *Digest
	if len(n.digest) != 0 {
		expected = new(Digest)
		copy(expected[:], n.digest)
		snapshot, prior, err := l.j.v.readNote(n.path, title, oldOptions)
		switch {
		case err == nil && snapshot.Digest != nil && *snapshot.Digest == *expected:
			oldRaw = prior
			if snapshot.File.ReadOnly {
				return notes.ErrFileReadOnly
			}
			oldDoc := doc
			if dirty.base != nil {
				oldDoc = json.RawMessage(*dirty.base)
			}
			oldOptions.MeetingFiles = snapshot.File.MeetingFiles
			if err := snapshot.File.Rebind(oldDoc, oldOptions, options); err != nil {
				return err
			}
			raw, err = snapshot.File.Write(meta, doc, options)
			if err != nil {
				return err
			}
		case err == nil || errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrOutsideChange):
			if !dirty.rewrite {
				return l.warnLink(n.id, "changed on disk")
			}
			draft, err := notefile.Write(meta, doc, options)
			if err != nil {
				return err
			}
			return l.conflict(n, l.j.v.keepDraft(n.path, draft))
		default:
			return err
		}
	} else {
		raw, err = notefile.Write(meta, doc, options)
		if err != nil {
			return err
		}
	}
	if len(raw) > notefile.MaxBytes {
		return errors.New("Markdown exceeds the file limit")
	}
	sum, err := l.j.save(n.path, expected, oldRaw, raw)
	if err != nil {
		if errors.Is(err, ErrOutsideChange) {
			if !dirty.rewrite {
				return l.warnLink(n.id, "changed on disk")
			}
			return l.conflict(n, err)
		}
		return err
	}
	n.digest = sum[:]
	n.duplicate = false
	if _, err := l.tx.Exec(l.ctx, `DELETE FROM mindmax_vault_link_warnings WHERE note_id=?`, n.id); err != nil {
		return err
	}
	return l.storeNote(n)
}

func (l *layout) warnLink(id, reason string) error {
	_, err := l.tx.Exec(l.ctx, `INSERT INTO mindmax_vault_link_warnings(note_id,reason) VALUES(?,?)
		ON CONFLICT(note_id) DO UPDATE SET reason=excluded.reason`, id, reason)
	return err
}
