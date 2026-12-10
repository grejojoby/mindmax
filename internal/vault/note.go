package vault

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"time"

	"github.com/grejojoby/mindmax/internal/notefile"
	"github.com/grejojoby/mindmax/internal/notes"
)

type Snapshot struct {
	Path         string
	Digest       *Digest
	File         *notefile.File
	Modified     time.Time
	DiskConflict string
}

// ReadNote reads the file and keeps the original Markdown spans for the next
// editor save. The digest identifies the bytes in this snapshot.
func (v *Vault) ReadNote(path string, opts notefile.Options) (Snapshot, error) {
	if !visibleNotePath(path) {
		return Snapshot{}, errors.New("invalid note path")
	}
	title := trimMarkdown(filepath.Base(path))
	if stringsEqualIndex(path) && filepath.Dir(path) != "." {
		title = filepath.Base(filepath.Dir(path))
	}
	snapshot, _, err := v.readNote(path, title, opts)
	return snapshot, err
}

func (v *Vault) readNote(path, title string, opts notefile.Options) (Snapshot, []byte, error) {
	snapshot := Snapshot{Path: path}
	f, err := openRegular(v.root, path)
	if err != nil {
		return snapshot, nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return snapshot, nil, err
	}
	snapshot.Modified = info.ModTime()
	source, err := io.ReadAll(io.LimitReader(f, notefile.MaxBytes+1))
	if err != nil {
		return snapshot, nil, err
	}
	latest, err := v.root.Lstat(path)
	if err != nil || !latest.Mode().IsRegular() || stamp(latest) != stamp(info) {
		return snapshot, nil, ErrOutsideChange
	}
	if len(source) <= notefile.MaxBytes {
		d := Digest(sha256.Sum256(source))
		snapshot.Digest = &d
	}
	file, err := notefile.Read(source, title, opts)
	if mergeConflict(source) {
		snapshot.DiskConflict = "merge"
	}
	if errors.Is(err, notefile.ErrNotUTF8) || len(source) > notefile.MaxBytes || snapshot.DiskConflict == "merge" {
		file, err = readOnlySource(file, source, title)
	}
	snapshot.File = file
	return snapshot, source, err
}

// SaveNote rewrites only the Markdown spans changed since the editor read the
// file. A snapshot is optional for a new file.
func (v *Vault) SaveNote(path string, before *Snapshot, meta notefile.Meta, doc json.RawMessage, opts notefile.Options) (Digest, error) {
	if len(doc) > notes.MaxContentBytes {
		return Digest{}, errors.New("note content exceeds the editor limit")
	}
	if _, err := notes.ValidateDocument(doc); err != nil {
		return Digest{}, err
	}
	var content []byte
	var expected *Digest
	var err error
	if before == nil {
		content, err = notefile.Write(meta, doc, opts)
	} else {
		if before.Path != path || before.File == nil || before.File.ReadOnly || before.Digest == nil {
			return Digest{}, notefile.ErrReadOnly
		}
		expected = before.Digest
		content, err = before.File.Write(meta, doc, opts)
	}
	if err != nil {
		return Digest{}, err
	}
	if len(content) > notefile.MaxBytes {
		return Digest{}, errors.New("Markdown exceeds the file limit")
	}
	return v.Save(path, expected, content)
}

// mergeConflict recognizes unresolved Git markers at the start of a line,
// excluding fenced code examples and incomplete marker sequences.
func mergeConflict(src []byte) bool {
	var fence byte
	var width, state int
	for line := range bytes.SplitSeq(src, []byte("\n")) {
		line = bytes.TrimSuffix(line, []byte("\r"))
		trimmed := bytes.TrimLeft(line, " ")
		if len(line)-len(trimmed) <= 3 && len(trimmed) >= 3 && (trimmed[0] == 96 || trimmed[0] == '~') {
			n := 1
			for n < len(trimmed) && trimmed[n] == trimmed[0] {
				n++
			}
			if n >= 3 && fence == 0 {
				fence, width = trimmed[0], n
				continue
			}
			if fence == trimmed[0] && n >= width && len(bytes.TrimSpace(trimmed[n:])) == 0 {
				fence = 0
				continue
			}
		}
		if fence != 0 {
			continue
		}
		switch {
		case bytes.HasPrefix(line, []byte("<<<<<<< ")):
			state = 1
		case state == 1 && bytes.Equal(line, []byte("=======")):
			state = 2
		case state == 2 && bytes.HasPrefix(line, []byte(">>>>>>> ")):
			return true
		}
	}
	return false
}
