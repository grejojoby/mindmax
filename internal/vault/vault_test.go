//go:build darwin || linux

package vault

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/notefile"
)

func fixture(t *testing.T) (*Vault, string) {
	t.Helper()
	dir := t.TempDir()
	v, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = v.Close() })
	return v, dir
}

func put(t *testing.T, root, path, contents string) {
	t.Helper()
	path = filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertFile(t *testing.T, root, path, expected string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, path))
	if err != nil || string(data) != expected {
		t.Fatalf("%s = %q, %v; want %q", path, data, err, expected)
	}
}

func TestSaveRejectsOutsideEditAfterWritingTemp(t *testing.T) {
	v, dir := fixture(t)
	before, err := v.Save("Plan.md", nil, []byte("First version\n"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = v.save("Plan.md", &before, []byte("Mindmax draft\n"), func() error {
		return os.WriteFile(filepath.Join(dir, "Plan.md"), []byte("Outside edit\n"), 0o600)
	})
	var conflict *Conflict
	if !errors.As(err, &conflict) || !errors.Is(err, ErrOutsideChange) {
		t.Fatalf("want a retained conflict, got %v", err)
	}
	assertFile(t, dir, "Plan.md", "Outside edit\n")
	assertFile(t, dir, conflict.Draft, "Mindmax draft\n")
}

func TestCrashBetweenTempWriteAndPublication(t *testing.T) {
	if root := os.Getenv("MINDMAX_VAULT_CRASH_FIXTURE"); root != "" {
		v, err := Open(root)
		if err != nil {
			t.Fatal(err)
		}
		before, err := digest(v.root, "Plan.md")
		if err != nil {
			t.Fatal(err)
		}
		_, err = v.save("Plan.md", &before, []byte("Interrupted draft\n"), func() error {
			os.Exit(42)
			return nil
		})
		t.Fatalf("writer did not exit: %v", err)
	}
	v, root := fixture(t)
	put(t, root, "Plan.md", "Previous version\n")
	cmd := exec.Command(os.Args[0], "-test.run=^TestCrashBetweenTempWriteAndPublication$")
	cmd.Env = append(os.Environ(), "MINDMAX_VAULT_CRASH_FIXTURE="+root)
	out, err := cmd.CombinedOutput()
	var failed *exec.ExitError
	if !errors.As(err, &failed) || failed.ExitCode() != 42 {
		t.Fatalf("child exit %v: %s", err, out)
	}
	assertFile(t, root, "Plan.md", "Previous version\n")
	temp, err := filepath.Glob(filepath.Join(root, ".*.mindmax-tmp"))
	if err != nil || len(temp) != 1 {
		t.Fatalf("temporary file: %v, %v", temp, err)
	}
	assertFile(t, root, filepath.Base(temp[0]), "Interrupted draft\n")
	entries, err := v.Scan(context.Background())
	if err != nil || len(entries) != 1 || entries[0].Path != "Plan.md" {
		t.Fatalf("scan: %v, %v", entries, err)
	}
}

func TestAllocatePromoteMoveAndRestore(t *testing.T) {
	v, dir := fixture(t)
	put(t, dir, "CAFÉ.md", "already here\n")
	put(t, dir, "Café (2)/placeholder", "directory collision")
	stem, err := v.Available(".", "Cafe\u0301", "")
	if err != nil || stem != "Café (3)" {
		t.Fatalf("stem = %q, %v", stem, err)
	}
	stem, err = v.Available(".", "index", "")
	if err != nil || stem != "index (2)" {
		t.Fatalf("reserved index stem = %q, %v", stem, err)
	}
	before, err := v.Save("Plan.md", nil, []byte("Root content\n"))
	if err != nil {
		t.Fatal(err)
	}
	index, err := v.Promote("Plan.md", before)
	if err != nil || index != filepath.Join("Plan", "index.md") {
		t.Fatalf("promotion: %q, %v", index, err)
	}
	assertFile(t, dir, index, "Root content\n")
	if err := v.MoveFile(index, "CAFÉ.md", before); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("destination collision = %v", err)
	}
	const original = "Plan/Child.md"
	child, err := v.Save(original, nil, []byte("Sub-note\n"))
	if err != nil {
		t.Fatal(err)
	}
	const moved = "Café (2)/Child.md"
	if err := v.MoveFile(original, moved, child); err != nil {
		t.Fatal(err)
	}
	const lower = "Café (2)/child.md"
	if err := v.MoveFile(moved, lower, child); err != nil {
		t.Fatal(err)
	}
	id := "11111111-1111-4111-8111-111111111111"
	if err := v.TrashFile(id, lower, child); err != nil {
		t.Fatal(err)
	}
	assertFile(t, dir, filepath.Join(".mindmax", "trash", id, "original-path"), lower)
	put(t, dir, lower, "External replacement\n")
	if _, err := v.RestoreFile(id, child); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("restore over replacement: %v", err)
	}
	assertFile(t, dir, lower, "External replacement\n")
	if err := os.Remove(filepath.Join(dir, lower)); err != nil {
		t.Fatal(err)
	}
	path, err := v.RestoreFile(id, child)
	if err != nil || path != lower {
		t.Fatalf("restore: %q, %v", path, err)
	}
	assertFile(t, dir, lower, "Sub-note\n")
}

func TestSaveNoteKeepsUneditedMarkdown(t *testing.T) {
	v, root := fixture(t)
	put(t, root, "Plan.md", "---\r\ntags: [launch]\r\n---\r\n\r\n__Keep me__\r\n\r\nChange me\r\n")
	snapshot, err := v.ReadNote("Plan.md", notefile.Options{})
	if err != nil {
		t.Fatal(err)
	}
	doc := bytes.Replace(snapshot.File.Doc, []byte("Change me"), []byte("Edited here"), 1)
	if _, err := v.SaveNote("Plan.md", &snapshot, snapshot.File.Meta, json.RawMessage(doc), notefile.Options{}); err != nil {
		t.Fatal(err)
	}
	assertFile(t, root, "Plan.md", "---\r\ntags: [launch]\r\n---\r\n\r\n__Keep me__\r\n\r\nEdited here\r\n")
	put(t, root, "Invalid.md", "\xff")
	snapshot, err = v.ReadNote("Invalid.md", notefile.Options{})
	if err != nil || !snapshot.File.ReadOnly {
		t.Fatalf("invalid encoding: %+v, %v", snapshot, err)
	}
	if _, err := v.SaveNote("Invalid.md", &snapshot, notefile.Meta{}, doc, notefile.Options{}); !errors.Is(err, notefile.ErrReadOnly) {
		t.Fatalf("save of invalid UTF-8 = %v", err)
	}
	assertFile(t, root, "Invalid.md", "\xff")
}

func TestRebuildIndexFromFolder(t *testing.T) {
	ctx := context.Background()
	v, root := fixture(t)
	const id = "11111111-1111-4111-8111-111111111111"
	const source = "---\nmindmax-id: " + id + "\nmindmax-icon: '📌'\n---\n\n[Child](Child.md)\n"
	const index = "Work/Launch/index.md"
	put(t, root, index, source)
	put(t, root, "Work/Launch/Child.md", "distinctive searchable text\n")
	put(t, root, "Work/Launch/Folder-only/Deep.md", "Deep\n")
	put(t, root, "Work/Subproject/Note.md", "Another project\n")
	put(t, root, "Work/_attachments/ignored.md", "Not a note\n")
	put(t, root, ".mindmax/trash/ignored.md", "Not a live note\n")
	put(t, root, "Z Duplicate.md", source)
	const trashedPath = "Work/Discarded.md"
	trashed, err := v.Save(trashedPath, nil, []byte("Keep this in Trash\n"))
	if err != nil {
		t.Fatal(err)
	}
	const trashedID = "22222222-2222-4222-8222-222222222222"
	if err := v.TrashFile(trashedID, trashedPath, trashed); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "Linked")); err != nil {
		t.Fatal(err)
	}
	entries, err := v.Scan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	byPath := make(map[string]Entry)
	for _, entry := range entries {
		byPath[entry.Path] = entry
	}
	parent := byPath[index]
	child := byPath["Work/Launch/Child.md"]
	copy := byPath["Z Duplicate.md"]
	if len(entries) != 9 || parent.ID != id || child.ParentID != id || !copy.DuplicateID || copy.ID == id ||
		!strings.Contains(string(parent.File.Doc), "#note="+child.ID) {
		t.Fatalf("wrong folder discovery: %+v", entries)
	}
	for i := 0; i < 2; i++ {
		db := database.OpenTest(t)
		for _, query := range []string{
			"INSERT INTO mindmax_users(id,name,email,password_salt,password_hash) VALUES('owner','Owner','owner@example.invalid',x'01',x'01')",
			"INSERT INTO mindmax_workspaces(id,name) VALUES('workspace','Workspace')",
			"INSERT INTO mindmax_memberships VALUES('owner','workspace','owner')",
		} {
			if _, err := db.Exec(ctx, query); err != nil {
				t.Fatal(err)
			}
		}
		if err := v.BuildIndex(ctx, db, "owner", "workspace"); err != nil {
			t.Fatal(err)
		}
		if err := v.BuildIndex(ctx, db, "owner", "workspace"); err == nil {
			t.Fatal("rebuild replaced a populated index")
		}
		var matches int
		err := db.QueryRow(ctx, `SELECT count(*) FROM mindmax_notes n
			JOIN mindmax_projects p ON p.id=n.project_id
			JOIN mindmax_notes parent ON parent.id=n.parent_id
			JOIN mindmax_vault_notes vn ON vn.note_id=n.id
			WHERE n.id=? AND n.title='Child' AND p.name='Work' AND parent.id=? AND parent.icon='📌'
			AND instr(parent.content, '#note=' || n.id) > 0 AND vn.path='Work/Launch/Child.md' AND vn.digest=?`,
			child.ID, parent.ID, child.Digest[:]).Scan(&matches)
		if err != nil || matches != 1 {
			t.Fatalf("rebuilt relation: %d, %v", matches, err)
		}
		var projects int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM mindmax_projects child
			JOIN mindmax_projects parent ON parent.id=child.parent_id WHERE child.name='Subproject' AND parent.name='Work'`).Scan(&projects); err != nil || projects != 1 {
			t.Fatalf("rebuilt project relation: %d, %v", projects, err)
		}
		var original string
		if err := db.QueryRow(ctx, `SELECT v.original_path FROM mindmax_notes n
			JOIN mindmax_vault_notes v ON v.note_id=n.id WHERE n.id=? AND n.deleted_at IS NOT NULL AND n.title='Discarded'`,
			trashedID).Scan(&original); err != nil || original != trashedPath {
			t.Fatalf("rebuilt Trash original path: %q, %v", original, err)
		}
	}
	assertFile(t, root, index, source)
}
