package vault

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/grejojoby/mindmax/internal/filenames"
	"github.com/grejojoby/mindmax/internal/notes"
)

// MoveFile moves one note across vault directories. The destination must be
// free and the source must still match the indexed bytes.
func (v *Vault) MoveFile(from, to string, expected Digest) error {
	if !visibleNotePath(from) || !visibleNotePath(to) {
		return errors.New("invalid note path")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.moveFile(from, to, expected)
}

func (v *Vault) moveFile(from, to string, expected Digest) error {
	if !filepath.IsLocal(from) || !filepath.IsLocal(to) || !isMarkdown(from) || !isMarkdown(to) {
		return errors.New("invalid note path")
	}
	fromDir, err := v.root.OpenRoot(filepath.Dir(from))
	if err != nil {
		return err
	}
	defer fromDir.Close()
	toDir, err := v.root.OpenRoot(filepath.Dir(to))
	if err != nil {
		return err
	}
	defer toDir.Close()
	oldName, newName := filepath.Base(from), filepath.Base(to)
	match, err := unchanged(fromDir, oldName, expected)
	if err != nil {
		return err
	}
	if !match {
		return ErrOutsideChange
	}
	from, to = filepath.Clean(from), filepath.Clean(to)
	if from == to {
		return nil
	}
	source, err := fromDir.Open(".")
	if err != nil {
		return err
	}
	defer source.Close()
	dest, err := toDir.Open(".")
	if err != nil {
		return err
	}
	defer dest.Close()

	if filepath.Dir(from) == filepath.Dir(to) && filenames.Key(oldName) == filenames.Key(newName) {
		if err := caseRename(source, oldName, newName); err != nil {
			return err
		}
	} else if err := renameExclusive(source, oldName, dest, newName); err != nil {
		return err
	}
	match, err = unchanged(toDir, newName, expected)
	if err != nil || !match {
		// The moved name still holds the outside bytes. Restore their original
		// location only when it has not already been filled by another editor.
		var rollback error
		if filepath.Dir(from) == filepath.Dir(to) && filenames.Key(oldName) == filenames.Key(newName) {
			rollback = caseRename(dest, newName, oldName)
		} else {
			rollback = renameExclusive(dest, newName, source, oldName)
		}
		return errors.Join(ErrOutsideChange, err, rollback, source.Sync(), dest.Sync())
	}
	return errors.Join(source.Sync(), dest.Sync())
}

func caseRename(dir *os.File, oldName, newName string) error {
	tmp := "." + notes.NewID() + ".mindmax-tmp"
	if err := renameExclusive(dir, oldName, dir, tmp); err != nil {
		return err
	}
	if err := renameExclusive(dir, tmp, dir, newName); err != nil {
		if restore := renameExclusive(dir, tmp, dir, oldName); restore != nil {
			return errors.Join(err, fmt.Errorf("note retained as %s: %w", tmp, restore))
		}
		return err
	}
	return nil
}

// Promote gives a leaf a directory for its sub-notes. The parent keeps its bytes
// and stable ID when it moves from Title.md to Title/index.md.
func (v *Vault) Promote(path string, expected Digest) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !visibleNotePath(path) || stringsEqualIndex(path) {
		return "", errors.New("invalid leaf note path")
	}
	dir := trimMarkdown(path)
	if err := v.root.Mkdir(dir, 0o700); err != nil {
		return "", err
	}
	index := filepath.Join(dir, "index.md")
	if err := v.moveFile(path, index, expected); err != nil {
		// Remove only an empty directory. On partial moves, preserve its files.
		_ = v.root.Remove(dir)
		return "", err
	}
	return index, nil
}

func stringsEqualIndex(path string) bool {
	return filenames.Key(filepath.Base(path)) == "index.md"
}

// TrashFile records the original path in a sidecar before moving a leaf into
// hidden trash. Trashing a subtree requires a higher-level transaction.
func (v *Vault) TrashFile(id, path string, expected Digest) error {
	if id == "" || filepath.Base(id) != id || !filepath.IsLocal(id) || hidden(id) ||
		!visibleNotePath(path) || stringsEqualIndex(path) {
		return errors.New("invalid file trash request")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	dir := filepath.Join(".mindmax", "trash", id)
	if err := v.ensureInternalDir(filepath.Dir(dir)); err != nil {
		return err
	}
	if err := v.root.Mkdir(dir, 0o700); err != nil {
		return err
	}
	if err := v.syncDir(filepath.Dir(dir)); err != nil {
		_ = v.root.Remove(dir)
		return err
	}
	manifest := filepath.Join(dir, "original-path")
	if err := writeNew(v.root, manifest, []byte(path)); err != nil {
		_ = v.root.Remove(dir)
		return err
	}
	dest := filepath.Join(dir, "note.md")
	if err := v.moveFile(path, dest, expected); err != nil {
		if _, statErr := v.root.Lstat(dest); errors.Is(statErr, fs.ErrNotExist) {
			_ = v.root.Remove(manifest)
			_ = v.root.Remove(dir)
		}
		return err
	}
	return nil
}

// RestoreFile restores a leaf to its recorded path. An existing replacement at
// that path or a modified trash copy leaves the trash entry available for retry.
func (v *Vault) RestoreFile(id string, expected Digest) (string, error) {
	if id == "" || filepath.Base(id) != id || !filepath.IsLocal(id) || hidden(id) {
		return "", errors.New("invalid trash ID")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	dir := filepath.Join(".mindmax", "trash", id)
	path, err := v.originalPath(dir)
	if err != nil {
		return "", err
	}
	if err := v.moveFile(filepath.Join(dir, "note.md"), path, expected); err != nil {
		return "", err
	}
	_ = v.root.Remove(filepath.Join(dir, "original-path"))
	_ = v.root.Remove(dir)
	return path, nil
}

func (v *Vault) originalPath(dir string) (string, error) {
	const maxPath = 4096
	f, err := openRegular(v.root, filepath.Join(dir, "original-path"))
	if err != nil {
		return "", err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxPath+1))
	if err != nil {
		return "", err
	}
	path := string(raw)
	if len(raw) > maxPath || !visibleNotePath(path) {
		return "", errors.New("invalid original path")
	}
	return path, nil
}
