package meetings

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/grejojoby/mindmax/internal/database"
)

const (
	MaxChunkBytes int64 = 8 << 20
	MaxAudioBytes int64 = 512 << 20
	maxParts            = 50
	maxChunkIndex       = 19999
)

// Store keeps private audio chunks under MINDMAX_DATA_DIR/meetings. Chunk names are
// generated from validated numbers and a UUID, never from client text.
type Store struct {
	dir         string
	work        string
	root        *os.Root
	folderAudio func(string) (*os.Root, error)
}

func OpenStore(dataDir string) (*Store, error) {
	dir := filepath.Join(dataDir, "meetings")
	work := filepath.Join(dir, "work")
	if err := os.MkdirAll(work, 0700); err != nil {
		return nil, errors.New("initialize meeting storage")
	}
	for _, d := range []string{dir, work} {
		info, err := os.Lstat(d)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("invalid meeting storage directory")
		}
		_ = os.Chmod(d, 0700)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, errors.New("open meeting storage")
	}
	s := &Store{dir: dir, work: work, root: root}
	s.sweep()
	return s, nil
}

// sweep removes scratch files left by an interrupted process.
func (s *Store) sweep() {
	if entries, err := os.ReadDir(s.work); err == nil {
		for _, e := range entries {
			_ = os.Remove(filepath.Join(s.work, e.Name()))
		}
	}
	if entries, err := os.ReadDir(s.dir); err == nil {
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "tmp-") {
				_ = os.Remove(filepath.Join(s.dir, e.Name()))
			}
		}
	}
}

func (s *Store) Close() error { return s.root.Close() }

func (s *Store) WithFolderAudio(open func(string) (*os.Root, error)) { s.folderAudio = open }

func (s *Store) openChunk(meeting string, part, index int) (*os.File, error) {
	key := chunkName(meeting, part, index)
	if s.folderAudio != nil {
		root, err := s.folderAudio(meeting)
		if err == nil {
			defer root.Close()
			return root.Open(key)
		}
		if !errors.Is(err, database.ErrNoRows) {
			return nil, err
		}
	}
	return s.root.Open(key)
}

func chunkName(meeting string, part, idx int) string {
	return fmt.Sprintf("c-%s-%d-%d", meeting, part, idx)
}

type receivedChunk struct {
	tmp  string
	size int64
	sum  []byte
}

func (s *Store) receive(r io.Reader) (c receivedChunk, err error) {
	var b [16]byte
	if _, err = rand.Read(b[:]); err != nil {
		return
	}
	c.tmp = "tmp-" + hex.EncodeToString(b[:])
	f, err := s.root.OpenFile(c.tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return
	}
	defer func() {
		f.Close()
		if err != nil {
			_ = s.root.Remove(c.tmp)
		}
	}()
	h := sha256.New()
	c.size, err = io.Copy(io.MultiWriter(f, h), io.LimitReader(r, MaxChunkBytes+1))
	if err != nil {
		return
	}
	if c.size <= MaxChunkBytes {
		err = f.Sync()
	}
	c.sum = h.Sum(nil)
	return
}

func (s *Store) discard(tmp string) { _ = s.root.Remove(tmp) }

func (s *Store) publish(tmp, meeting string, part, idx int) error {
	return s.root.Rename(tmp, chunkName(meeting, part, idx))
}

func (s *Store) head(meeting string, part, idx int) ([]byte, error) {
	f, err := s.openChunk(meeting, part, idx)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, 16)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	return buf[:n], nil
}

// concat joins one part's chunks, in order, into a scratch file for decoding.
func (s *Store) concat(meeting string, part, count int) (string, error) {
	out, err := os.CreateTemp(s.work, "part-*.bin")
	if err != nil {
		return "", err
	}
	for i := 0; i < count; i++ {
		f, err := s.openChunk(meeting, part, i)
		if err == nil {
			_, err = io.Copy(out, f)
			f.Close()
		}
		if err != nil {
			out.Close()
			os.Remove(out.Name())
			return "", err
		}
	}
	return out.Name(), out.Close()
}
