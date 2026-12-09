package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStateRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.json")
	s, err := readState(p)
	if err != nil || s != (State{}) {
		t.Fatalf("missing file: %v %+v", err, s)
	}
	want := State{LastDeployedSHA: "abc", LastAttemptSHA: "def", LastResult: "failure", FailedStep: "go build"}
	if err := writeState(p, want); err != nil {
		t.Fatal(err)
	}
	got, err := readState(p)
	if err != nil || got != want {
		t.Fatalf("got %+v, %v", got, err)
	}
	os.WriteFile(p, []byte("{bad"), 0o600)
	if _, err := readState(p); err == nil {
		t.Fatal("corrupt state must error")
	}
}

func TestDecide(t *testing.T) {
	failed := State{LastDeployedSHA: "a", LastAttemptSHA: "b", LastResult: "failure"}
	cases := []struct {
		remote string
		s      State
		force  bool
		want   bool
	}{
		{"", State{}, false, false},
		{"a", State{}, false, true},
		{"a", State{LastDeployedSHA: "a", LastAttemptSHA: "a", LastResult: "success"}, false, false},
		{"b", failed, false, false},
		{"b", failed, true, true},
		{"c", failed, false, true},
	}
	for i, c := range cases {
		if got, _ := decide(c.remote, c.s, c.force); got != c.want {
			t.Errorf("case %d: got %v want %v", i, got, c.want)
		}
	}
}

func TestIdleLogDue(t *testing.T) {
	now := time.Now()
	if !idleLogDue(State{}, now) {
		t.Error("empty must be due")
	}
	if idleLogDue(State{LastIdleLog: now.Add(-10 * time.Minute).Format(time.RFC3339)}, now) {
		t.Error("recent must not be due")
	}
	if !idleLogDue(State{LastIdleLog: now.Add(-2 * time.Hour).Format(time.RFC3339)}, now) {
		t.Error("old must be due")
	}
}

func TestRotateLog(t *testing.T) {
	p := filepath.Join(t.TempDir(), "deploy.log")
	os.WriteFile(p, []byte("12345"), 0o600)
	rotateLog(p, 10)
	if _, err := os.Stat(p + ".1"); err == nil {
		t.Fatal("small log rotated")
	}
	os.WriteFile(p, []byte(strings.Repeat("x", 11)), 0o600)
	if err := rotateLog(p, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err == nil {
		t.Fatal("log not moved")
	}
	if _, err := os.Stat(p + ".1"); err != nil {
		t.Fatal(err)
	}
}

func TestPruneBackups(t *testing.T) {
	d := t.TempDir()
	for _, n := range []string{"backup-1", "backup-2", "backup-3", "backup-4", "backup-5", "backup-6", "backup-7"} {
		os.Mkdir(filepath.Join(d, n), 0o700)
	}
	os.Mkdir(filepath.Join(d, "other"), 0o700)
	removed, err := pruneBackups(d, 5)
	if err != nil || len(removed) != 2 || removed[0] != "backup-1" || removed[1] != "backup-2" {
		t.Fatalf("removed %v, %v", removed, err)
	}
	if _, err := os.Stat(filepath.Join(d, "other")); err != nil {
		t.Fatal("non-backup dir deleted")
	}
	if got := filepath.Base(newestBackup(d)); got != "backup-7" {
		t.Fatalf("newest %q", got)
	}
}

func TestEnvValue(t *testing.T) {
	c := "# c\nA=1\nexport B=\"two words\"\nC='x'\nD=val # note\nSECRET=hidden\nE=\n"
	for k, want := range map[string]string{"A": "1", "B": "two words", "C": "x", "D": "val", "E": ""} {
		if got, ok := envValue(c, k); !ok || got != want {
			t.Errorf("%s: %q %v", k, got, ok)
		}
	}
	if _, ok := envValue(c, "MISSING"); ok {
		t.Error("missing key found")
	}
}
