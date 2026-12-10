package vault

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/grejojoby/mindmax/internal/filenames"
	"github.com/grejojoby/mindmax/internal/notefile"
	"github.com/grejojoby/mindmax/internal/notes"
)

// Entry is one note or project recovered from the folder. Project rows have no File.
// A folder-only note has a virtual index.md and no digest until it is first saved.
type Entry struct {
	ID, Path, Title, ParentID, ProjectID string
	Project, Folder, DuplicateID         bool
	File                                 *notefile.File
	Digest                               *Digest
	Modified                             time.Time
	DiskConflict                         string
	OriginalPath                         string    // set only for an entry in Trash
	Trashed                              time.Time // time the Trash entry was created
}

type discovered struct {
	Entry
	source []byte
}

func hidden(name string) bool {
	name = strings.ToLower(name)
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "~$") || strings.HasSuffix(name, ".swp") ||
		strings.HasSuffix(name, ".tmp") || name == "_attachments"
}

// Scan reads the visible folder tree and resolves links after assigning stable IDs.
// Duplicate front-matter IDs get a separate index ID and cannot silently replace the first note.
func (v *Vault) Scan(ctx context.Context) ([]Entry, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.scan(ctx, true, nil)
}

func (v *Vault) scan(ctx context.Context, includeTrash bool, bind func([]discovered)) ([]Entry, error) {
	scan := discovery{vault: v, used: map[string]bool{}}
	if err := scan.walk(ctx, ".", "", "", 0); err != nil {
		return nil, err
	}
	if includeTrash {
		if err := scan.trash(ctx); err != nil {
			return nil, err
		}
	}
	if bind != nil {
		bind(scan.items)
	}
	byPath := map[string]string{}
	byTitle := map[string]string{}
	paths := map[string]string{}
	titles := map[string]string{}
	for _, item := range scan.items {
		if item.Project || item.OriginalPath != "" {
			continue
		}
		pathKey := filenames.Key(item.Path)
		titleKey := filenames.Key(item.Title)
		indexLink(byPath, pathKey, item.ID)
		indexLink(byTitle, titleKey, item.ID)
		if item.Folder {
			indexLink(byPath, filenames.Key(filepath.Dir(item.Path)), item.ID)
		}
		paths[item.ID] = item.Path
		titles[item.ID] = item.Title
	}
	out := make([]Entry, 0, len(scan.items))
	for _, item := range scan.items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		entry := item.Entry
		if !entry.Project && !entry.File.ReadOnly && entry.Digest != nil {
			linkPath := entry.Path
			if entry.OriginalPath != "" {
				linkPath = entry.OriginalPath
			}
			links := fileLinks{linkPath, byPath, byTitle, paths, titles}
			file, err := notefile.Read(item.source, entry.Title, notefile.Options{Links: links})
			if err != nil {
				return nil, err
			}
			entry.File = file
		}
		out = append(out, entry)
	}
	return out, nil
}

func (s *discovery) trash(ctx context.Context) error {
	const trashDir = ".mindmax/trash"
	list, err := fs.ReadDir(s.vault.root.FS(), trashDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range list {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := entry.Name()
		if hidden(name) || !entry.IsDir() {
			continue
		}
		dir := filepath.Join(trashDir, name)
		original, err := s.vault.originalPath(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		before := len(s.items)
		branch := filepath.Join(dir, "note")
		if branchInfo, err := s.vault.root.Lstat(branch); err == nil && branchInfo.IsDir() {
			index, err := fs.ReadDir(s.vault.root.FS(), filepath.ToSlash(branch))
			if err != nil {
				return err
			}
			path := filepath.Join(branch, "index.md")
			virtual := true
			for _, file := range index {
				if file.Type().IsRegular() && strings.EqualFold(file.Name(), "index.md") {
					path, virtual = filepath.Join(branch, file.Name()), false
					break
				}
			}
			id, err := s.note(path, filepath.Base(filepath.Dir(original)), "", "", name, true, virtual)
			if err != nil {
				return err
			}
			if err := s.children(ctx, branch, id, "", 0, index, filepath.Base(path)); err != nil {
				return err
			}
			for i := before; i < len(s.items); i++ {
				item := &s.items[i]
				rel, err := filepath.Rel(branch, item.Path)
				if err != nil {
					return err
				}
				item.OriginalPath = filepath.Join(filepath.Dir(original), rel)
				item.Trashed = info.ModTime()
			}
		} else {
			path := filepath.Join(dir, "note.md")
			// A crash can leave the sidecar alone before a move or after restore.
			if _, err := s.note(path, trimMarkdown(filepath.Base(original)), "", "", name, false, false); errors.Is(err, fs.ErrNotExist) {
				continue
			} else if err != nil {
				return err
			}
			item := &s.items[len(s.items)-1]
			item.OriginalPath, item.Trashed = original, info.ModTime()
		}
	}
	return nil
}

func indexLink(index map[string]string, key, id string) {
	if previous, ok := index[key]; ok && previous != id {
		// Ambiguous paths or titles must stay ordinary links.
		index[key] = ""
	} else {
		index[key] = id
	}
}

type discovery struct {
	vault *Vault
	used  map[string]bool
	items []discovered
}

func (s *discovery) walk(ctx context.Context, dir, parent, project string, depth int) error {
	if depth > 38 {
		return errors.New("notes folder hierarchy is too deep")
	}
	list, err := fs.ReadDir(s.vault.root.FS(), filepath.ToSlash(dir))
	if err != nil {
		return err
	}
	var index fs.DirEntry
	for _, entry := range list {
		if entry.Type().IsRegular() && strings.EqualFold(entry.Name(), "index.md") {
			index = entry
			break
		}
	}
	if dir != "." {
		title := filepath.Base(dir)
		if index == nil && parent == "" {
			parentProject := project
			project = s.id("project", dir, "")
			s.items = append(s.items, discovered{Entry: Entry{ID: project, Path: dir, Title: title, Project: true, Folder: true, ParentID: parentProject}})
		} else {
			path := filepath.Join(dir, "index.md")
			if index != nil {
				path = filepath.Join(dir, index.Name())
			}
			var err error
			parent, err = s.note(path, title, parent, project, "", true, index == nil)
			if err != nil {
				return err
			}
		}
	}

	skip := ""
	if dir != "." && index != nil {
		skip = index.Name()
	}
	return s.children(ctx, dir, parent, project, depth, list, skip)
}

func (s *discovery) children(ctx context.Context, dir, parent, project string, depth int, list []fs.DirEntry, skip string) error {
	for _, entry := range list {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := entry.Name()
		if hidden(name) || name == skip {
			continue
		}
		path := filepath.Join(dir, name)
		switch {
		case entry.IsDir():
			if err := s.walk(ctx, path, parent, project, depth+1); err != nil {
				return err
			}
		case entry.Type().IsRegular() && isMarkdown(name):
			if _, err := s.note(path, trimMarkdown(name), parent, project, "", false, false); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *discovery) id(kind, path, preferred string) string {
	if id, err := uuid.Parse(preferred); err == nil && id.String() == strings.ToLower(preferred) && !s.used[id.String()] {
		s.used[id.String()] = true
		return id.String()
	}
	key := kind + "/" + filepath.ToSlash(path)
	for {
		id := uuid.NewSHA1(uuid.NameSpaceOID, []byte("mindmax vault/"+key)).String()
		if !s.used[id] {
			s.used[id] = true
			return id
		}
		key += "/"
	}
}

func (s *discovery) note(path, title, parent, project, preferredID string, folder, virtual bool) (string, error) {
	snapshot := Snapshot{Path: path}
	var source []byte
	var err error
	if virtual {
		snapshot.File, err = notefile.Read(nil, title, notefile.Options{})
	} else {
		snapshot, source, err = s.vault.readNote(path, title, notefile.Options{})
	}
	if err != nil {
		return "", err
	}
	note := snapshot.File
	if _, err := uuid.Parse(preferredID); err != nil {
		preferredID = note.Meta.ID
	}
	id := s.id("note", path, preferredID)
	preferred, parseErr := uuid.Parse(preferredID)
	s.items = append(s.items, discovered{Entry: Entry{
		ID: id, Path: path, Title: note.Title, ParentID: parent, ProjectID: project,
		Folder: folder, DuplicateID: parseErr == nil && id != preferred.String(),
		File: note, Digest: snapshot.Digest, Modified: snapshot.Modified, DiskConflict: snapshot.DiskConflict,
	}, source: source})
	return id, nil
}

func readOnlySource(file *notefile.File, raw []byte, title string) (*notefile.File, error) {
	if file == nil {
		file = &notefile.File{Title: title}
	}
	// Keep the full file on disk. The editor preview stays bounded even when
	// input bytes expand into multiple UTF-8 bytes during replacement.
	text := string(bytes.ToValidUTF8(raw[:min(len(raw), 64<<10)], []byte("�")))
	doc := map[string]any{"type": "doc", "content": []any{map[string]any{
		"type": "markdownSource", "attrs": map[string]string{"id": notes.NewID()},
		"content": []any{map[string]string{"type": "text", "text": strings.ReplaceAll(text, "\x00", "�")}},
	}}}
	body, err := json.Marshal(doc)
	file.Doc, file.Version, file.ReadOnly = body, 6, true
	return file, err
}

type fileLinks struct {
	from            string
	byPath, byTitle map[string]string
	paths, titles   map[string]string
}

func (l fileLinks) NoteForPath(relative string) (string, bool) {
	if relative == "" || filepath.IsAbs(relative) || filepath.VolumeName(relative) != "" {
		return "", false
	}
	path := filepath.Clean(filepath.Join(filepath.Dir(l.from), filepath.FromSlash(relative)))
	id := l.byPath[filenames.Key(path)]
	return id, filepath.IsLocal(path) && id != ""
}

func (l fileLinks) NoteForTitle(title string) (string, bool) {
	id := l.byTitle[filenames.Key(title)]
	return id, id != ""
}

func (l fileLinks) PathForNote(id string) (string, bool) {
	path, ok := l.paths[id]
	if !ok {
		return "", false
	}
	rel, err := filepath.Rel(filepath.Dir(l.from), path)
	return filepath.ToSlash(rel), err == nil
}

func (l fileLinks) TitleForNote(id string) (string, bool) {
	title, ok := l.titles[id]
	return title, ok
}
