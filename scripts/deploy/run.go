package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type step struct {
	name string
	fn   func() error
}

type runner struct {
	c                          config
	docker, npm                string
	registry, port, project    string
	image                      string
	backupDir                  string
	appWasRunning, appReplaced bool
}

// exec runs a command, capturing output; only the tail of a failing command is logged.
func (r *runner) exec(dir, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = os.Environ()
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	if err := cmd.Run(); err != nil {
		tail := strings.TrimSpace(buf.String())
		if len(tail) > 2000 {
			tail = "..." + tail[len(tail)-2000:]
		}
		logf("%s %s failed:\n%s", filepath.Base(name), strings.Join(args, " "), tail)
		return fmt.Errorf("%s: %v", filepath.Base(name), err)
	}
	return nil
}

func (r *runner) loadEnv() {
	r.port, r.project, r.image = "9766", "mindmax", "mindmax:local"
	b, err := os.ReadFile(r.c.envFile)
	if err != nil {
		return
	}
	s := string(b)
	r.registry, _ = envValue(s, "MINDMAX_NPM_REGISTRY")
	if v, ok := envValue(s, "MINDMAX_HTTP_PORT"); ok && v != "" {
		r.port = v
	}
	if v, ok := envValue(s, "COMPOSE_PROJECT_NAME"); ok && v != "" {
		r.project = v
	}
	if v, ok := envValue(s, "MINDMAX_IMAGE"); ok && v != "" {
		r.image = v
	}
	r.docker, r.npm = lookIn(basePath, "docker"), findNpm()
}

func (r *runner) steps(sha string) []step {
	c, src := r.c, r.c.src
	web := filepath.Join(src, "web")
	npmArgs := func(a ...string) []string {
		if r.registry != "" && a[0] == "ci" {
			a = append(a, "--registry", r.registry)
		}
		return append([]string{"--prefix", web}, a...)
	}
	return []step{
		{"git checkout " + sha, func() error { return r.exec(src, "git", "checkout", "--force", "--detach", sha) }},
		{"git clean -fdx -e web/node_modules", func() error { return r.exec(src, "git", "clean", "-fdx", "-e", "web/node_modules") }},
		{"go build ./...", func() error { return r.exec(src, c.goBin, "build", "./...") }},
		{"go vet ./...", func() error { return r.exec(src, c.goBin, "vet", "./...") }},
		{"go test -count=1 ./...", func() error { return r.exec(src, c.goBin, "test", "-count=1", "./...") }},
		{"npm --prefix web ci", func() error { return r.exec(src, r.npm, npmArgs("ci")...) }},
		{"npm --prefix web test", func() error { return r.exec(src, r.npm, npmArgs("test")...) }},
		{"npm --prefix web run typecheck", func() error { return r.exec(src, r.npm, npmArgs("run", "typecheck")...) }},
		{"build Mac app (apps/macos/build-app.sh)", func() error { return r.exec(filepath.Join(src, "apps/macos"), "/bin/sh", "build-app.sh") }},
		{"install Mac app into /Applications", r.installApp},
		{"back up the data volume (SQLite + attachments, keep newest 5)", r.backup},
		{"docker compose up --build -d --wait (project " + r.project + ")", r.composeUp},
		{"wait for /readyz on 127.0.0.1:" + r.port + " (120 s)", r.waitReady},
	}
}

func cmdRun(c config, args []string) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	force := fs.Bool("force", false, "deploy origin/main even if already deployed or failed")
	dry := fs.Bool("dry", false, "print the steps without executing them")
	if fs.Parse(args) != nil {
		return 2
	}
	r := &runner{c: c}
	r.loadEnv()
	if *dry {
		fmt.Printf("dry run: nothing is executed\nworktree origin: read at run time from %s\nstate: %s\nclone: %s\nlog: %s\nenv file: %s (only registry, port, project read)\ndocker: %q  npm: %q\n1. git clone <origin> (only if the clone is missing)\n2. git fetch origin main; compare with last deployed SHA (force=%v)\n",
			c.worktree, c.stateFile, c.src, c.logFile, c.envFile, r.docker, r.npm, *force)
		for i, s := range r.steps("<origin/main sha>") {
			fmt.Printf("%d. %s\n", i+3, s.name)
		}
		fmt.Println("on failure: record state.json, log, notification; installed app/server untouched until the install steps")
		return 0
	}
	for _, d := range []string{c.base, c.logDir, c.backups} {
		os.MkdirAll(d, 0o755)
	}
	rotateLog(c.logFile, logMax)
	lf, err := os.OpenFile(c.lockFile, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil || syscall.Flock(int(lf.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return 0 // another run is active
	}
	defer lf.Close()
	if r.docker == "" || r.npm == "" {
		logf("docker or npm not found in %s", basePath)
		return 1
	}
	st, err := readState(c.stateFile)
	if err != nil {
		logf("state.json unreadable: %v", err)
		return 1
	}
	sha, err := r.fetch()
	if err != nil {
		logf("fetch failed: %v", err)
		return 1
	}
	ok, why := decide(sha, st, *force)
	if !ok {
		if idleLogDue(st, time.Now()) {
			logf("no deploy (%s): %s", why, short(sha))
			st.LastIdleLog = time.Now().Format(time.RFC3339)
			writeState(c.stateFile, st)
		}
		return 0
	}
	logf("deploying %s (%s)", short(sha), why)
	for _, s := range r.steps(sha) {
		logf("step: %s", s.name)
		if err := s.fn(); err != nil {
			msg := err.Error()
			if len(msg) > 300 {
				msg = msg[:300]
			}
			logf("FAILED at %s: %s", s.name, msg)
			if r.backupDir != "" {
				logf("rollback: previous SHA %s; backup %s; restore data.tar.gz into the data volume and check out the previous SHA (docs/local-deploy.md)", orNone(st.LastDeployedSHA), r.backupDir)
			}
			st.LastAttemptSHA, st.LastResult, st.FailedStep, st.Message = sha, "failure", s.name, msg
			st.LastBackup, st.UpdatedAt = firstNonEmpty(r.backupDir, st.LastBackup), time.Now().Format(time.RFC3339)
			writeState(c.stateFile, st)
			notify(fmt.Sprintf("Mindmax %s failed at %s", short(sha), s.name))
			return 1
		}
	}
	st.PreviousSHA, st.LastDeployedSHA, st.LastAttemptSHA = st.LastDeployedSHA, sha, sha
	st.LastResult, st.FailedStep, st.Message, st.LastBackup = "success", "", "", r.backupDir
	st.UpdatedAt = time.Now().Format(time.RFC3339)
	writeState(c.stateFile, st)
	logf("deployed %s (previous %s)", short(sha), orNone(st.PreviousSHA))
	notify(fmt.Sprintf("Mindmax %s deployed (app + server)", short(sha)))
	return 0
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// fetch ensures the clean clone exists, fetches origin/main and returns its SHA.
func (r *runner) fetch() (string, error) {
	c := r.c
	if _, err := os.Stat(filepath.Join(c.src, ".git")); err != nil {
		out, err := exec.Command("git", "-C", c.worktree, "remote", "get-url", "origin").Output()
		if err != nil {
			return "", fmt.Errorf("reading origin URL: %v", err)
		}
		if err := r.exec(c.base, "git", "clone", strings.TrimSpace(string(out)), c.src); err != nil {
			return "", err
		}
	}
	if err := r.exec(c.src, "git", "fetch", "origin", "main"); err != nil {
		return "", err
	}
	out, err := exec.Command("git", "-C", c.src, "rev-parse", "origin/main").Output()
	return strings.TrimSpace(string(out)), err
}
