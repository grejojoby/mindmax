// Command mindmaxctl backs up, verifies and restores a Docker Compose deployment of Mindmax with the bundled
// PostgreSQL (P6.3, docs/operations.md). It drives `docker compose` in the current directory, so the deployment's
// .env (COMPOSE_FILE, COMPOSE_PROJECT_NAME) applies; -env-file and -project select another deployment.
//
//	mindmaxctl backup  [-out backups] [-keep-stopped]
//	mindmaxctl verify  DIR
//	mindmaxctl restore -yes [-no-safety-backup] DIR
//
// A backup is a paired, consistent copy taken with the app stopped: the database (pg_dump custom format, as the
// PostgreSQL admin user) and the data volume (attachments and meeting audio), with a manifest of SHA-256 checksums.
// Restore verifies the backup, takes a safety backup of the current state, replaces the database and the data
// volume, runs the migrations (so an older backup is upgraded) and starts the app.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const manifestName = "manifest.json"

// Manifest describes one backup.
type Manifest struct {
	Format        int              `json:"format"`
	Created       time.Time        `json:"created"`
	Project       string           `json:"project"`
	Image         string           `json:"image"`
	SchemaVersion string           `json:"schemaVersion"`
	Files         map[string]Entry `json:"files"`
}

// Entry is one file of a backup.
type Entry struct {
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type deployment struct {
	envFile, project string
	stdout           io.Writer
}

func (d deployment) composeArgs(args ...string) []string {
	base := []string{"compose"}
	if d.envFile != "" {
		base = append(base, "--env-file", d.envFile)
	}
	if d.project != "" {
		base = append(base, "-p", d.project)
	}
	return append(base, args...)
}

// run executes docker with stdin from in (may be nil) and stdout to out (nil: captured and returned).
func run(in io.Reader, out io.Writer, args ...string) (string, error) {
	cmd := exec.Command("docker", args...)
	cmd.Stdin = in
	var buf, errBuf bytes.Buffer
	if out != nil {
		cmd.Stdout = out
	} else {
		cmd.Stdout = &buf
	}
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errBuf.String())
		if len(msg) > 500 {
			msg = msg[len(msg)-500:]
		}
		return "", fmt.Errorf("docker %s: %v: %s", strings.Join(redact(args), " "), err, msg)
	}
	return strings.TrimSpace(buf.String()), nil
}

// redact keeps SQL and paths out of error messages short; nothing secret is passed on the command line.
func redact(args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		if len(a) > 80 {
			a = a[:80] + "…"
		}
		out[i] = a
	}
	return out
}

func (d deployment) compose(in io.Reader, out io.Writer, args ...string) (string, error) {
	return run(in, out, d.composeArgs(args...)...)
}

func (d deployment) logf(format string, a ...any) { fmt.Fprintf(d.stdout, format+"\n", a...) }

// model reads the resolved Compose project: its name, the app image and the data volume's real name.
func (d deployment) model() (project, image, volume string, err error) {
	raw, err := d.compose(nil, nil, "config", "--format", "json")
	if err != nil {
		return "", "", "", err
	}
	var m struct {
		Name     string `json:"name"`
		Services map[string]struct {
			Image string `json:"image"`
		} `json:"services"`
		Volumes map[string]struct {
			Name string `json:"name"`
		} `json:"volumes"`
	}
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return "", "", "", errors.New("could not read the Compose configuration")
	}
	if _, ok := m.Services["postgres"]; !ok {
		return "", "", "", errors.New("this deployment has no bundled postgres service; back up an external database with its own tools (see docs/operations.md)")
	}
	vol := m.Volumes["attachment-data"].Name
	if vol == "" {
		vol = m.Name + "_attachment-data"
	}
	return m.Name, m.Services["app"].Image, vol, nil
}

func (d deployment) appRunning() bool {
	out, err := d.compose(nil, nil, "ps", "--status", "running", "-q", "app")
	return err == nil && out != ""
}

func (d deployment) psql(db, sql string) (string, error) {
	return d.compose(nil, nil, "exec", "-T", "postgres", "psql", "-v", "ON_ERROR_STOP=1", "-U", "postgres", "-d", db, "-Atc", sql)
}

func sum(path string) (Entry, error) {
	f, err := os.Open(path)
	if err != nil {
		return Entry{}, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return Entry{Size: n, SHA256: hex.EncodeToString(h.Sum(nil))}, err
}

// backup writes a new backup directory under outDir and returns its path.
func (d deployment) backup(outDir, label string, keepStopped bool) (string, error) {
	project, image, volume, err := d.model()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(outDir, label+"-"+time.Now().UTC().Format("20060102T150405Z"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	wasRunning := d.appRunning()
	if wasRunning {
		d.logf("Stopping the app so the database and files match…")
		if _, err := d.compose(nil, nil, "stop", "app"); err != nil {
			return "", err
		}
	}
	restart := func() {
		if wasRunning && !keepStopped {
			d.logf("Starting the app again…")
			if _, err := d.compose(nil, nil, "up", "-d", "--no-build", "--wait", "app"); err != nil {
				d.logf("warning: the app did not start again: %v", err)
			}
		}
	}
	defer restart()
	version, err := d.psql("mindmax", "SELECT coalesce(max(version),0) FROM public.mindmax_schema_migrations")
	if err != nil {
		return "", fmt.Errorf("read the schema version: %w", err)
	}
	dump, err := os.OpenFile(filepath.Join(dir, "mindmax.dump"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	d.logf("Dumping the database (schema version %s)…", version)
	_, err = d.compose(nil, dump, "exec", "-T", "postgres", "pg_dump", "-Fc", "-U", "postgres", "mindmax")
	if cerr := dump.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	d.logf("Archiving the data volume %s…", volume)
	if _, err := run(nil, nil, "run", "--rm", "--network", "none", "--user", "0", "--entrypoint", "tar", "-v", volume+":/data:ro", "-v", abs+":/out", image,
		"czf", "/out/data.tgz", "-C", "/data", "."); err != nil {
		return "", err
	}
	m := Manifest{Format: 1, Created: time.Now().UTC(), Project: project, Image: image, SchemaVersion: version, Files: map[string]Entry{}}
	for _, name := range []string{"mindmax.dump", "data.tgz"} {
		e, err := sum(filepath.Join(dir, name))
		if err != nil {
			return "", err
		}
		m.Files[name] = e
	}
	raw, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, manifestName), append(raw, '\n'), 0o600); err != nil {
		return "", err
	}
	if err := d.verify(dir); err != nil {
		return "", fmt.Errorf("the new backup failed verification: %w", err)
	}
	d.logf("Backup written to %s", dir)
	return dir, nil
}

// verify checks the manifest's checksums and that both archives can be read.
func (d deployment) verify(dir string) error {
	raw, err := os.ReadFile(filepath.Join(dir, manifestName))
	if err != nil {
		return fmt.Errorf("no manifest: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil || m.Format != 1 {
		return errors.New("unreadable or unsupported manifest")
	}
	for _, name := range []string{"mindmax.dump", "data.tgz"} {
		want, ok := m.Files[name]
		if !ok {
			return fmt.Errorf("manifest lacks %s", name)
		}
		got, err := sum(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("%s does not match its checksum: the backup is damaged", name)
		}
	}
	dump, err := os.Open(filepath.Join(dir, "mindmax.dump"))
	if err != nil {
		return err
	}
	defer dump.Close()
	list, err := d.compose(dump, nil, "exec", "-T", "postgres", "pg_restore", "-l")
	if err != nil || !strings.Contains(list, "mindmax_notes") {
		return fmt.Errorf("the database dump cannot be read: %v", err)
	}
	if _, image, _, err := d.model(); err == nil {
		abs, _ := filepath.Abs(dir)
		if _, err := run(nil, nil, "run", "--rm", "--network", "none", "--user", "0", "--entrypoint", "tar", "-v", abs+":/in:ro", image, "tzf", "/in/data.tgz"); err != nil {
			return fmt.Errorf("the data archive cannot be read: %w", err)
		}
	}
	d.logf("Backup %s is intact (schema version %s, %s).", dir, m.SchemaVersion, m.Created.Format(time.RFC3339))
	return nil
}

// restore replaces the deployment's database and data volume with the backup in dir.
func (d deployment) restore(dir, safetyOut string, safety bool) error {
	if err := d.verify(dir); err != nil {
		return err
	}
	_, image, volume, err := d.model()
	if err != nil {
		return err
	}
	if safety {
		d.logf("Taking a safety backup of the current state first…")
		if _, err := d.backup(safetyOut, "before-restore", true); err != nil {
			return fmt.Errorf("safety backup failed, nothing was restored: %w", err)
		}
	}
	d.logf("Stopping the app…")
	if _, err := d.compose(nil, nil, "stop", "app"); err != nil {
		return err
	}
	d.logf("Replacing the database…")
	for _, sql := range []string{
		"DROP DATABASE IF EXISTS mindmax WITH (FORCE)",
		"CREATE DATABASE mindmax OWNER mindmax",
		"REVOKE ALL ON DATABASE mindmax FROM PUBLIC",
	} {
		if _, err := d.psql("postgres", sql); err != nil {
			return err
		}
	}
	if _, err := d.psql("mindmax", "ALTER SCHEMA public OWNER TO mindmax; REVOKE CREATE ON SCHEMA public FROM PUBLIC"); err != nil {
		return err
	}
	dump, err := os.Open(filepath.Join(dir, "mindmax.dump"))
	if err != nil {
		return err
	}
	defer dump.Close()
	if _, err := d.compose(dump, nil, "exec", "-T", "postgres", "pg_restore", "-U", "postgres", "-d", "mindmax", "--exit-on-error", "--single-transaction", "--no-comments"); err != nil {
		return fmt.Errorf("database restore failed (the safety backup holds the previous state): %w", err)
	}
	d.logf("Replacing the data volume %s…", volume)
	abs, _ := filepath.Abs(dir)
	if _, err := run(nil, nil, "run", "--rm", "--network", "none", "--user", "0", "--entrypoint", "sh", "-v", volume+":/data", "-v", abs+":/in:ro", image, "-c",
		"find /data -mindepth 1 -delete && tar xzf /in/data.tgz -C /data && chown -R 65532:65532 /data"); err != nil {
		return fmt.Errorf("file restore failed (the safety backup holds the previous state): %w", err)
	}
	d.logf("Running migrations…")
	if _, err := d.compose(nil, nil, "run", "--rm", "migrate"); err != nil {
		return err
	}
	d.logf("Starting the app…")
	if _, err := d.compose(nil, nil, "up", "-d", "--no-build", "--wait", "app"); err != nil {
		return err
	}
	d.logf("Restored from %s.", dir)
	return nil
}

func main() { os.Exit(cli(os.Args[1:], os.Stdout, os.Stderr)) }

func cli(args []string, stdout, stderr io.Writer) int {
	usage := "Usage: mindmaxctl backup [-out DIR] [-keep-stopped] | verify DIR | restore -yes [-no-safety-backup] DIR (common: -env-file FILE -project NAME) | linux install|status|uninstall (docs/linux.md)"
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	if args[0] == "linux" {
		return linuxCLI(args[1:], stdout, stderr)
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	envFile := fs.String("env-file", "", "Compose env file (default: .env in this directory)")
	project := fs.String("project", "", "Compose project name (default: from the env file)")
	out := fs.String("out", "backups", "directory for new backups")
	keep := fs.Bool("keep-stopped", false, "leave the app stopped after a backup")
	yes := fs.Bool("yes", false, "confirm that restore replaces the current database and files")
	noSafety := fs.Bool("no-safety-backup", false, "restore without first backing up the current state")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	d := deployment{envFile: *envFile, project: *project, stdout: stdout}
	var err error
	switch args[0] {
	case "backup":
		_, err = d.backup(*out, "backup", *keep)
	case "verify":
		if fs.NArg() != 1 {
			fmt.Fprintln(stderr, usage)
			return 2
		}
		err = d.verify(fs.Arg(0))
	case "restore":
		if fs.NArg() != 1 {
			fmt.Fprintln(stderr, usage)
			return 2
		}
		if !*yes {
			fmt.Fprintln(stderr, "Restore replaces the current database and files. Run it again with -yes to confirm.")
			return 2
		}
		err = d.restore(fs.Arg(0), *out, !*noSafety)
	default:
		fmt.Fprintln(stderr, usage)
		return 2
	}
	if err != nil {
		fmt.Fprintln(stderr, "mindmaxctl:", err)
		return 1
	}
	return 0
}
