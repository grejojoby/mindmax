package importer

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSweepRemovesOnlyExpiredUnneededFiles(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	write := func(name string, age time.Duration) {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	write("old-failed.zip", 15*24*time.Hour)
	write("old-running.zip", 15*24*time.Hour)
	write("recent.zip", time.Hour)
	write("upload-abandoned", 2*time.Hour*24)
	write("upload-inflight", time.Minute)
	write("notes.txt", 100*24*time.Hour)
	removed := sweepDir(dir, now, func(id string) bool { return id == "old-running" })
	if removed != 2 {
		t.Fatalf("removed %d", removed)
	}
	for name, want := range map[string]bool{"old-failed.zip": false, "old-running.zip": true, "recent.zip": true, "upload-abandoned": false, "upload-inflight": true, "notes.txt": true} {
		_, err := os.Stat(filepath.Join(dir, name))
		if (err == nil) != want {
			t.Errorf("%s present=%v want %v", name, err == nil, want)
		}
	}
}

func TestNeedsReviewIgnoresInformationalFindings(t *testing.T) {
	counts := map[string]int{"unresolved-link": 2, "image-not-inline": 5, "front-matter": 1, "asset-missing": 1}
	if got := needsReview(counts); got != 3 {
		t.Fatalf("needsReview = %d, want 3", got)
	}
	if got := needsReview(nil); got != 0 {
		t.Fatalf("needsReview(nil) = %d", got)
	}
}
