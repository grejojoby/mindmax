package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type call struct {
	env  []string
	name string
	args []string
}

func fakeHost(t *testing.T, checkCode int) (linuxHost, *[]call, string) {
	t.Helper()
	root := t.TempDir()
	var calls []call
	h := linuxHost{root: root, systemd: true, out: &bytes.Buffer{}, run: func(env []string, name string, args ...string) (string, int, error) {
		calls = append(calls, call{env, name, args})
		if len(args) == 2 && args[0] == "migrate" && args[1] == "-check" {
			return "Database is at version 29.", checkCode, nil
		}
		return "", 0, nil
	}}
	bin := filepath.Join(t.TempDir(), "mindmax")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return h, &calls, bin
}

func names(calls []call) []string {
	var out []string
	for _, c := range calls {
		out = append(out, filepath.Base(c.name)+" "+strings.Join(c.args, " "))
	}
	return out
}

func TestLinuxInstallIsRepeatableAndKeepsTheSecret(t *testing.T) {
	h, calls, bin := fakeHost(t, 3)
	o := installOptions{binary: bin, databaseURL: "postgres://mindmax@db/mindmax", publicURL: "https://notes.example.com"}
	if err := h.install(o); err != nil {
		t.Fatal(err)
	}
	first, _ := readEnv(h.path(envPath))
	if first["MINDMAX_SECRET_KEY"] == "" || first["MINDMAX_DATA_DIR"] != dataDir || first["MINDMAX_LISTEN_ADDR"] != "127.0.0.1:9766" {
		t.Fatalf("settings: %v", first)
	}
	got := strings.Join(names(*calls), " | ")
	for _, want := range []string{"mindmax migrate -check", "systemctl stop mindmax.service", "mindmax migrate", "systemctl daemon-reload", "systemctl enable --now mindmax.service"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing step %q in %s", want, got)
		}
	}
	if strings.Index(got, "mindmax migrate -check") > strings.Index(got, "systemctl stop") {
		t.Fatal("the preflight must run before the service is stopped")
	}
	// A second run (an upgrade or a retry after an interruption) keeps the key and changes only what was given.
	if err := h.install(installOptions{binary: bin, listen: "0.0.0.0:9766"}); err != nil {
		t.Fatal(err)
	}
	second, _ := readEnv(h.path(envPath))
	if second["MINDMAX_SECRET_KEY"] != first["MINDMAX_SECRET_KEY"] || second["MINDMAX_DATABASE_URL"] != first["MINDMAX_DATABASE_URL"] || second["MINDMAX_LISTEN_ADDR"] != "0.0.0.0:9766" {
		t.Fatalf("a repeated install must keep earlier settings: %v", second)
	}
	info, _ := os.Stat(h.path(envPath))
	if info.Mode().Perm() != 0o640 {
		t.Fatalf("settings must not be world-readable: %v", info.Mode())
	}
	unit, _ := os.ReadFile(h.path(unitPath))
	for _, want := range []string{"User=mindmax", "NoNewPrivileges=true", "ProtectSystem=strict", "ReadWritePaths=/var/lib/mindmax", "EnvironmentFile=/etc/mindmax/mindmax.env"} {
		if !strings.Contains(string(unit), want) {
			t.Fatalf("unit lacks %s", want)
		}
	}
	if leftovers, _ := filepath.Glob(h.path("/etc/mindmax/.mindmax-*")); len(leftovers) != 0 {
		t.Fatalf("temporary files left: %v", leftovers)
	}
}

func TestLinuxInstallStopsOnAFailedPreflight(t *testing.T) {
	h, calls, bin := fakeHost(t, 1)
	err := h.install(installOptions{binary: bin, databaseURL: "postgres://x@db/mindmax", publicURL: "https://n.example.com"})
	if err == nil || !strings.Contains(err.Error(), "nothing was changed") {
		t.Fatalf("a failed preflight must stop the install: %v", err)
	}
	if _, err := os.Stat(h.path(envPath)); !os.IsNotExist(err) {
		t.Fatal("nothing may be written before the preflight passes")
	}
	if len(*calls) != 1 {
		t.Fatalf("only the preflight may run: %v", names(*calls))
	}
}

func TestLinuxInstallRefusesBadInput(t *testing.T) {
	h, _, bin := fakeHost(t, 0)
	for _, o := range []installOptions{
		{binary: "", databaseURL: "postgres://x@db/m", publicURL: "https://n.example.com"},
		{binary: bin, databaseURL: "mysql://x", publicURL: "https://n.example.com"},
		{binary: bin, databaseURL: "postgres://x@db/m", publicURL: "notes.example.com"},
		{binary: bin, databaseURL: "postgres://x@db/m", publicURL: "https://n.example.com", listen: "9766"},
		{binary: bin, databaseURL: "postgres://x@db/m?password=a'b", publicURL: "https://n.example.com"},
		{binary: bin}, // first install needs the database and public URLs
	} {
		if err := h.install(o); err == nil {
			t.Fatalf("expected a refusal for %+v", o)
		}
	}
}

func TestLinuxUninstallKeepsDataUnlessPurgeIsConfirmed(t *testing.T) {
	h, _, bin := fakeHost(t, 0)
	if err := h.install(installOptions{binary: bin, databaseURL: "postgres://x@db/m", publicURL: "https://n.example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.path(dataDir+"/files.bin"), []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.uninstall(true, false); err == nil {
		t.Fatal("-purge needs -yes")
	}
	if err := h.uninstall(false, false); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{unitPath, binaryPath} {
		if _, err := os.Stat(h.path(p)); !os.IsNotExist(err) {
			t.Fatalf("%s must be removed", p)
		}
	}
	for _, p := range []string{envPath, dataDir + "/files.bin"} {
		if _, err := os.Stat(h.path(p)); err != nil {
			t.Fatalf("%s must be kept: %v", p, err)
		}
	}
	if err := h.uninstall(true, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(h.path(dataDir)); !os.IsNotExist(err) {
		t.Fatal("a confirmed purge removes the data directory")
	}
}

func TestReadEnvUnquotes(t *testing.T) {
	p := filepath.Join(t.TempDir(), "e")
	_ = os.WriteFile(p, []byte(formatEnv(map[string]string{"A": "x=y&z", "B": "plain"})+"C=\"q\"\n# comment\n\n"), 0o600)
	got, err := readEnv(p)
	if err != nil || got["A"] != "x=y&z" || got["B"] != "plain" || got["C"] != "q" {
		t.Fatalf("%v %v", got, err)
	}
}
