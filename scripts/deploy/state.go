package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// State is persisted in state.json next to the clean clone.
type State struct {
	LastDeployedSHA string `json:"lastDeployedSha"`
	PreviousSHA     string `json:"previousSha,omitempty"`
	LastAttemptSHA  string `json:"lastAttemptSha"`
	LastResult      string `json:"lastResult"` // "success", "failure" or ""
	FailedStep      string `json:"failedStep,omitempty"`
	Message         string `json:"message,omitempty"`
	LastBackup      string `json:"lastBackup,omitempty"`
	UpdatedAt       string `json:"updatedAt,omitempty"`
	LastIdleLog     string `json:"lastIdleLog,omitempty"`
}

func readState(path string) (State, error) {
	var s State
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(b, &s)
}

func writeState(path string, s State) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// decide says whether origin/main at remote should be deployed.
func decide(remote string, s State, force bool) (bool, string) {
	switch {
	case remote == "":
		return false, "no remote SHA"
	case force:
		return true, "forced"
	case remote == s.LastDeployedSHA:
		return false, "already deployed"
	case remote == s.LastAttemptSHA && s.LastResult == "failure":
		return false, "already failed; waiting for a new commit"
	}
	return true, "new commit"
}

// idleLogDue reports whether the hourly "no change" line should be written.
func idleLogDue(s State, now time.Time) bool {
	t, err := time.Parse(time.RFC3339, s.LastIdleLog)
	return err != nil || now.Sub(t) >= time.Hour
}

// rotateLog moves path to path.1 when it exceeds max bytes.
func rotateLog(path string, max int64) error {
	fi, err := os.Stat(path)
	if err != nil || fi.Size() <= max {
		return nil
	}
	return os.Rename(path, path+".1")
}

// pruneBackups deletes all but the newest keep "backup-*" directories (names carry a UTC timestamp).
func pruneBackups(dir string, keep int) ([]string, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range ents {
		if e.IsDir() && strings.HasPrefix(e.Name(), "backup-") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	var removed []string
	for len(names) > keep {
		if err := os.RemoveAll(filepath.Join(dir, names[0])); err != nil {
			return removed, err
		}
		removed = append(removed, names[0])
		names = names[1:]
	}
	return removed, nil
}

// newestBackup returns the lexically newest backup-* directory, or "".
func newestBackup(dir string) string {
	ents, _ := os.ReadDir(dir)
	last := ""
	for _, e := range ents {
		if e.IsDir() && strings.HasPrefix(e.Name(), "backup-") && e.Name() > last {
			last = e.Name()
		}
	}
	if last == "" {
		return ""
	}
	return filepath.Join(dir, last)
}

// envValue returns the value of key in dotenv-style content. Only the requested key is returned.
func envValue(content, key string) (string, bool) {
	sc := bufio.NewScanner(strings.NewReader(content))
	val, found := "", false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) != key {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		} else if i := strings.Index(v, " #"); i >= 0 {
			v = strings.TrimSpace(v[:i])
		}
		val, found = v, true
	}
	return val, found
}
