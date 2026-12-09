// Package gitsync exports a workspace's notes to a Git repository the person connects (P2.8). It is
// one-way: Mindmax owns one directory on one branch, writes the Markdown export there (the P2.7 layout, so
// it re-imports through P2.5), commits only when something changed and pushes without ever forcing. If the
// branch's history no longer contains Mindmax's last commit, the run stops and reports it.
//
// It uses the git binary (the container image installs it): every Git server speaks it, and it keeps a
// Git implementation out of this codebase. Credentials reach git only through its environment
// (GIT_CONFIG_* headers), never through arguments, files, the repository or logs.
package gitsync

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/grejojoby/mindmax/internal/database"
	"github.com/grejojoby/mindmax/internal/identity"
	"github.com/grejojoby/mindmax/internal/portability/export"
)

// Sealer encrypts the access token at rest (the meetings Sealer, keyed by MINDMAX_SECRET_KEY).
type Sealer interface {
	Seal(plain, aad []byte) ([]byte, error)
	Open(blob, aad []byte) ([]byte, error)
}

type Service struct {
	Pool     *database.DB
	Exporter *export.Exporter
	Sealer   Sealer // nil: connecting is refused, nothing is stored in plain text
	Dir      string // working clones live under Dir/gitsync
	Git      string // git binary; "git" when empty
	// AllowFileURLs permits file:// repositories (tests only).
	AllowFileURLs bool
	Now           func() time.Time

	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

// Config is what the settings screen shows. The token is never returned.
type Config struct {
	RepoURL         string          `json:"repoUrl"`
	Branch          string          `json:"branch"`
	Directory       string          `json:"directory"`
	Username        string          `json:"username"`
	HasToken        bool            `json:"hasToken"`
	IntervalMinutes int             `json:"intervalMinutes"`
	Paused          bool            `json:"paused"`
	LastRunAt       *time.Time      `json:"lastRunAt"`
	LastSuccessAt   *time.Time      `json:"lastSuccessAt"`
	LastError       string          `json:"lastError"`
	LastCommit      string          `json:"lastCommit"`
	LastReport      json.RawMessage `json:"lastReport"`
}

// Report describes one run.
type Report struct {
	At        string   `json:"at"`
	Notes     int      `json:"notes"`
	Files     int      `json:"files"`
	Added     int      `json:"added"`
	Modified  int      `json:"modified"`
	Deleted   int      `json:"deleted"`
	Renamed   int      `json:"renamed"`
	Committed bool     `json:"committed"`
	Commit    string   `json:"commit,omitempty"`
	Problems  []string `json:"problems"`
}

var (
	ErrNotConnected = errors.New("no repository is connected")
	ErrNoKey        = errors.New("set MINDMAX_SECRET_KEY on the server to store a repository token")
	ErrBusy         = errors.New("a sync is already running")
	ErrDiverged     = errors.New("the branch changed outside Mindmax (its history no longer contains Mindmax's last commit); nothing was pushed. Point Mindmax at a new branch, or restore the branch")
)

// InputError is a refusal of settings the person can fix.
type InputError struct{ Message string }

func (e *InputError) Error() string { return e.Message }

var (
	branchRe = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,100}$`)
	dirSeg   = regexp.MustCompile(`^[A-Za-z0-9 ._-]{1,100}$`)
)

func validBranch(b string) bool {
	return branchRe.MatchString(b) && !strings.HasPrefix(b, "-") && !strings.HasPrefix(b, "/") && !strings.HasSuffix(b, "/") &&
		!strings.Contains(b, "..") && !strings.Contains(b, "//") && !strings.HasSuffix(b, ".lock") && !strings.Contains(b, "@{")
}

func validDirectory(d string) bool {
	if d == "" || len(d) > 100 || strings.HasPrefix(d, "/") {
		return false
	}
	for _, seg := range strings.Split(d, "/") {
		if !dirSeg.MatchString(seg) || seg == "." || seg == ".." || strings.EqualFold(seg, ".git") || strings.TrimSpace(seg) != seg {
			return false
		}
	}
	return true
}

func (s *Service) validURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(raw) > 500 {
		return false
	}
	switch u.Scheme {
	case "https":
		return u.Host != "" && u.Path != "" && u.Path != "/"
	case "file":
		return s.AllowFileURLs && u.Path != ""
	}
	return false
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func aad(p identity.Principal) []byte {
	return []byte("mindmax-git-sync\x00" + p.UserID + "\x00" + p.WorkspaceID)
}

// Get returns the connected repository, or ErrNotConnected.
func (s *Service) Get(ctx context.Context, p identity.Principal) (Config, error) {
	var c Config
	var sealed, report []byte
	var lastRun, lastSuccess database.NullTime
	err := s.Pool.QueryRow(ctx, `SELECT repo_url,branch,directory,username,token_sealed,interval_minutes,paused,last_run_at,last_success_at,last_error,last_commit,last_report FROM mindmax_git_sync WHERE owner_id=$1 AND workspace_id=$2`, p.UserID, p.WorkspaceID).
		Scan(&c.RepoURL, &c.Branch, &c.Directory, &c.Username, &sealed, &c.IntervalMinutes, &c.Paused, &lastRun, &lastSuccess, &c.LastError, &c.LastCommit, &report)
	if errors.Is(err, database.ErrNoRows) {
		return c, ErrNotConnected
	}
	if err != nil {
		return c, err
	}
	if lastRun.Valid {
		c.LastRunAt = &lastRun.Time
	}
	if lastSuccess.Valid {
		c.LastSuccessAt = &lastSuccess.Time
	}
	c.LastReport = report
	c.HasToken = len(sealed) > 0
	return c, nil
}

// Settings is a connect or update request. An empty Token keeps the stored one.
type Settings struct {
	RepoURL         string `json:"repoUrl"`
	Branch          string `json:"branch"`
	Directory       string `json:"directory"`
	Username        string `json:"username"`
	Token           string `json:"token"`
	IntervalMinutes int    `json:"intervalMinutes"`
	Paused          bool   `json:"paused"`
	Acknowledged    bool   `json:"acknowledged"` // the person accepted that note content leaves this server
}

func (s *Service) Save(ctx context.Context, p identity.Principal, in Settings) (Config, error) {
	in.RepoURL, in.Branch, in.Directory, in.Username = strings.TrimSpace(in.RepoURL), strings.TrimSpace(in.Branch), strings.Trim(strings.TrimSpace(in.Directory), "/"), strings.TrimSpace(in.Username)
	if in.Branch == "" {
		in.Branch = "mindmax"
	}
	if in.Directory == "" {
		in.Directory = "mindmax"
	}
	switch {
	case !in.Acknowledged:
		return Config{}, &InputError{"Confirm that your notes will be copied to this repository."}
	case !s.validURL(in.RepoURL):
		return Config{}, &InputError{"Use the repository's HTTPS address, without a user name or token in it (for example https://github.com/you/notes.git)."}
	case !validBranch(in.Branch):
		return Config{}, &InputError{"That branch name is not valid."}
	case !validDirectory(in.Directory):
		return Config{}, &InputError{"Use a folder name made of letters, numbers, spaces, dots, dashes and underscores."}
	case len(in.Username) > 100 || strings.ContainsAny(in.Username, ":\r\n"):
		return Config{}, &InputError{"That user name is not valid."}
	case in.IntervalMinutes != 0 && (in.IntervalMinutes < 15 || in.IntervalMinutes > 10080):
		return Config{}, &InputError{"Sync every 15 minutes to 7 days, or only when asked."}
	case len(in.Token) > 1000 || strings.ContainsAny(in.Token, "\r\n"):
		return Config{}, &InputError{"That token is not valid."}
	}
	var sealed any // nil stores NULL, which keeps the stored token on update
	if in.Token != "" {
		if s.Sealer == nil {
			return Config{}, ErrNoKey
		}
		blob, err := s.Sealer.Seal([]byte(in.Token), aad(p))
		if err != nil {
			return Config{}, err
		}
		sealed = blob
	}
	// A different repository, branch or folder starts a new history: forget the last commit.
	_, err := s.Pool.Exec(ctx, `INSERT INTO mindmax_git_sync(owner_id,workspace_id,repo_url,branch,directory,username,token_sealed,interval_minutes,paused)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT(owner_id,workspace_id) DO UPDATE SET
		  last_commit=CASE WHEN (mindmax_git_sync.repo_url,mindmax_git_sync.branch,mindmax_git_sync.directory)=(EXCLUDED.repo_url,EXCLUDED.branch,EXCLUDED.directory) THEN mindmax_git_sync.last_commit ELSE '' END,
		  repo_url=EXCLUDED.repo_url,branch=EXCLUDED.branch,directory=EXCLUDED.directory,username=EXCLUDED.username,
		  token_sealed=COALESCE(EXCLUDED.token_sealed,mindmax_git_sync.token_sealed),
		  interval_minutes=EXCLUDED.interval_minutes,paused=EXCLUDED.paused,updated_at=mm_now()`,
		p.UserID, p.WorkspaceID, in.RepoURL, in.Branch, in.Directory, in.Username, sealed, in.IntervalMinutes, in.Paused)
	if err != nil {
		return Config{}, err
	}
	return s.Get(ctx, p)
}

// Disconnect forgets the repository and its token and removes the working clone. The repository
// itself is left as it is.
func (s *Service) Disconnect(ctx context.Context, p identity.Principal) error {
	lock := s.lock(p)
	lock.Lock()
	defer lock.Unlock()
	if _, err := s.Pool.Exec(ctx, `DELETE FROM mindmax_git_sync WHERE owner_id=$1 AND workspace_id=$2`, p.UserID, p.WorkspaceID); err != nil {
		return err
	}
	return os.RemoveAll(s.workdir(p))
}

func (s *Service) lock(p identity.Principal) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locks == nil {
		s.locks = map[string]*sync.Mutex{}
	}
	k := p.UserID + "\x00" + p.WorkspaceID
	if s.locks[k] == nil {
		s.locks[k] = &sync.Mutex{}
	}
	return s.locks[k]
}

func (s *Service) workdir(p identity.Principal) string {
	sum := sha256.Sum256([]byte(p.UserID + "\x00" + p.WorkspaceID))
	return filepath.Join(s.Dir, "gitsync", hex.EncodeToString(sum[:12]))
}

type creds struct{ user, token string }

func (s *Service) credentials(ctx context.Context, p identity.Principal) (Config, creds, error) {
	c, err := s.Get(ctx, p)
	if err != nil {
		return c, creds{}, err
	}
	var sealed []byte
	if err := s.Pool.QueryRow(ctx, `SELECT token_sealed FROM mindmax_git_sync WHERE owner_id=$1 AND workspace_id=$2`, p.UserID, p.WorkspaceID).Scan(&sealed); err != nil {
		return c, creds{}, err
	}
	cr := creds{user: c.Username}
	if len(sealed) > 0 {
		if s.Sealer == nil {
			return c, cr, ErrNoKey
		}
		plain, err := s.Sealer.Open(sealed, aad(p))
		if err != nil {
			return c, cr, errors.New("the stored token cannot be read with this server's key; enter it again")
		}
		cr.token = string(plain)
	}
	if cr.user == "" {
		cr.user = "x-access-token"
	}
	return c, cr, nil
}

// git runs one command in dir with the credentials in its environment and returns redacted output.
type runner struct {
	bin  string
	dir  string
	env  []string
	hide []string
}

func (s *Service) runner(dir string, cr creds) *runner {
	bin := s.Git
	if bin == "" {
		bin = "git"
	}
	env := []string{"GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "HOME=" + dir, "LC_ALL=C", "PATH=" + os.Getenv("PATH")}
	var hide []string
	if cr.token != "" {
		basic := base64.StdEncoding.EncodeToString([]byte(cr.user + ":" + cr.token))
		env = append(env, "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.extraHeader", "GIT_CONFIG_VALUE_0=Authorization: Basic "+basic)
		hide = append(hide, cr.token, basic)
	}
	return &runner{bin: bin, dir: dir, env: env, hide: hide}
}

func (r *runner) run(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, r.bin, args...)
	cmd.Dir, cmd.Env = r.dir, r.env
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	text := Redact(out.String(), r.hide...)
	if err != nil {
		return text, fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(text))
	}
	return text, nil
}

var userinfo = regexp.MustCompile(`(?i)(https?://)[^/@\s]+@`)

// Redact removes secrets, Authorization headers and URL user info from git output, and bounds it.
func Redact(s string, secrets ...string) string {
	for _, v := range secrets {
		if v != "" {
			s = strings.ReplaceAll(s, v, "[redacted]")
		}
	}
	s = regexp.MustCompile(`(?i)authorization:[^\n]*`).ReplaceAllString(s, "Authorization: [redacted]")
	s = userinfo.ReplaceAllString(s, "${1}[redacted]@")
	if len(s) > 900 {
		s = s[:900] + "…"
	}
	return s
}

// Test checks that the repository answers with the stored credentials.
func (s *Service) Test(ctx context.Context, p identity.Principal) error {
	c, cr, err := s.credentials(ctx, p)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp(s.Dir, "gitsync-test-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	_, err = s.runner(dir, cr).run(ctx, "ls-remote", "--heads", c.RepoURL)
	return err
}

// Sync runs one export-commit-push. It records the outcome on the connection either way.
func (s *Service) Sync(ctx context.Context, p identity.Principal) (Report, error) {
	lock := s.lock(p)
	if !lock.TryLock() {
		return Report{}, ErrBusy
	}
	defer lock.Unlock()
	rep, err := s.sync(ctx, p)
	rep.At = s.now().UTC().Format(time.RFC3339)
	if rep.Problems == nil {
		rep.Problems = []string{}
	}
	raw, _ := json.Marshal(rep)
	bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err != nil {
		msg := err.Error()
		if len(msg) > 1000 {
			msg = msg[:1000]
		}
		_, _ = s.Pool.Exec(bg, `UPDATE mindmax_git_sync SET last_run_at=$3,last_error=$4,last_report=$5 WHERE owner_id=$1 AND workspace_id=$2`, p.UserID, p.WorkspaceID, database.TS(s.now()), msg, string(raw))
		return rep, err
	}
	_, err = s.Pool.Exec(bg, `UPDATE mindmax_git_sync SET last_run_at=$3,last_success_at=$3,last_error='',last_commit=CASE WHEN $4='' THEN last_commit ELSE $4 END,last_report=$5 WHERE owner_id=$1 AND workspace_id=$2`, p.UserID, p.WorkspaceID, database.TS(s.now()), rep.Commit, string(raw))
	return rep, err
}

func (s *Service) sync(ctx context.Context, p identity.Principal) (Report, error) {
	rep := Report{Problems: []string{}}
	c, cr, err := s.credentials(ctx, p)
	if err != nil {
		return rep, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	dir := s.workdir(p)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return rep, err
	}
	g := s.runner(dir, cr)
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		if _, err := g.run(ctx, "init", "--quiet"); err != nil {
			return rep, err
		}
	}
	for _, kv := range [][2]string{{"user.name", "Mindmax"}, {"user.email", "mindmax@localhost"}, {"commit.gpgsign", "false"}, {"core.quotepath", "false"}} {
		if _, err := g.run(ctx, "config", kv[0], kv[1]); err != nil {
			return rep, err
		}
	}
	remoteRef := "refs/remotes/mindmax/" + c.Branch
	_, _ = g.run(ctx, "update-ref", "-d", remoteRef)
	_, fetchErr := g.run(ctx, "fetch", "--quiet", "--no-tags", c.RepoURL, "+refs/heads/"+c.Branch+":"+remoteRef)
	remoteExists := fetchErr == nil
	if fetchErr != nil && !strings.Contains(strings.ToLower(fetchErr.Error()), "couldn't find remote ref") {
		return rep, fetchErr
	}
	if remoteExists {
		if c.LastCommit != "" {
			if _, err := g.run(ctx, "merge-base", "--is-ancestor", c.LastCommit, remoteRef); err != nil {
				return rep, ErrDiverged
			}
		}
		if _, err := g.run(ctx, "checkout", "--quiet", "--force", "-B", c.Branch, remoteRef); err != nil {
			return rep, err
		}
	} else {
		if c.LastCommit != "" {
			rep.Problems = append(rep.Problems, "The branch was missing on the server; Mindmax created it again.")
		}
		if _, err := g.run(ctx, "symbolic-ref", "HEAD", "refs/heads/"+c.Branch); err != nil {
			return rep, err
		}
		_, _ = g.run(ctx, "update-ref", "-d", "refs/heads/"+c.Branch)
		if _, err := g.run(ctx, "read-tree", "--empty"); err != nil {
			return rep, err
		}
	}
	if _, err := g.run(ctx, "clean", "-fdxq"); err != nil {
		return rep, err
	}

	// Replace Mindmax's directory with a fresh export. Everything else on the branch is left alone.
	target := filepath.Join(dir, filepath.FromSlash(c.Directory))
	if err := os.RemoveAll(target); err != nil {
		return rep, err
	}
	m, err := s.writeExport(ctx, p, target)
	if err != nil {
		return rep, err
	}
	rep.Notes, rep.Files = len(m.Notes), len(m.Files)
	rep.Problems = append(rep.Problems, m.Problems...)

	if _, err := g.run(ctx, "add", "--all", "--", c.Directory); err != nil {
		return rep, err
	}
	status, err := g.run(ctx, "diff", "--cached", "--name-status", "-M")
	if err != nil {
		return rep, err
	}
	// The manifest records the export time, so it differs on every run. Alone, that is not a change.
	manifest := strings.TrimSuffix(c.Directory, "/") + "/" + export.ManifestName
	if strings.TrimSpace(status) == "M\t"+manifest {
		if _, err := g.run(ctx, "reset", "--quiet", "--hard", "HEAD"); err != nil {
			return rep, err
		}
		return rep, nil
	}
	for _, line := range strings.Split(strings.TrimSpace(status), "\n") {
		switch {
		case line == "":
		case strings.HasPrefix(line, "A"):
			rep.Added++
		case strings.HasPrefix(line, "D"):
			rep.Deleted++
		case strings.HasPrefix(line, "R"):
			rep.Renamed++
		default:
			rep.Modified++
		}
	}
	if rep.Added+rep.Deleted+rep.Renamed+rep.Modified == 0 {
		return rep, nil // nothing changed: no commit, no push
	}
	msg := fmt.Sprintf("Mindmax: %d added, %d changed, %d renamed, %d removed\n\nOne-way export of %d notes and %d files.", rep.Added, rep.Modified, rep.Renamed, rep.Deleted, rep.Notes, rep.Files)
	if _, err := g.run(ctx, "commit", "--quiet", "--no-verify", "-m", msg); err != nil {
		return rep, err
	}
	head, err := g.run(ctx, "rev-parse", "HEAD")
	if err != nil {
		return rep, err
	}
	head = strings.TrimSpace(head)
	if _, err := g.run(ctx, "push", "--quiet", "--no-verify", c.RepoURL, "HEAD:refs/heads/"+c.Branch); err != nil {
		low := strings.ToLower(err.Error())
		if strings.Contains(low, "non-fast-forward") || strings.Contains(low, "rejected") || strings.Contains(low, "fetch first") {
			return rep, errors.New("the branch changed while syncing; nothing was overwritten. The next sync will build on it")
		}
		return rep, err
	}
	rep.Committed, rep.Commit = true, head
	return rep, nil
}

// writeExport writes the Markdown export (export.Exporter.Write) into target.
func (s *Service) writeExport(ctx context.Context, p identity.Principal, target string) (export.Manifest, error) {
	tmp, err := os.CreateTemp(s.Dir, "gitsync-export-*.zip")
	if err != nil {
		return export.Manifest{}, err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	m, err := s.Exporter.Write(ctx, p.UserID, p.WorkspaceID, tmp)
	if err != nil {
		return m, err
	}
	size, err := tmp.Seek(0, io.SeekCurrent)
	if err != nil {
		return m, err
	}
	zr, err := zip.NewReader(tmp, size)
	if err != nil {
		return m, err
	}
	for _, f := range zr.File {
		if !filepath.IsLocal(filepath.FromSlash(f.Name)) {
			return m, errors.New("unsafe export path")
		}
		dst := filepath.Join(target, filepath.FromSlash(f.Name))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return m, err
		}
		rc, err := f.Open()
		if err != nil {
			return m, err
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err == nil {
			_, err = io.Copy(out, rc)
			if cerr := out.Close(); err == nil {
				err = cerr
			}
		}
		rc.Close()
		if err != nil {
			return m, err
		}
	}
	return m, nil
}

// Run syncs every connection that is due, once a minute, until ctx ends.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.RunDue(ctx)
		}
	}
}

// RunDue syncs connections whose interval has passed.
func (s *Service) RunDue(ctx context.Context) {
	rows, err := s.Pool.Query(ctx, `SELECT owner_id,workspace_id FROM mindmax_git_sync WHERE NOT paused AND interval_minutes>0 AND token_sealed IS NOT NULL AND (last_run_at IS NULL OR last_run_at <= strftime('%Y-%m-%dT%H:%M:%fZ', $1, '-' || interval_minutes || ' minutes'))`, database.TS(s.now()))
	if err != nil {
		return
	}
	var due []identity.Principal
	for rows.Next() {
		var p identity.Principal
		if rows.Scan(&p.UserID, &p.WorkspaceID) == nil {
			due = append(due, p)
		}
	}
	rows.Close()
	for _, p := range due {
		if ctx.Err() != nil {
			return
		}
		_, _ = s.Sync(ctx, p)
	}
}
