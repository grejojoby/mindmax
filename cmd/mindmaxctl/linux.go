package main

// Native Linux service (P6.2, docs/linux.md): install, check and remove Mindmax as a systemd service without Docker.
//
//	mindmaxctl linux install   -binary ./mindmax -database-url URL -public-url URL [-listen 127.0.0.1:9766]
//	mindmaxctl linux status
//	mindmaxctl linux uninstall [-purge -yes]
//
// Install is safe to repeat and to rerun after an interruption: every step checks what is already there, files are
// written through a temporary file and a rename, and the secret key is generated once and then kept. The database is
// checked (`mindmax migrate -check`) before anything is changed; migrations run with the service stopped. Uninstall
// keeps the configuration and the data directory unless -purge -yes is given, and never touches the database.

import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// Paths of the installed service, relative to the root (/ on a real system).
const (
	serviceUser = "mindmax"
	binaryPath  = "/usr/local/bin/mindmax"
	configDir   = "/etc/mindmax"
	envPath     = "/etc/mindmax/mindmax.env"
	dataDir     = "/var/lib/mindmax"
	unitPath    = "/etc/systemd/system/mindmax.service"
)

// runner runs a system command; tests replace it.
type runner func(env []string, name string, args ...string) (string, int, error)

func execRunner(env []string, name string, args ...string) (string, int, error) {
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return string(out), exit.ExitCode(), nil
	}
	if err != nil {
		return string(out), -1, err
	}
	return string(out), 0, nil
}

type linuxHost struct {
	root    string // "/" on a real system; a temporary directory in tests
	systemd bool   // false in containers without systemd: no units are enabled or started
	run     runner
	out     io.Writer
}

func (h linuxHost) path(p string) string { return filepath.Join(h.root, p) }

// unitFile is the systemd unit: an unprivileged account, read-only system, one writable data directory.
func unitFile() string {
	return `[Unit]
Description=Mindmax notes server
Documentation=https://github.com/grejojoby/mindmax/blob/main/docs/linux.md
Wants=network-online.target
After=network-online.target postgresql.service

[Service]
Type=simple
User=` + serviceUser + `
Group=` + serviceUser + `
EnvironmentFile=` + envPath + `
ExecStart=` + binaryPath + ` serve
Restart=on-failure
RestartSec=5
TimeoutStopSec=30
UMask=0077
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
PrivateDevices=true
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
RestrictSUIDSGID=true
LockPersonality=true
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX
ReadWritePaths=` + dataDir + `
StateDirectory=mindmax
StateDirectoryMode=0750

[Install]
WantedBy=multi-user.target
`
}

// readEnv reads KEY=VALUE lines, ignoring blanks and comments.
func readEnv(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("%s: a line is not KEY=VALUE", path)
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '\'' || v[0] == '"') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		out[strings.TrimSpace(k)] = v
	}
	return out, sc.Err()
}

func formatEnv(values map[string]string) string {
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("# Mindmax service settings (mindmaxctl linux install). Keep a copy of MINDMAX_SECRET_KEY: saved provider\n# keys cannot be read without it.\n")
	for _, k := range keys {
		// Single quotes read the same in systemd's EnvironmentFile and in a shell, with no expansion.
		b.WriteString(k + "='" + values[k] + "'\n")
	}
	return b.String()
}

// writeFile writes through a temporary file and a rename, so an interrupted install never leaves half a file.
func writeFile(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".mindmax-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

type installOptions struct {
	binary, databaseURL, publicURL, listen string
	skipPreflight                          bool
}

func (o installOptions) check() error {
	if o.binary == "" {
		return errors.New("-binary is required: the mindmax binary for this machine")
	}
	if u, err := url.Parse(o.databaseURL); o.databaseURL != "" && (err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql")) {
		return errors.New("-database-url must be a postgres:// URL")
	}
	if o.publicURL != "" {
		u, err := url.Parse(o.publicURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("-public-url must be an http(s) URL such as https://notes.example.com")
		}
	}
	if o.listen != "" {
		if _, _, err := net.SplitHostPort(o.listen); err != nil {
			return errors.New("-listen must be host:port, for example 127.0.0.1:9766")
		}
	}
	return nil
}

func (h linuxHost) say(format string, args ...any) { fmt.Fprintf(h.out, format+"\n", args...) }

// install runs every step; each one is idempotent.
func (h linuxHost) install(o installOptions) error {
	if err := o.check(); err != nil {
		return err
	}
	if h.root == "/" && os.Geteuid() != 0 {
		return errors.New("run as root (sudo): the installer creates a system account and system files")
	}
	info, err := os.Stat(o.binary)
	if err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
		return fmt.Errorf("%s is not an executable file", o.binary)
	}

	// 1. Settings: keep what an earlier install wrote (above all the secret key); flags override only what they name.
	env, err := readEnv(h.path(envPath))
	if err != nil {
		return err
	}
	set := func(k, v string) {
		if v != "" {
			env[k] = v
		}
	}
	set("MINDMAX_DATABASE_URL", o.databaseURL)
	set("MINDMAX_PUBLIC_URL", o.publicURL)
	set("MINDMAX_LISTEN_ADDR", o.listen)
	env["MINDMAX_DATA_DIR"] = dataDir
	if env["MINDMAX_LISTEN_ADDR"] == "" {
		env["MINDMAX_LISTEN_ADDR"] = "127.0.0.1:9766"
	}
	if env["MINDMAX_DATABASE_URL"] == "" || env["MINDMAX_PUBLIC_URL"] == "" {
		return errors.New("-database-url and -public-url are required on the first install")
	}
	for k, v := range env {
		if strings.ContainsAny(v, "'\n\r") {
			return fmt.Errorf("%s must not contain a quote or a line break", k)
		}
	}
	if env["MINDMAX_SECRET_KEY"] == "" {
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			return err
		}
		env["MINDMAX_SECRET_KEY"] = base64.StdEncoding.EncodeToString(raw)
		h.say("Generated a new secret key in %s. Keep a copy of it somewhere safe.", envPath)
	}

	// 2. Database preflight, before anything on the system changes.
	runEnv := []string{"MINDMAX_DATABASE_URL=" + env["MINDMAX_DATABASE_URL"]}
	if !o.skipPreflight {
		out, code, err := h.run(runEnv, o.binary, "migrate", "-check")
		if err != nil {
			return fmt.Errorf("could not run the database preflight: %w", err)
		}
		switch code {
		case 0, 3:
			h.say("Database preflight: %s", strings.TrimSpace(out))
		default:
			return fmt.Errorf("the database preflight failed, nothing was changed:\n%s", strings.TrimSpace(out))
		}
	}

	// 3. A dedicated, unprivileged system account.
	if h.root == "/" {
		if _, code, _ := h.run(nil, "getent", "passwd", serviceUser); code != 0 {
			if out, code, err := h.run(nil, "useradd", "--system", "--user-group", "--home-dir", dataDir, "--no-create-home", "--shell", "/usr/sbin/nologin", serviceUser); err != nil || code != 0 {
				return fmt.Errorf("could not create the %s account: %s %v", serviceUser, strings.TrimSpace(out), err)
			}
			h.say("Created the system account %s.", serviceUser)
		}
	}

	// 4. Directories and files, owned so the service can read its settings and write only its data.
	if err := os.MkdirAll(h.path(dataDir), 0o750); err != nil {
		return err
	}
	if err := os.MkdirAll(h.path(configDir), 0o750); err != nil {
		return err
	}
	if err := writeFile(h.path(envPath), []byte(formatEnv(env)), 0o640); err != nil {
		return err
	}
	if h.root == "/" {
		for _, c := range [][]string{{"chown", serviceUser + ":" + serviceUser, dataDir}, {"chmod", "0750", dataDir}, {"chown", "root:" + serviceUser, configDir, envPath}, {"chmod", "0750", configDir}, {"chmod", "0640", envPath}} {
			if out, code, err := h.run(nil, c[0], c[1:]...); err != nil || code != 0 {
				return fmt.Errorf("%s: %s %v", strings.Join(c, " "), strings.TrimSpace(out), err)
			}
		}
	}
	data, err := os.ReadFile(o.binary)
	if err != nil {
		return err
	}

	// 5. Stop a running service before replacing the binary and migrating; start it again afterwards.
	if h.systemd {
		_, _, _ = h.run(nil, "systemctl", "stop", "mindmax.service")
	}
	if err := writeFile(h.path(binaryPath), data, 0o755); err != nil {
		return err
	}
	if out, code, err := h.run(runEnv, h.path(binaryPath), "migrate"); err != nil || code != 0 {
		return fmt.Errorf("migrations failed (the service stays stopped; fix the cause and run install again):\n%s %v", strings.TrimSpace(out), err)
	}
	if err := writeFile(h.path(unitPath), []byte(unitFile()), 0o644); err != nil {
		return err
	}
	if !h.systemd {
		h.say("Installed without systemd. Start it with: sudo -u %s sh -c 'set -a; . %s; exec %s serve'", serviceUser, envPath, binaryPath)
		return nil
	}
	for _, c := range [][]string{{"daemon-reload"}, {"enable", "--now", "mindmax.service"}} {
		if out, code, err := h.run(nil, "systemctl", c...); err != nil || code != 0 {
			return fmt.Errorf("systemctl %s: %s %v", strings.Join(c, " "), strings.TrimSpace(out), err)
		}
	}
	h.say("Mindmax is installed and running as %s. Settings: %s. Data: %s.", "mindmax.service", envPath, dataDir)
	return nil
}

func (h linuxHost) status() error {
	for _, p := range []string{binaryPath, envPath, dataDir, unitPath} {
		state := "present"
		if _, err := os.Stat(h.path(p)); err != nil {
			state = "missing"
		}
		h.say("%-40s %s", p, state)
	}
	if h.systemd {
		out, _, _ := h.run(nil, "systemctl", "is-active", "mindmax.service")
		h.say("%-40s %s", "mindmax.service", strings.TrimSpace(out))
	}
	env, err := readEnv(h.path(envPath))
	if err == nil && env["MINDMAX_DATABASE_URL"] != "" {
		if out, _, err := h.run([]string{"MINDMAX_DATABASE_URL=" + env["MINDMAX_DATABASE_URL"]}, h.path(binaryPath), "migrate", "-check"); err == nil {
			h.say("Database: %s", strings.TrimSpace(out))
		}
	}
	return nil
}

// uninstall removes the service and the binary. Settings and data stay unless purge is confirmed; the database is
// never touched.
func (h linuxHost) uninstall(purge, yes bool) error {
	if purge && !yes {
		return errors.New("-purge deletes the settings (with the secret key) and every attachment and recording in " + dataDir + "; run it again with -yes to confirm")
	}
	if h.root == "/" && os.Geteuid() != 0 {
		return errors.New("run as root (sudo)")
	}
	if h.systemd {
		_, _, _ = h.run(nil, "systemctl", "disable", "--now", "mindmax.service")
	}
	for _, p := range []string{unitPath, binaryPath} {
		if err := os.Remove(h.path(p)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if h.systemd {
		_, _, _ = h.run(nil, "systemctl", "daemon-reload")
	}
	if !purge {
		h.say("Removed the service and the binary. Kept %s and %s; the database was not touched.", configDir, dataDir)
		return nil
	}
	for _, p := range []string{configDir, dataDir} {
		if err := os.RemoveAll(h.path(p)); err != nil {
			return err
		}
	}
	h.say("Removed the service, the binary, %s and %s. The database was not touched; the %s account remains.", configDir, dataDir, serviceUser)
	return nil
}

func linuxCLI(args []string, stdout, stderr io.Writer) int {
	usage := "Usage: mindmaxctl linux install -binary FILE -database-url URL -public-url URL [-listen HOST:PORT] | status | uninstall [-purge -yes] (common: -no-systemd)"
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	fs := flag.NewFlagSet("linux "+args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	var o installOptions
	fs.StringVar(&o.binary, "binary", "", "the mindmax binary to install")
	fs.StringVar(&o.databaseURL, "database-url", "", "PostgreSQL URL (postgres://…)")
	fs.StringVar(&o.publicURL, "public-url", "", "the address people open, e.g. https://notes.example.com")
	fs.StringVar(&o.listen, "listen", "", "listen address (default 127.0.0.1:9766)")
	fs.BoolVar(&o.skipPreflight, "skip-preflight", false, "do not check the database first")
	noSystemd := fs.Bool("no-systemd", false, "install files only (containers without systemd)")
	root := fs.String("root", "/", "install under this directory instead of / (testing)")
	purge := fs.Bool("purge", false, "uninstall: also delete settings and data")
	yes := fs.Bool("yes", false, "confirm -purge")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	h := linuxHost{root: *root, systemd: !*noSystemd, run: execRunner, out: stdout}
	var err error
	switch args[0] {
	case "install":
		err = h.install(o)
	case "status":
		err = h.status()
	case "uninstall":
		err = h.uninstall(*purge, *yes)
	default:
		fmt.Fprintln(stderr, usage)
		return 2
	}
	if err != nil {
		fmt.Fprintln(stderr, "mindmaxctl linux:", err)
		return 1
	}
	return 0
}
