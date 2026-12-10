package vault

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/notes"
)

var ErrFolder = errors.New("Mindmax could not use that folder. Enter a writable folder on the server.")

type Service struct {
	dataDir, pinned, defaultFolder string
	mu                             sync.Mutex
}

func NewService(dataDir, pinned string) (*Service, error) {
	data, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}
	s := &Service{dataDir: data}
	if pinned != "" {
		s.pinned, err = filepath.Abs(pinned)
		if err != nil {
			return nil, err
		}
	}
	s.defaultFolder = filepath.Join(data, "notes")
	if runtime.GOOS == "darwin" {
		if home, err := os.UserHomeDir(); err == nil {
			s.defaultFolder = filepath.Join(home, "Documents", "Mindmax")
		}
	}
	if s.pinned != "" {
		s.defaultFolder = s.pinned
	}
	return s, nil
}

func (s *Service) DefaultFolder() string { return s.defaultFolder }
func (s *Service) LocalPicker() bool     { return runtime.GOOS == "darwin" && s.pinned == "" }

// Configure runs inside first-owner setup, before the session is committed.
func (s *Service) Configure(ctx context.Context, tx *database.Tx, owner, workspace, path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		path = s.defaultFolder
	}
	if len(path) > 4096 || !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return ErrFolder
	}
	path = filepath.Clean(path)
	if s.pinned != "" && s.pinned != path {
		return ErrFolder
	}
	if inside(path, s.dataDir) || path == filepath.Dir(path) {
		return ErrFolder
	}
	if err := os.MkdirAll(path, 0o700); err != nil {
		return ErrFolder
	}
	path, err := filepath.EvalSymlinks(path)
	if err != nil || inside(path, s.dataDir) || path == filepath.Dir(path) {
		return ErrFolder
	}
	v, err := Open(path)
	if err != nil {
		return ErrFolder
	}
	defer v.Close()
	ns := notes.NewID()
	if err := v.ensureInternalDir(filepath.Join(operations, ns)); err != nil {
		return ErrFolder
	}
	entries, err := v.Scan(ctx)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrFolder, err)
	}
	if err := v.buildIndex(ctx, tx, entries, owner, workspace); err != nil {
		return err
	}
	if err := v.indexAttachments(ctx, tx, entries, owner, workspace); err != nil {
		return err
	}
	if err := v.indexMeetings(ctx, tx, entries, owner, workspace); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO mindmax_vault_config(singleton,owner_id,workspace_id,folder,journal_namespace) VALUES(1,?,?,?,?)`, owner, workspace, path, ns)
	return err
}

func inside(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(rel)
}

type changes struct {
	rename, rewrite      bool
	removed, base, title *string
}

type pendingChanges struct {
	notes, projects, attachments, meetings map[string]changes
}

func (s *Service) Commit(ctx context.Context, tx *database.Tx) (func(bool) error, error) {
	rows, err := tx.Query(ctx, `SELECT kind,id,rename,rewrite,removed_path,base_content,base_title FROM mindmax_vault_pending`)
	if err != nil {
		// The server can start before the explicitly run migrations.
		if strings.Contains(err.Error(), "no such table: mindmax_vault_pending") {
			return nil, nil
		}
		return nil, err
	}
	pending := pendingChanges{map[string]changes{}, map[string]changes{}, map[string]changes{}, map[string]changes{}}
	for rows.Next() {
		var kind, id string
		var change changes
		if err := rows.Scan(&kind, &id, &change.rename, &change.rewrite, &change.removed, &change.base, &change.title); err != nil {
			rows.Close()
			return nil, err
		}
		switch kind {
		case "note":
			pending.notes[id] = change
		case "project":
			pending.projects[id] = change
		case "attachment":
			pending.attachments[id] = change
		case "meeting":
			pending.meetings[id] = change
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if len(pending.notes)+len(pending.projects)+len(pending.attachments)+len(pending.meetings) == 0 {
		return nil, nil
	}
	s.mu.Lock()
	owner, workspace, v, ns, committed, err := openConfigured(ctx, tx)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	j, err := v.startJournal(ns, committed)
	if err != nil {
		v.Close()
		s.mu.Unlock()
		return nil, err
	}
	var state *layout
	finish := func(committed bool) error {
		defer s.mu.Unlock()
		defer v.Close()
		if committed && state != nil {
			for _, path := range state.legacyFiles {
				_ = os.Remove(path)
			}
		}
		return j.finish(committed)
	}
	state, err = loadLayout(ctx, tx, owner, workspace, pending, j)
	if err != nil {
		return finish, err
	}
	state.blobDir = filepath.Join(s.dataDir, "attachments")
	state.audioDir = filepath.Join(s.dataDir, "meetings")
	if err := state.apply(); err != nil {
		return finish, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mindmax_vault_pending`); err != nil {
		return finish, err
	}
	_, err = tx.Exec(ctx, `UPDATE mindmax_vault_config SET committed_operation=? WHERE singleton=1`, j.id)
	return finish, err
}

func openConfigured(ctx context.Context, tx *database.Tx) (owner, workspace string, v *Vault, ns, committed string, err error) {
	var path string
	err = tx.QueryRow(ctx, `SELECT owner_id,workspace_id,folder,journal_namespace,committed_operation FROM mindmax_vault_config WHERE singleton=1`).
		Scan(&owner, &workspace, &path, &ns, &committed)
	if err != nil {
		return
	}
	v, err = Open(path)
	if err != nil {
		return
	}
	info, statErr := v.root.Lstat(filepath.Join(operations, ns))
	if statErr != nil || !info.IsDir() {
		v.Close()
		v = nil
		err = errors.New("notes folder is not mounted")
	}
	return
}

func (s *Service) Recover(ctx context.Context, db *database.DB) error {
	return db.Read(ctx, func(tx *database.Tx) error {
		_, _, v, ns, committed, err := openConfigured(ctx, tx)
		if errors.Is(err, database.ErrNoRows) || err != nil && strings.Contains(err.Error(), "no such table: mindmax_vault_config") {
			return nil
		}
		if err != nil {
			return err
		}
		defer v.Close()
		return v.recoverJournals(filepath.Join(operations, ns), committed)
	})
}

// OpenAttachment returns managed bytes to the existing authorized attachment
// paths. ErrNoRows lets existing SQLite workspaces use the old blob store.
func (s *Service) OpenAttachment(ctx context.Context, db *database.DB, key string) (*os.File, error) {
	var folder, path string
	err := db.QueryRow(ctx, `SELECT c.folder,v.path FROM mindmax_vault_attachments v JOIN mindmax_attachments a ON a.id=v.attachment_id
		JOIN mindmax_vault_config c ON c.owner_id=a.owner_id AND c.workspace_id=a.workspace_id WHERE a.storage_key=?`, key).Scan(&folder, &path)
	if err != nil {
		return nil, err
	}
	v, err := Open(folder)
	if err != nil {
		return nil, err
	}
	defer v.Close()
	f, err := openRegular(v.root, filepath.FromSlash(path))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("notes-folder attachment is missing: %w", err)
	}
	return f, err
}
