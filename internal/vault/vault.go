// Package vault owns the on-disk Markdown note tree.
package vault

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/grejojoby/mindmax/internal/filenames"
	"github.com/grejojoby/mindmax/internal/notefile"
	"github.com/grejojoby/mindmax/internal/notes"
)

type Digest [sha256.Size]byte

var ErrOutsideChange = errors.New("note changed on disk")

// Conflict reports where the proposed bytes were saved. Paths are relative to the vault.
type Conflict struct{ Path, Draft string }

func (e *Conflict) Error() string { return ErrOutsideChange.Error() }
func (e *Conflict) Unwrap() error { return ErrOutsideChange }

type Vault struct {
	root *os.Root
	mu   sync.Mutex
}

// Open opens an existing notes directory. Root confines all access to that directory.
func Open(path string) (*Vault, error) {
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	return &Vault{root: root}, nil
}

func (v *Vault) Close() error { return v.root.Close() }

// Available chooses a stem shared by the file and folder forms of a note. A
// current entry in the same directory can keep its name or change only case.
func (v *Vault) Available(dir, title, current string, reserved ...string) (string, error) {
	parent, err := v.root.Open(dir)
	if err != nil {
		return "", err
	}
	defer parent.Close()
	entries, err := parent.ReadDir(-1)
	if err != nil {
		return "", err
	}
	// A leaf named index.md would turn its containing project into a note.
	taken := append([]string{"index"}, reserved...)
	for _, entry := range entries {
		name := entry.Name()
		if filepath.Join(dir, name) == current {
			continue
		}
		taken = append(taken, name)
		if isMarkdown(name) {
			taken = append(taken, trimMarkdown(name))
		}
	}
	stem, _ := filenames.Name(title)
	return filenames.Unique(stem, taken), nil
}

func isMarkdown(name string) bool     { return strings.EqualFold(filepath.Ext(name), ".md") }
func trimMarkdown(name string) string { return strings.TrimSuffix(name, filepath.Ext(name)) }

func openRegular(dir *os.Root, name string) (*os.File, error) {
	entry, err := dir.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !entry.Mode().IsRegular() {
		return nil, ErrOutsideChange
	}
	f, err := dir.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || !os.SameFile(entry, info) {
		f.Close()
		return nil, ErrOutsideChange
	}
	return f, nil
}

func digest(dir *os.Root, name string) (Digest, error) {
	f, err := openRegular(dir, name)
	if err != nil {
		return Digest{}, err
	}
	defer f.Close()
	hash := sha256.New()
	limit := int64(notefile.MaxBytes)
	if filepath.Ext(name) == ".json" || strings.Contains(name, ".json.") {
		limit = 16 << 20
	}
	n, err := io.Copy(hash, io.LimitReader(f, limit+1))
	if err != nil {
		return Digest{}, err
	}
	if n > limit {
		return Digest{}, ErrOutsideChange
	}
	var sum Digest
	hash.Sum(sum[:0])
	return sum, nil
}

func unchanged(dir *os.Root, name string, expected Digest) (bool, error) {
	actual, err := digest(dir, name)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrOutsideChange) {
		return false, nil
	}
	return actual == expected && err == nil, err
}

// Save publishes Markdown using a temporary file in the destination directory.
// A nil expected digest means the destination must not already exist.
func (v *Vault) Save(path string, expected *Digest, content []byte) (Digest, error) {
	if !visibleNotePath(path) {
		return Digest{}, errors.New("invalid note path")
	}
	return v.saveBytes(path, expected, content)
}

func (v *Vault) saveBytes(path string, expected *Digest, content []byte) (Digest, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.save(path, expected, content, nil)
}

// beforePublish is a test seam after fsync and the hash check, immediately
// before publication.
func (v *Vault) save(path string, expected *Digest, content []byte, beforePublish func() error) (Digest, error) {
	if !filepath.IsLocal(path) || filepath.Clean(path) != path {
		return Digest{}, errors.New("invalid path")
	}
	parent, err := v.root.OpenRoot(filepath.Dir(path))
	if err != nil {
		return Digest{}, err
	}
	defer parent.Close()
	dir, err := parent.Open(".")
	if err != nil {
		return Digest{}, err
	}
	defer dir.Close()

	name := filepath.Base(path)
	sum := sha256.Sum256(content)
	if expected != nil && sum == *expected {
		same, err := unchanged(parent, name, *expected)
		if err != nil {
			return Digest{}, err
		}
		if !same {
			return Digest{}, v.keepDraft(path, content)
		}
		return sum, nil
	}
	temp := "." + notes.NewID() + filepath.Ext(name) + ".mindmax-tmp"
	if err := writeNew(parent, temp, content); err != nil {
		return Digest{}, err
	}
	cleanTemp := true
	defer func() {
		if cleanTemp {
			_ = parent.Remove(temp)
		}
	}()
	if expected != nil {
		same, err := unchanged(parent, name, *expected)
		if err != nil {
			return Digest{}, err
		}
		if !same {
			return Digest{}, v.keepDraft(path, content)
		}
	}
	if beforePublish != nil {
		if err := beforePublish(); err != nil {
			return Digest{}, err
		}
	}
	if expected == nil {
		if err := renameExclusive(dir, temp, dir, name); errors.Is(err, fs.ErrExist) {
			return Digest{}, v.keepDraft(path, content)
		} else if err != nil {
			return Digest{}, err
		}
	} else {
		if err := exchange(dir, temp, name); errors.Is(err, fs.ErrNotExist) {
			return Digest{}, v.keepDraft(path, content)
		} else if err != nil {
			return Digest{}, err
		}
		// An outside editor may publish between the check and the exchange.
		// The exchange retains that inode so we can put it back.
		cleanTemp = false
		same, err := unchanged(parent, temp, *expected)
		if err != nil {
			return Digest{}, err
		}
		if !same {
			draft := v.keepDraft(path, content)
			ours, err := unchanged(parent, name, sum)
			if err != nil {
				return Digest{}, errors.Join(draft, err)
			}
			if !ours {
				return Digest{}, errors.Join(draft, fmt.Errorf("displaced version retained as %s", filepath.Join(filepath.Dir(path), temp)))
			}
			if err := exchange(dir, temp, name); err != nil {
				return Digest{}, errors.Join(draft, err)
			}
			// A further outside write may have raced with the restore. Keep it
			// if the bytes moved back to the temporary name differ from ours.
			cleanTemp, _ = unchanged(parent, temp, sum)
			return Digest{}, errors.Join(draft, dir.Sync())
		}
	}
	if err := dir.Sync(); err != nil {
		return Digest{}, err
	}
	cleanTemp = true
	return sum, nil
}

func visibleNotePath(path string) bool {
	if !filepath.IsLocal(path) || filepath.Clean(path) != path || !isMarkdown(path) {
		return false
	}
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if hidden(part) {
			return false
		}
	}
	return true
}

func writeNew(dir *os.Root, path string, content []byte) (err error) {
	f, err := dir.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, f.Close())
		if err != nil {
			_ = dir.Remove(path)
		}
	}()
	if _, err := f.Write(content); err != nil {
		return err
	}
	return f.Sync()
}

func (v *Vault) keepDraft(path string, content []byte) error {
	const conflicts = ".mindmax/conflicts"
	if err := v.ensureInternalDir(conflicts); err != nil {
		return errors.Join(ErrOutsideChange, err)
	}
	dir, err := v.root.Open(conflicts)
	if err != nil {
		return errors.Join(ErrOutsideChange, err)
	}
	defer dir.Close()
	draft := filepath.Join(conflicts, notes.NewID()+".md")
	if err := writeNew(v.root, draft, content); err != nil {
		return errors.Join(ErrOutsideChange, err)
	}
	if err := dir.Sync(); err != nil {
		return errors.Join(ErrOutsideChange, err)
	}
	return &Conflict{Path: path, Draft: draft}
}

// Ensure each internal name is a real directory and persist new directory
// entries before publishing a recovery file inside them.
func (v *Vault) ensureInternalDir(dir string) error {
	parent := "."
	for _, name := range strings.Split(filepath.ToSlash(dir), "/") {
		path := filepath.Join(parent, name)
		err := v.root.Mkdir(path, 0o700)
		if err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		info, statErr := v.root.Lstat(path)
		if statErr != nil {
			return statErr
		}
		if !info.IsDir() {
			return fmt.Errorf("not a directory: %s", path)
		}
		if err == nil {
			if err := v.syncDir(parent); err != nil {
				return err
			}
		}
		parent = path
	}
	return nil
}

func (v *Vault) syncDir(path string) error {
	dir, err := v.root.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
