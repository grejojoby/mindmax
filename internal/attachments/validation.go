package attachments

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

func validName(name string) bool {
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 180 || strings.Trim(name, ". ") == "" {
		return false
	}
	for _, c := range name {
		if unicode.IsControl(c) || c == '/' || c == '\\' {
			return false
		}
	}
	return true
}
func validUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
		} else if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// Content detection checks bounded headers/container lengths, not malware safety
// or full image/PDF semantics. Originals are always forced downloads.
func validateContent(f *os.File, name string, size int64) (string, error) {
	if size <= 0 {
		return "", errContent
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	var header [512]byte
	n, err := f.Read(header[:])
	if err != nil && err != io.EOF {
		return "", err
	}
	head := header[:n]
	ext := strings.ToLower(filepath.Ext(name))
	detected := http.DetectContentType(head)
	switch ext {
	case ".txt", ".md", ".csv":
		if !strings.HasPrefix(detected, "text/plain") {
			return "", errContent
		}
		if _, err = f.Seek(0, io.SeekStart); err != nil {
			return "", err
		}
		r := bufio.NewReaderSize(f, 32<<10)
		for {
			c, n, e := r.ReadRune()
			if e == io.EOF {
				break
			}
			if e != nil {
				return "", e
			}
			if (c == utf8.RuneError && n == 1) || (unicode.IsControl(c) && c != '\n' && c != '\r' && c != '\t') {
				return "", errContent
			}
		}
		return "text/plain; charset=utf-8", nil
	case ".pdf":
		if !bytes.HasPrefix(head, []byte("%PDF-1.")) && !bytes.HasPrefix(head, []byte("%PDF-2.")) {
			return "", errContent
		}
		tail := make([]byte, min(size, 1024))
		if _, err = f.ReadAt(tail, size-int64(len(tail))); err != nil {
			return "", err
		}
		if !bytes.HasSuffix(bytes.TrimSpace(tail), []byte("%%EOF")) {
			return "", errContent
		}
		return "application/pdf", nil
	case ".png", ".jpg", ".jpeg", ".gif":
		if _, err = f.Seek(0, io.SeekStart); err != nil {
			return "", err
		}
		cfg, format, err := image.DecodeConfig(io.LimitReader(f, 1<<20))
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
			return "", errContent
		}
		expected := map[string]string{".png": "png", ".jpg": "jpeg", ".jpeg": "jpeg", ".gif": "gif"}[ext]
		if format != expected {
			return "", errContent
		}
		// Check closing markers as well as the header, without allocating pixel data.
		switch format {
		case "png":
			var tail [12]byte
			if size < 12 {
				return "", errContent
			}
			if _, err = f.ReadAt(tail[:], size-12); err != nil || !bytes.Equal(tail[:], []byte{0, 0, 0, 0, 'I', 'E', 'N', 'D', 174, 66, 96, 130}) {
				return "", errContent
			}
		case "jpeg":
			var tail [2]byte
			if size < 2 {
				return "", errContent
			}
			if _, err = f.ReadAt(tail[:], size-2); err != nil || tail != [2]byte{255, 217} {
				return "", errContent
			}
		case "gif":
			var tail [1]byte
			if _, err = f.ReadAt(tail[:], size-1); err != nil || tail[0] != 0x3b {
				return "", errContent
			}
		}
		return "image/" + map[string]string{"jpg": "jpeg", "jpeg": "jpeg", "png": "png", "gif": "gif"}[format], nil
	case ".webp":
		if len(head) < 20 || !bytes.Equal(head[:4], []byte("RIFF")) || !bytes.Equal(head[8:12], []byte("WEBP")) || int64(binary.LittleEndian.Uint32(head[4:8]))+8 != size {
			return "", errContent
		}
		if !bytes.Equal(head[12:16], []byte("VP8 ")) && !bytes.Equal(head[12:16], []byte("VP8L")) && !bytes.Equal(head[12:16], []byte("VP8X")) {
			return "", errContent
		}
		offset := int64(12)
		var chunk [8]byte
		for offset < size {
			if size-offset < 8 {
				return "", errContent
			}
			if _, err = f.ReadAt(chunk[:], offset); err != nil {
				return "", err
			}
			length := int64(binary.LittleEndian.Uint32(chunk[4:]))
			if length == 0 || length > size-offset-8 {
				return "", errContent
			}
			offset += 8 + length + (length % 2)
		}
		if offset != size {
			return "", errContent
		}
		return "image/webp", nil
	}
	return "", errContent
}
