package main

// Opt-in check of `mindmaxctl linux` on a real Debian system: a Debian 12 container (no systemd, so -no-systemd) and
// a throwaway PostgreSQL on a private Docker network, both removed afterwards. It covers a failed preflight that
// changes nothing, a first install, a repeated install, the service account and file modes, starting the server as
// that account with the installed settings, and uninstall with and without purge.
// Run: MINDMAX_LINUX_SMOKE=1 go test ./cmd/mindmaxctl -run LinuxSmoke  (needs Docker, the pgvector image and a Debian
// image already pulled; MINDMAX_DEBIAN_IMAGE overrides node:22-slim, which is Debian 12).

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLinuxSmoke(t *testing.T) {
	if os.Getenv("MINDMAX_LINUX_SMOKE") == "" {
		t.Skip("opt-in: set MINDMAX_LINUX_SMOKE=1 (needs Docker)")
	}
	debian := os.Getenv("MINDMAX_DEBIAN_IMAGE")
	if debian == "" {
		debian = "node:22-slim"
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	work := t.TempDir()
	root, _ := filepath.Abs("../..")
	arch := runtime.GOARCH
	build := func(out, pkg string) {
		cmd := exec.Command(goBin, "build", "-trimpath", "-o", filepath.Join(work, out), pkg)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+arch, "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v\n%s", pkg, err, out)
		}
	}
	build("mindmax", "./cmd/mindmax")
	build("mindmaxctl", "./cmd/mindmaxctl")

	suffix := randomHex(4)
	network, db, host := "mm-linux-"+suffix, "mm-linux-db-"+suffix, "mm-linux-host-"+suffix
	docker := func(args ...string) (string, error) {
		out, err := exec.Command("docker", args...).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	t.Cleanup(func() {
		_, _ = docker("rm", "-f", host, db)
		_, _ = docker("network", "rm", network)
	})
	must := func(out string, err error) string {
		t.Helper()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return out
	}
	must(docker("network", "create", network))
	must(docker("run", "-d", "--pull=never", "--name", db, "--network", network, "-e", "POSTGRES_PASSWORD=t", "-e", "POSTGRES_USER=t", "-e", "POSTGRES_DB=t", "pgvector/pgvector:0.8.1-pg17-bookworm"))
	for range 60 {
		if _, err := docker("exec", db, "pg_isready", "-U", "t", "-d", "t", "-h", "127.0.0.1"); err == nil {
			break
		}
		exec.Command("sleep", "1").Run()
	}
	exec.Command("sleep", "2").Run()
	must(docker("exec", db, "psql", "-q", "-U", "t", "-d", "t", "-c", "CREATE EXTENSION IF NOT EXISTS vector WITH SCHEMA public"))
	must(docker("run", "-d", "--pull=never", "--name", host, "--network", network, "-v", work+":/work:ro", "--entrypoint", "sleep", debian, "600"))
	sh := func(script string) (string, error) { return docker("exec", host, "sh", "-c", script) }

	const install = "/work/mindmaxctl linux install -no-systemd -binary /work/mindmax -public-url http://127.0.0.1:9766 "
	// A database that cannot be reached: the preflight fails and nothing is installed.
	if out, err := sh(install + "-database-url postgres://t:t@nowhere:5432/t?sslmode=disable"); err == nil || !strings.Contains(out, "nothing was changed") {
		t.Fatalf("a failed preflight must refuse: %v %s", err, out)
	}
	if out, _ := sh("ls /etc/mindmax /usr/local/bin/mindmax 2>&1; getent passwd mindmax || echo no-account"); !strings.Contains(out, "No such file") || !strings.Contains(out, "no-account") {
		t.Fatalf("nothing may exist after a failed preflight: %s", out)
	}
	dbURL := "postgres://t:t@" + db + ":5432/t?sslmode=disable"
	must(sh(install + "-database-url '" + dbURL + "'"))
	key := must(sh(`grep MINDMAX_SECRET_KEY /etc/mindmax/mindmax.env`))
	must(sh(install)) // repeated install: keeps settings and the key
	if again := must(sh(`grep MINDMAX_SECRET_KEY /etc/mindmax/mindmax.env`)); again != key {
		t.Fatal("a repeated install must keep the secret key")
	}
	modes := must(sh(`stat -c '%U:%G %a %n' /etc/mindmax /etc/mindmax/mindmax.env /var/lib/mindmax /usr/local/bin/mindmax; getent passwd mindmax`))
	for _, want := range []string{"root:mindmax 750 /etc/mindmax", "root:mindmax 640 /etc/mindmax/mindmax.env", "mindmax:mindmax 750 /var/lib/mindmax", "755 /usr/local/bin/mindmax", "/usr/sbin/nologin"} {
		if !strings.Contains(modes, want) {
			t.Fatalf("expected %q in:\n%s", want, modes)
		}
	}
	if out, _ := sh(`su -s /bin/sh nobody -c 'cat /etc/mindmax/mindmax.env' 2>&1`); !strings.Contains(out, "Permission denied") {
		t.Fatalf("other accounts must not read the settings: %s", out)
	}
	// Start the server as the service account with the installed settings, as the systemd unit would.
	must(sh(`su -s /bin/sh mindmax -c 'set -a; . /etc/mindmax/mindmax.env; nohup /usr/local/bin/mindmax serve > /tmp/serve.log 2>&1 &'`))
	ready := false
	for i := 0; i < 30 && !ready; i++ {
		exec.Command("sleep", "1").Run()
		_, err := sh(`/usr/local/bin/mindmax healthcheck`)
		ready = err == nil
	}
	if !ready {
		log, _ := sh("cat /tmp/serve.log")
		t.Fatalf("the installed server did not become ready:\n%s", log)
	}
	must(sh(`pkill -f 'mindmax serve' || true`))
	must(sh(`echo kept > /var/lib/mindmax/marker`))
	must(sh(`/work/mindmaxctl linux uninstall -no-systemd`))
	if out := must(sh(`ls /usr/local/bin/mindmax 2>&1; cat /var/lib/mindmax/marker; ls /etc/mindmax`)); !strings.Contains(out, "No such file") || !strings.Contains(out, "kept") || !strings.Contains(out, "mindmax.env") {
		t.Fatalf("uninstall must remove the binary and keep settings and data: %s", out)
	}
	if out, err := sh(`/work/mindmaxctl linux uninstall -no-systemd -purge`); err == nil || !strings.Contains(out, "-yes") {
		t.Fatalf("purge needs -yes: %s", out)
	}
	must(sh(`/work/mindmaxctl linux uninstall -no-systemd -purge -yes`))
	if out, _ := sh(`ls /var/lib/mindmax /etc/mindmax 2>&1`); strings.Count(out, "No such file") != 2 {
		t.Fatalf("a confirmed purge removes settings and data: %s", out)
	}
	if n := must(docker("exec", db, "psql", "-tA", "-U", "t", "-d", "t", "-c", "SELECT count(*) FROM public.mindmax_schema_migrations")); n == "0" {
		t.Fatal("the database must be untouched by uninstall")
	}
}
