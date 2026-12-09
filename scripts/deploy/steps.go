package main

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	appDest   = "/Applications/Mindmax.app"
	appNew    = "/Applications/.Mindmax.app.new"
	appOld    = "/Applications/.Mindmax.app.old"
	lsregists = "/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"
)

func appIsRunning() bool {
	out, err := exec.Command("osascript", "-e", `application id "`+appBundleID+`" is running`).Output()
	return err == nil && strings.TrimSpace(string(out)) == "true"
}

// installApp replaces /Applications/Mindmax.app atomically and restores the old bundle on failure.
func (r *runner) installApp() (err error) {
	built := filepath.Join(r.c.src, "apps/macos/Mindmax.app")
	r.appWasRunning = appIsRunning()
	if r.appWasRunning {
		exec.Command("osascript", "-e", `quit app id "`+appBundleID+`"`).Run()
		for i := 0; i < 20 && appIsRunning(); i++ {
			time.Sleep(500 * time.Millisecond)
		}
		if appIsRunning() {
			return fmt.Errorf("Mindmax did not quit within 10 s")
		}
	}
	os.RemoveAll(appNew)
	os.RemoveAll(appOld)
	if err := r.exec("", "ditto", built, appNew); err != nil {
		return err
	}
	hadOld := false
	if _, statErr := os.Stat(appDest); statErr == nil {
		hadOld = true
		if err := os.Rename(appDest, appOld); err != nil {
			return err
		}
	}
	defer func() {
		if err != nil {
			os.RemoveAll(appDest)
			if hadOld {
				os.Rename(appOld, appDest)
			}
			os.RemoveAll(appNew)
		}
	}()
	if err = os.Rename(appNew, appDest); err != nil {
		return err
	}
	if err = r.exec("", "codesign", "--verify", "--deep", "--strict", appDest); err != nil {
		return err
	}
	r.exec("", lsregists, "-f", appDest) // best effort
	os.RemoveAll(appOld)
	if r.appWasRunning {
		r.exec("", "open", appDest)
	}
	return nil
}

// backup copies the whole data volume (the SQLite database mindmax.db plus attachments) with the app stopped, so the
// database and its files match. It is skipped on the first deploy, when the volume does not exist yet.
func (r *runner) backup() error {
	volume := r.project + "_data"
	if err := exec.Command(r.docker, "volume", "inspect", volume).Run(); err != nil {
		logf("no data volume %s yet: nothing to back up", volume)
		return nil
	}
	dir := filepath.Join(r.c.backups, "backup-"+time.Now().UTC().Format("20060102T150405Z"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// Stopping is best effort: on the first SQLite deploy the old app may not be running.
	r.exec(r.c.src, r.docker, "compose", "--project-name", r.project, "--env-file", r.c.envFile, "stop", "app")
	// The currently installed app image (Alpine, has tar) does the copy, so nothing is pulled.
	err := r.exec("", r.docker, "run", "--rm", "--pull=never", "--user", "0:0", "--entrypoint", "tar",
		"-v", volume+":/data:ro", "-v", dir+":/backup", r.image, "-C", "/data", "-czf", "/backup/data.tar.gz", ".")
	if err != nil {
		os.RemoveAll(dir)
		return err
	}
	r.backupDir = dir
	logf("backup written to %s", r.backupDir)
	if removed, err := pruneBackups(r.c.backups, 5); err != nil {
		logf("pruning backups: %v", err)
	} else if len(removed) > 0 {
		logf("pruned old backups: %s", strings.Join(removed, ", "))
	}
	return nil
}

func (r *runner) composeUp() error {
	return r.exec(r.c.src, r.docker, "compose", "--project-name", r.project, "--env-file", r.c.envFile, "up", "--build", "-d", "--wait")
}

func (r *runner) waitReady() error {
	url := "http://127.0.0.1:" + r.port + "/readyz"
	client := &http.Client{Timeout: 3 * time.Second}
	deadline := time.Now().Add(120 * time.Second)
	for time.Now().Before(deadline) {
		if resp, err := client.Get(url); err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				return nil
			}
		}
		time.Sleep(2 * time.Second)
	}
	return fmt.Errorf("%s not ready within 120 s", url)
}

// findNpm looks for npm on the fixed PATH, then in the newest nvm Node install (npm is not on the
// launchd PATH on this Mac). The Node bin directory is prepended to PATH so npm can find node.
func findNpm() string {
	if p := lookIn(basePath, "npm"); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	m, _ := filepath.Glob(filepath.Join(home, ".nvm", "versions", "node", "v*", "bin", "npm"))
	if len(m) == 0 {
		return ""
	}
	sort.Strings(m)
	npm := m[len(m)-1]
	os.Setenv("PATH", filepath.Dir(npm)+":"+os.Getenv("PATH"))
	return npm
}
