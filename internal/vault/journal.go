package vault

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/grejojoby/mindmax/internal/filenames"
	"github.com/grejojoby/mindmax/internal/notes"
)

const operations = ".mindmax/operations"

type journal struct {
	v    *Vault
	id   string
	dir  string
	next int
}

type inverse struct {
	Kind, From, To, Backup string
	Before, After          *Digest
	Identity               [2]uint64
}

func (v *Vault) startJournal(namespace, committed string) (*journal, error) {
	parent := filepath.Join(operations, namespace)
	if err := v.recoverJournals(parent, committed); err != nil {
		return nil, err
	}
	id := notes.NewID()
	dir := filepath.Join(parent, id)
	if err := v.ensureInternalDir(dir); err != nil {
		return nil, err
	}
	return &journal{v: v, id: id, dir: dir}, nil
}

func (j *journal) record(step inverse) error {
	j.next++
	raw, err := json.Marshal(step)
	if err != nil {
		return err
	}
	path := filepath.Join(j.dir, fmt.Sprintf("%08d.json", j.next))
	if err := writeNew(j.v.root, path+".tmp", raw); err != nil {
		return err
	}
	if err := j.v.root.Rename(path+".tmp", path); err != nil {
		return err
	}
	return j.v.syncDir(j.dir)
}

func (j *journal) mkdir(path string) error {
	if path == "." {
		return nil
	}
	info, err := j.v.root.Lstat(path)
	if err == nil && info.IsDir() {
		return nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		if err == nil {
			err = fs.ErrExist
		}
		return err
	}
	if err := j.mkdir(filepath.Dir(path)); err != nil {
		return err
	}
	return j.createDirectory(path)
}

func (j *journal) createDirectory(path string) error {
	temp := filepath.Join(j.dir, "dir-"+notes.NewID())
	if err := j.v.root.Mkdir(temp, 0o700); err != nil {
		return err
	}
	if err := j.v.syncDir(j.dir); err != nil {
		return err
	}
	return j.rename(temp, path)
}

func (j *journal) rename(from, to string) error {
	if from == to {
		return nil
	}
	if err := j.mkdir(filepath.Dir(to)); err != nil {
		return err
	}
	if filenames.Key(from) == filenames.Key(to) {
		temp := filepath.Join(filepath.Dir(from), "."+notes.NewID()+".mindmax-tmp")
		if err := j.rename(from, temp); err != nil {
			return err
		}
		return j.rename(temp, to)
	}
	info, err := j.v.root.Lstat(from)
	if err != nil {
		return err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return ErrOutsideChange
	}
	if err := j.record(inverse{Kind: "move", From: from, To: to, Identity: fileIdentity(info)}); err != nil {
		return err
	}
	return j.v.rename(from, to)
}

func (v *Vault) rename(from, to string) error {
	src, err := v.root.Open(filepath.Dir(from))
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := v.root.Open(filepath.Dir(to))
	if err != nil {
		return err
	}
	defer dst.Close()
	if err := renameExclusive(src, filepath.Base(from), dst, filepath.Base(to)); err != nil {
		return err
	}
	return errors.Join(src.Sync(), dst.Sync())
}

func (j *journal) stash(path string) error {
	if _, err := j.v.root.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return j.rename(path, filepath.Join(j.dir, "removed-"+notes.NewID()))
}

func (j *journal) publishNew(path string, raw []byte) error {
	temp := filepath.Join(j.dir, "new-"+notes.NewID())
	if err := writeNew(j.v.root, temp, raw); err != nil {
		return err
	}
	if err := j.v.syncDir(j.dir); err != nil {
		return err
	}
	return j.rename(temp, path)
}

func (j *journal) save(path string, expected *Digest, oldRaw, raw []byte) (Digest, error) {
	next := Digest(sha256.Sum256(raw))
	if expected != nil && *expected == next {
		return j.v.saveBytes(path, expected, raw)
	}
	step := inverse{Kind: "save", To: path, Before: expected, After: &next}
	if expected != nil {
		step.Backup = filepath.Join(j.dir, "original-"+notes.NewID()+filepath.Ext(path))
		if Digest(sha256.Sum256(oldRaw)) != *expected {
			return Digest{}, j.v.keepDraft(path, raw)
		}
		// Keep the original inode alive. An earlier move in this transaction
		// can then be reversed after restoring these bytes.
		if err := j.v.root.Link(path, step.Backup); err != nil {
			return Digest{}, err
		}
	}
	if err := j.record(step); err != nil {
		return Digest{}, err
	}
	return j.v.saveBytes(path, expected, raw)
}

func (j *journal) finish(committed bool) error {
	if !committed {
		list, err := fs.ReadDir(j.v.root.FS(), filepath.ToSlash(j.dir))
		if err != nil {
			return err
		}
		slices.Reverse(list)
		for _, entry := range list {
			if filepath.Ext(entry.Name()) != ".json" {
				continue
			}
			raw, err := j.v.root.ReadFile(filepath.Join(j.dir, entry.Name()))
			if err != nil {
				return err
			}
			var step inverse
			if err := json.Unmarshal(raw, &step); err != nil {
				return err
			}
			if err := j.undo(step); err != nil {
				return err
			}
			if err := j.v.root.Remove(filepath.Join(j.dir, entry.Name())); err != nil {
				return err
			}
			if err := j.v.syncDir(j.dir); err != nil {
				return err
			}
		}
	}
	return errors.Join(j.v.root.RemoveAll(j.dir), j.v.syncDir(filepath.Dir(j.dir)))
}

func (j *journal) undo(step inverse) error {
	switch step.Kind {
	case "move":
		// An occupied source means the original move failed, was already
		// undone, or an outside writer used that name. Never replace it.
		if _, err := j.v.root.Lstat(step.From); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		info, err := j.v.root.Lstat(step.To)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if fileIdentity(info) != step.Identity {
			return nil
		}
		if info.IsDir() && filepath.Dir(step.From) == j.dir && strings.HasPrefix(filepath.Base(step.From), "dir-") {
			// An outside writer may have added files inside the new directory.
			// Remove can only remove it while it is empty.
			_ = j.v.root.Remove(step.To)
			return nil
		}
		return j.v.rename(step.To, step.From)
	case "save":
		current, err := digest(j.v.root, step.To)
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrOutsideChange) {
			return nil
		}
		if err != nil || step.After == nil || current != *step.After {
			return err
		}
		if step.Before == nil {
			// Keep bytes in the journal until it is collected.
			return j.v.rename(step.To, filepath.Join(j.dir, "undone-"+notes.NewID()))
		}
		root, err := j.v.root.Open(".")
		if err != nil {
			return err
		}
		defer root.Close()
		if err := exchange(root, step.To, step.Backup); err != nil {
			return err
		}
		// If another writer published between the check and the exchange,
		// preserve the displaced bytes in the conflict area.
		displaced, err := digest(j.v.root, step.Backup)
		if err != nil || displaced != current {
			const conflicts = ".mindmax/conflicts"
			if err := j.v.ensureInternalDir(conflicts); err != nil {
				return err
			}
			if err := j.v.rename(step.Backup, filepath.Join(conflicts, notes.NewID()+filepath.Ext(step.To))); err != nil {
				return err
			}
		}
		return errors.Join(j.v.syncDir(filepath.Dir(step.To)), j.v.syncDir(j.dir))
	default:
		return errors.New("invalid notes-folder transaction")
	}
}

func (v *Vault) recoverJournals(parent, committed string) error {
	list, err := fs.ReadDir(v.root.FS(), filepath.ToSlash(parent))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range list {
		if !entry.IsDir() || hidden(entry.Name()) {
			continue
		}
		j := journal{v: v, id: entry.Name(), dir: filepath.Join(parent, entry.Name())}
		if err := j.finish(j.id == committed); err != nil {
			return err
		}
	}
	return nil
}
