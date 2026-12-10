package vault

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/grejojoby/mindmax/internal/attachments"
	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/filenames"
)

type asset struct {
	id, key, name, path string
	digest              []byte
}

func (v *Vault) indexAttachments(ctx context.Context, tx *database.Tx, entries []Entry, owner, workspace string) error {
	for _, entry := range entries {
		if entry.Project || entry.File == nil {
			continue
		}
		for i, rel := range entry.File.Meta.Attachments {
			path, ok := attachmentPath(entry.Path, rel)
			if !ok {
				continue
			}
			file, err := openRegular(v.root, path)
			if errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrOutsideChange) {
				continue
			}
			if err != nil {
				return err
			}
			raw, err := io.ReadAll(io.LimitReader(file, attachments.MaxFileBytes+1))
			err = errors.Join(err, file.Close())
			if err != nil {
				return err
			}
			if len(raw) == 0 || int64(len(raw)) > attachments.MaxFileBytes {
				continue
			}
			sum := sha256.Sum256(raw)
			name := []rune(filepath.Base(path))
			media := mime.TypeByExtension(filepath.Ext(path))
			if media == "" {
				media = http.DetectContentType(raw)
			}
			media, _, _ = mime.ParseMediaType(media)
			id := uuid.NewSHA1(uuid.NameSpaceOID, []byte(entry.ID+"/attachment/"+filepath.ToSlash(path))).String()
			key := sha256.Sum256([]byte(id))
			result, err := tx.Exec(ctx, `INSERT INTO mindmax_attachments(id,owner_id,workspace_id,note_id,name,media_type,size,storage_key,content_hash)
				VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING`,
				id, owner, workspace, entry.ID, string(name[:min(len(name), 180)]), media, len(raw), fmt.Sprintf("blob-%x", key), sum[:])
			if err != nil {
				return err
			}
			rows, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if rows != 0 {
				if _, err := tx.Exec(ctx, `INSERT INTO mindmax_vault_attachments(attachment_id,path,panel_order) VALUES(?,?,?)`, id, filepath.ToSlash(path), i); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func attachmentPath(note, relative string) (string, bool) {
	if relative == "" || filepath.IsAbs(relative) || filepath.VolumeName(relative) != "" {
		return "", false
	}
	path := filepath.Join(filepath.Dir(note), filepath.FromSlash(relative))
	if !filepath.IsLocal(path) {
		return "", false
	}
	dir := filepath.Dir(path)
	for dir != "." {
		if filepath.Base(dir) == "_attachments" {
			return path, true
		}
		dir = filepath.Dir(dir)
	}
	return "", false
}

func (l *layout) loadAttachments(n *indexedNote) ([]asset, error) {
	rows, err := l.tx.Query(l.ctx, `SELECT a.id,a.storage_key,a.name,coalesce(v.path,''),a.content_hash
		FROM mindmax_attachments a LEFT JOIN mindmax_vault_attachments v ON a.id=v.attachment_id
		WHERE a.note_id=? ORDER BY coalesce(v.panel_order,2147483647),a.created_at,a.id`, n.id)
	if err != nil {
		return nil, err
	}
	return database.Collect(rows, func(row *sql.Rows) (asset, error) {
		var a asset
		err := row.Scan(&a.id, &a.key, &a.name, &a.path, &a.digest)
		a.path = filepath.FromSlash(a.path)
		return a, err
	})
}

func (l *layout) moveAttachments(n *indexedNote) error {
	_, err := l.noteAttachments(n)
	return err
}

func (l *layout) noteAttachments(n *indexedNote) ([]string, error) {
	list, err := l.loadAttachments(n)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(filepath.Dir(n.path), "_attachments")
	var refs []string
	for i, a := range list {
		if a.path == "" || !inside(dir, a.path) {
			if err := l.j.mkdir(dir); err != nil {
				return nil, err
			}
			file, err := l.j.v.root.Open(dir)
			if err != nil {
				return nil, err
			}
			names, err := file.Readdirnames(-1)
			file.Close()
			if err != nil {
				return nil, err
			}
			name := a.name
			if a.path != "" {
				name = filepath.Base(a.path)
			}
			dest := filepath.Join(dir, attachmentName(name, names))
			if a.path == "" {
				raw, err := loadBlob(l.blobDir, a)
				if err != nil {
					return nil, err
				}
				if err := l.j.publishNew(dest, raw); err != nil {
					return nil, err
				}
				l.legacyFiles = append(l.legacyFiles, filepath.Join(l.blobDir, a.key))
			} else {
				var shared int
				if err := l.tx.QueryRow(l.ctx, `SELECT count(*) FROM mindmax_vault_attachments WHERE path=?`, filepath.ToSlash(a.path)).Scan(&shared); err != nil {
					return nil, err
				}
				if shared > 1 {
					raw, err := readAsset(l.j.v.root, a.path, a.digest)
					if err != nil {
						return nil, err
					}
					if err := l.j.publishNew(dest, raw); err != nil {
						return nil, err
					}
				} else if err := l.j.rename(a.path, dest); err != nil {
					return nil, err
				}
			}
			a.path = dest
			if _, err := l.tx.Exec(l.ctx, `INSERT INTO mindmax_vault_attachments(attachment_id,path,panel_order) VALUES(?,?,?)
				ON CONFLICT(attachment_id) DO UPDATE SET path=excluded.path`, a.id, filepath.ToSlash(a.path), i); err != nil {
				return nil, err
			}
		}
		rel, err := filepath.Rel(filepath.Dir(n.path), a.path)
		if err != nil {
			return nil, err
		}
		refs = append(refs, filepath.ToSlash(rel))
	}
	return refs, nil
}

func attachmentName(name string, siblings []string) string {
	stem, _ := filenames.Name(name)
	ext := filepath.Ext(stem)
	if ext == "" {
		return filenames.Unique(stem, siblings)
	}
	var matching []string
	for _, sibling := range siblings {
		if tail := filepath.Ext(sibling); strings.EqualFold(tail, ext) {
			matching = append(matching, strings.TrimSuffix(sibling, tail))
		}
	}
	return filenames.Unique(strings.TrimSuffix(stem, ext), matching) + ext
}

func loadBlob(dir string, a asset) ([]byte, error) {
	if !strings.HasPrefix(a.key, "blob-") || filepath.Base(a.key) != a.key {
		return nil, errors.New("invalid attachment storage key")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return readAsset(root, a.key, a.digest)
}

func readAsset(root *os.Root, path string, expected []byte) ([]byte, error) {
	file, err := openRegular(root, path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, attachments.MaxFileBytes+1))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	if int64(len(raw)) > attachments.MaxFileBytes || string(sum[:]) != string(expected) {
		return nil, ErrOutsideChange
	}
	return raw, nil
}
