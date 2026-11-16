// Package attachments stores private originals separately from web assets.
package attachments

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
)

const MaxFileBytes int64 = 25 << 20
const MaxAccountBytes int64 = 1 << 30
const MaxNoteFiles = 100
const MaxAccountFiles = 1000

var errTooLarge = errors.New("attachment limit")
var errContent = errors.New("unsupported attachment")
var generatedKey = regexp.MustCompile(`^(tmp|blob)-[0-9a-f]{64}$`)

// Store owns one private directory. It must be accessible only by the app user.
type Store struct{ root *os.Root }

func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return nil, errors.New("initialize private data directory")
	}
	info, err := os.Lstat(dataDir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("invalid private data directory")
	}
	parent, err := os.OpenRoot(dataDir)
	if err != nil {
		return nil, errors.New("open private data directory")
	}
	defer parent.Close()
	if err = parent.Mkdir("attachments", 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, errors.New("initialize attachment directory")
	}
	info, err = parent.Lstat("attachments")
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("invalid attachment directory")
	}
	root, err := parent.OpenRoot("attachments")
	if err != nil {
		return nil, errors.New("open attachment directory")
	}
	if err = root.Chmod(".", 0700); err != nil {
		root.Close()
		return nil, errors.New("secure attachment directory")
	}
	return &Store{root: root}, nil
}
func (s *Store) Close() error { return s.root.Close() }
func randomKey(prefix string) (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return prefix + "-" + hex.EncodeToString(b[:]), nil
}
func (s *Store) open(key string) (*os.File, error) {
	if !generatedKey.MatchString(key) || filepath.Base(key) != key {
		return nil, errors.New("invalid storage key")
	}
	info, err := s.root.Lstat(key)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("invalid storage entry")
	}
	f, err := s.root.Open(key)
	if err != nil {
		return nil, err
	}
	actual, err := f.Stat()
	if err != nil || !actual.Mode().IsRegular() || !os.SameFile(info, actual) {
		f.Close()
		return nil, errors.New("storage entry changed")
	}
	return f, nil
}
func (s *Store) remove(key string) error {
	if !generatedKey.MatchString(key) {
		return errors.New("invalid storage key")
	}
	info, err := s.root.Lstat(key)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("invalid storage entry")
	}
	return s.root.Remove(key)
}

type received struct {
	key  string
	size int64
	hash []byte
}

func (s *Store) receive(r io.Reader) (item received, err error) {
	item.key, err = randomKey("tmp")
	if err != nil {
		return item, err
	}
	f, err := s.root.OpenFile(item.key, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return item, err
	}
	defer func() {
		if f != nil {
			f.Close()
		}
		if err != nil {
			s.remove(item.key)
		}
	}()
	hash := sha256.New()
	item.size, err = io.CopyBuffer(io.MultiWriter(f, hash), io.LimitReader(r, MaxFileBytes+1), make([]byte, 32<<10))
	if err != nil {
		return item, err
	}
	if item.size > MaxFileBytes {
		return item, errTooLarge
	}
	if item.size == 0 {
		return item, errContent
	}
	if err = f.Sync(); err != nil {
		return item, err
	}
	if err = f.Close(); err != nil {
		f = nil
		return item, err
	}
	f = nil
	item.hash = hash.Sum(nil)
	return item, nil
}

// publish is called while holding the shared database GC lock. A reserved random
// target prevents replacing an existing original even if randomness collided.
func (s *Store) publish(temp string) (string, error) {
	key, err := randomKey("blob")
	if err != nil {
		return "", err
	}
	f, err := s.root.OpenFile(key, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	if err = f.Close(); err != nil {
		s.remove(key)
		return "", err
	}
	if err = s.root.Rename(temp, key); err != nil {
		s.remove(key)
		return "", err
	}
	dir, err := s.root.Open(".")
	if err != nil {
		return key, err
	}
	defer dir.Close()
	return key, dir.Sync()
}
