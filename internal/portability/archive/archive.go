// Package archive reads an uploaded .zip of a folder for import. It is hostile-input code:
// every limit is checked before content is read, declared sizes are never trusted, and an
// archive that tries path traversal, symlinks, encryption or name collisions is rejected whole.
package archive

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Limits bound what one archive may cost. Zero fields are not "unlimited"; use DefaultLimits.
type Limits struct {
	MaxArchiveBytes int64 // the compressed upload
	MaxFiles        int   // entries, directories included
	MaxTotalBytes   int64 // sum of declared uncompressed sizes
	MaxFileBytes    int64 // larger files are skipped, not rejected
	MaxPathBytes    int
	MaxDepth        int   // path segments
	MaxRatio        int64 // uncompressed/compressed for files over RatioFloor
}

const RatioFloor = 1 << 20

func DefaultLimits() Limits {
	return Limits{
		MaxArchiveBytes: 200 << 20,
		MaxFiles:        20000,
		MaxTotalBytes:   1 << 30,
		MaxFileBytes:    25 << 20, // the attachment size cap
		MaxPathBytes:    512,
		MaxDepth:        16,
		MaxRatio:        100,
	}
}

// Rejected means the whole archive is refused. Path is empty for archive-level reasons.
type Rejected struct{ Reason, Path string }

func (e *Rejected) Error() string {
	if e.Path == "" {
		return "archive rejected: " + e.Reason
	}
	return fmt.Sprintf("archive rejected: %s (%s)", e.Reason, e.Path)
}

// Skipped is an entry left out of the import that does not make the archive unsafe.
type Skipped struct{ Path, Reason string }

type File struct {
	Path string // cleaned, slash-separated, relative
	Size int64  // declared uncompressed size
	zf   *zip.File
}

type Archive struct {
	Files   []File
	Skipped []Skipped
}

func reject(reason, path string) error { return &Rejected{Reason: reason, Path: path} }

// Open validates the whole central directory. It reads no file content.
func Open(r io.ReaderAt, size int64, lim Limits) (*Archive, error) {
	if size > lim.MaxArchiveBytes {
		return nil, reject("the upload is larger than the limit", "")
	}
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return nil, reject("this is not a readable zip file", "")
	}
	if len(zr.File) > lim.MaxFiles {
		return nil, reject("the archive has too many files", "")
	}
	out := &Archive{}
	seen, dirs := map[string]string{}, map[string]string{}
	var total int64
	for _, f := range zr.File {
		name := f.Name
		isDir := strings.HasSuffix(name, "/")
		clean, err := cleanPath(strings.TrimSuffix(name, "/"), lim)
		if err != nil {
			return nil, err
		}
		if f.Flags&0x1 != 0 {
			return nil, reject("encrypted entries are not supported", clean)
		}
		mode := f.Mode()
		if mode&os.ModeSymlink != 0 {
			return nil, reject("symbolic links are not allowed", clean)
		}
		if !isDir && !mode.IsRegular() {
			return nil, reject("special files are not allowed", clean)
		}
		key := fold(clean)
		if prior, dup := seen[key]; dup {
			return nil, reject("two entries differ only by case or Unicode form ("+prior+")", clean)
		}
		seen[key] = clean
		// Folders collide too: "Docs/a.md" and "docs/b.md" would merge on a case-insensitive disk.
		parts := strings.Split(clean, "/")
		for i := 1; i < len(parts); i++ {
			dir := strings.Join(parts[:i], "/")
			if prior, ok := dirs[fold(dir)]; ok && prior != dir {
				return nil, reject("two folders differ only by case or Unicode form ("+prior+")", clean)
			}
			dirs[fold(dir)] = dir
		}
		if isDir {
			continue
		}
		if reason := junk(clean); reason != "" {
			out.Skipped = append(out.Skipped, Skipped{clean, reason})
			continue
		}
		declared := int64(f.UncompressedSize64)
		if f.UncompressedSize64 > uint64(lim.MaxTotalBytes) {
			return nil, reject("the archive expands beyond the limit", "")
		}
		total += declared
		if total > lim.MaxTotalBytes {
			return nil, reject("the archive expands beyond the limit", "")
		}
		if declared > RatioFloor && (f.CompressedSize64 == 0 || declared/int64(f.CompressedSize64) > lim.MaxRatio) {
			return nil, reject("an entry is compressed at a suspicious ratio", clean)
		}
		if declared > lim.MaxFileBytes {
			out.Skipped = append(out.Skipped, Skipped{clean, "file-too-large"})
			continue
		}
		out.Files = append(out.Files, File{Path: clean, Size: declared, zf: f})
	}
	return out, nil
}

// fold is the comparison form for collision checks: Unicode-normalised and lower-cased.
func fold(p string) string { return strings.ToLower(norm.NFC.String(p)) }

// cleanPath accepts only plain relative slash paths.
func cleanPath(p string, lim Limits) (string, error) {
	switch {
	case p == "":
		return "", reject("an entry has an empty name", "")
	case !utf8.ValidString(p):
		return "", reject("an entry name is not valid UTF-8", "")
	case len(p) > lim.MaxPathBytes:
		return "", reject("a path is too long", p[:min(len(p), 80)])
	case strings.ContainsRune(p, '\\'):
		return "", reject("a path uses backslashes", p)
	case strings.HasPrefix(p, "/"):
		return "", reject("an absolute path", p)
	case len(p) >= 2 && p[1] == ':' && unicode.IsLetter(rune(p[0])):
		return "", reject("a drive path", p)
	}
	segments := strings.Split(p, "/")
	if len(segments) > lim.MaxDepth {
		return "", reject("folders are nested too deeply", p)
	}
	for _, s := range segments {
		if s == "" || s == "." || s == ".." {
			return "", reject("a path escapes or repeats separators", p)
		}
		if strings.ContainsFunc(s, unicode.IsControl) {
			return "", reject("a path contains control characters", p)
		}
	}
	return p, nil
}

// junk names files that are never content: OS metadata and tool state.
func junk(p string) string {
	for s := range strings.SplitSeq(p, "/") {
		switch {
		case s == "__MACOSX" || s == ".DS_Store" || s == "Thumbs.db" || s == "desktop.ini":
			return "system-file"
		case s == ".git" || s == ".obsidian" || s == ".trash" || s == "node_modules":
			return "tool-folder"
		case strings.HasPrefix(s, "._"):
			return "system-file"
		}
	}
	return ""
}

var ErrTooLarge = errors.New("entry is larger than expected")

// Read returns the entry's bytes, never more than max or the declared size.
func (f File) Read(max int64) ([]byte, error) {
	limit := min(max, f.Size)
	rc, err := f.zf.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, ErrTooLarge
	}
	return data, nil
}

// Open streams the entry, ending with an error if it expands beyond its declared size.
func (f File) Open() (io.ReadCloser, error) {
	rc, err := f.zf.Open()
	if err != nil {
		return nil, err
	}
	return &bounded{rc: rc, left: f.Size}, nil
}

type bounded struct {
	rc   io.ReadCloser
	left int64
}

func (b *bounded) Read(p []byte) (int, error) {
	if b.left < 0 {
		return 0, ErrTooLarge
	}
	if int64(len(p)) > b.left+1 {
		p = p[:b.left+1]
	}
	n, err := b.rc.Read(p)
	b.left -= int64(n)
	if b.left < 0 {
		return n, ErrTooLarge
	}
	return n, err
}
func (b *bounded) Close() error { return b.rc.Close() }
