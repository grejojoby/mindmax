// Command deploy is the local continuous-deployment pipeline for Mindmax (docs/local-deploy.md).
package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	defaultWorktree = "/Users/grejo.j/IdeaProjects/mindmax"
	goRoot          = "/Users/grejo.j/.gvm/gos/go1.25.5"
	label           = "dev.mindmax.deploy"
	appBundleID     = "dev.mindmax.mac"
	logMax          = 5 << 20
	basePath        = "/usr/local/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"
)

type config struct {
	worktree, base, src, stateFile, lockFile, bin, ctl, backups string
	logDir, logFile, plist, envFile, goBin                      string
}

func newConfig() (config, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return config{}, err
	}
	base := filepath.Join(home, "Library", "Application Support", "Mindmax Deploy")
	logDir := filepath.Join(home, "Library", "Logs", "Mindmax Deploy")
	return config{
		worktree:  defaultWorktree,
		base:      base,
		src:       filepath.Join(base, "src"),
		stateFile: filepath.Join(base, "state.json"),
		lockFile:  filepath.Join(base, "deploy.lock"),
		bin:       filepath.Join(base, "mindmax-deploy"),
		ctl:       filepath.Join(base, "mindmaxctl"),
		backups:   filepath.Join(base, "backups"),
		logDir:    logDir,
		logFile:   filepath.Join(logDir, "deploy.log"),
		plist:     filepath.Join(home, "Library", "LaunchAgents", label+".plist"),
		envFile:   filepath.Join(defaultWorktree, ".env"),
		goBin:     filepath.Join(goRoot, "bin", "go"),
	}, nil
}

var logOut io.Writer = os.Stdout

func logf(format string, a ...any) {
	fmt.Fprintf(logOut, "%s %s\n", time.Now().Format(time.RFC3339), fmt.Sprintf(format, a...))
}

// applyEnv fixes the process environment: pinned Go, explicit PATH, no ambient PG* settings.
// It is applied to this process so child tools (mindmaxctl runs "docker") inherit it.
func applyEnv() {
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); strings.HasPrefix(k, "PG") {
			os.Unsetenv(k)
		}
	}
	os.Setenv("GOROOT", goRoot)
	os.Setenv("PATH", filepath.Join(goRoot, "bin")+":"+basePath)
}

func lookIn(pathList, name string) string {
	for _, d := range filepath.SplitList(pathList) {
		p := filepath.Join(d, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

func notify(msg string) {
	esc := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(msg)
	exec.Command("osascript", "-e", fmt.Sprintf(`display notification "%s" with title "Mindmax Deploy"`, esc)).Run()
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "Usage: deploy install | uninstall | run [-force] [-dry] | status")
		os.Exit(2)
	}
	c, err := newConfig()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	applyEnv()
	switch os.Args[1] {
	case "install":
		err = cmdInstall(c)
	case "uninstall":
		err = cmdUninstall(c)
	case "status":
		err = cmdStatus(c)
	case "run":
		os.Exit(cmdRun(c, os.Args[2:]))
	default:
		fmt.Fprintln(os.Stderr, "Usage: deploy install | uninstall | run [-force] [-dry] | status")
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "deploy:", err)
		os.Exit(1)
	}
}
