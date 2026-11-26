package main

// Opt-in end-to-end check of backup, verify and restore against a throwaway bundled Compose deployment (its own
// project name, port, passwords and volumes, removed afterwards). Needs Docker and the mindmax:local image (or
// MINDMAX_TEST_IMAGE) plus the pinned database image already pulled. Run: MINDMAX_OPS_SMOKE=1 go test ./cmd/mindmaxctl

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func TestBackupRestoreSmoke(t *testing.T) {
	if os.Getenv("MINDMAX_OPS_SMOKE") == "" {
		t.Skip("opt-in: set MINDMAX_OPS_SMOKE=1 (needs Docker and the mindmax image)")
	}
	image := os.Getenv("MINDMAX_TEST_IMAGE")
	if image == "" {
		image = "mindmax:local"
	}
	root, _ := filepath.Abs("../..")
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	project := "mindmax-ops-test-" + randomHex(4)
	env := filepath.Join(work, "ops.env")
	port := freePort(t)
	if err := os.WriteFile(env, []byte(strings.Join([]string{
		"COMPOSE_FILE=compose.yaml:compose.postgres.yaml",
		"MINDMAX_IMAGE=" + image,
		fmt.Sprintf("MINDMAX_HTTP_PORT=%d", port),
		"MINDMAX_BIND_ADDRESS=127.0.0.1",
		fmt.Sprintf("MINDMAX_PUBLIC_URL=http://127.0.0.1:%d", port),
		"MINDMAX_POSTGRES_PASSWORD=" + randomHex(32),
		"MINDMAX_POSTGRES_ADMIN_PASSWORD=" + randomHex(32),
	}, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	d := deployment{envFile: env, project: project, stdout: &log}
	t.Cleanup(func() {
		_ = exec.Command("docker", d.composeArgs("down", "--volumes", "--timeout", "10")...).Run()
		if t.Failed() {
			t.Log(log.String())
		}
	})
	must := func(out string, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	must(d.compose(nil, nil, "up", "-d", "--no-build", "--wait", "--wait-timeout", "120"))
	_, _, volume, err := d.model()
	if err != nil {
		t.Fatal(err)
	}
	// Seed a note and a file the app would own.
	seed := `INSERT INTO public.mindmax_users(id,name,email,password_salt,password_hash) VALUES('u','U','u@example.invalid','x','x');
		INSERT INTO public.mindmax_workspaces(id,name) VALUES('w','W'); INSERT INTO public.mindmax_memberships VALUES('u','w','owner');
		INSERT INTO public.mindmax_notes(id,owner_id,workspace_id,title,schema_version,content,revision,latest_mutation_id,latest_payload_hash)
		VALUES('11111111-1111-4111-8111-111111111111','u','w','Kept note',1,'{"type":"doc","content":[]}',1,'22222222-2222-4222-8222-222222222222',decode(repeat('ab',32),'hex'))`
	must(d.psql("mindmax", seed))
	must(run(nil, nil, "run", "--rm", "--user", "0", "--entrypoint", "sh", "-v", volume+":/data", image, "-c", "mkdir -p /data/files && echo original > /data/files/f.txt && chown -R 65532:65532 /data"))

	dir, err := d.backup(filepath.Join(work, "backups"), "backup", false)
	if err != nil {
		t.Fatal(err)
	}
	if !d.appRunning() {
		t.Fatal("a backup must start the app again")
	}
	// Change everything after the backup.
	must(d.psql("mindmax", `UPDATE public.mindmax_notes SET title='Changed' WHERE id='11111111-1111-4111-8111-111111111111'; INSERT INTO public.mindmax_metadata VALUES('after-backup','x')`))
	must(run(nil, nil, "run", "--rm", "--user", "0", "--entrypoint", "sh", "-v", volume+":/data", image, "-c", "echo changed > /data/files/f.txt && echo extra > /data/files/new.txt"))

	// A damaged backup is refused before anything changes.
	damaged := filepath.Join(work, "damaged")
	must("", os.MkdirAll(damaged, 0o700))
	for _, name := range []string{"mindmax.dump", "data.tgz", manifestName} {
		raw, _ := os.ReadFile(filepath.Join(dir, name))
		if name == "data.tgz" {
			raw = append(raw, 0)
		}
		must("", os.WriteFile(filepath.Join(damaged, name), raw, 0o600))
	}
	if err := d.restore(damaged, filepath.Join(work, "backups"), true); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("a damaged backup must be refused: %v", err)
	}
	if title := must(d.psql("mindmax", `SELECT title FROM public.mindmax_notes`)); title != "Changed" {
		t.Fatal("a refused restore must change nothing")
	}

	if err := d.restore(dir, filepath.Join(work, "backups"), true); err != nil {
		t.Fatal(err)
	}
	if title := must(d.psql("mindmax", `SELECT title FROM public.mindmax_notes`)); title != "Kept note" {
		t.Fatalf("database not restored: %q", title)
	}
	if n := must(d.psql("mindmax", `SELECT count(*) FROM public.mindmax_metadata WHERE key='after-backup'`)); n != "0" {
		t.Fatal("rows added after the backup must be gone")
	}
	files := must(run(nil, nil, "run", "--rm", "--user", "0", "--entrypoint", "sh", "-v", volume+":/data:ro", image, "-c", "cat /data/files/f.txt; ls /data/files; stat -c %u /data/files/f.txt"))
	if !strings.Contains(files, "original") || strings.Contains(files, "new.txt") || !strings.HasSuffix(files, "65532") {
		t.Fatalf("files not restored exactly: %q", files)
	}
	if v := must(d.psql("mindmax", `SELECT extname FROM pg_extension WHERE extname='vector'`)); v != "vector" {
		t.Fatal("the restored database must keep pgvector")
	}
	if role := must(d.psql("mindmax", `SELECT tableowner FROM pg_tables WHERE tablename='mindmax_notes'`)); role != "mindmax" {
		t.Fatalf("restored tables must stay owned by the app role: %q", role)
	}
	// The damaged backup was refused before its safety step, so exactly one safety backup exists.
	if safety, _ := filepath.Glob(filepath.Join(work, "backups", "before-restore-*", manifestName)); len(safety) != 1 {
		t.Fatalf("expected one safety backup before the restore, found %d", len(safety))
	}
	if !d.appRunning() {
		t.Fatal("the app must run after a restore")
	}
}
