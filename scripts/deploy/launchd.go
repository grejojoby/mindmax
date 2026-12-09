package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func xmlEsc(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

func plistContent(c config) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>%s</string>
	<key>ProgramArguments</key>
	<array><string>%s</string><string>run</string></array>
	<key>StartInterval</key><integer>300</integer>
	<key>RunAtLoad</key><true/>
	<key>StandardOutPath</key><string>%s</string>
	<key>StandardErrorPath</key><string>%s</string>
</dict>
</plist>
`, label, xmlEsc(c.bin), xmlEsc(c.logFile), xmlEsc(c.logFile))
}

func launchctl(args ...string) error {
	out, err := exec.Command("launchctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("launchctl %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func cmdInstall(c config) error {
	for _, d := range []string{c.base, c.logDir, filepath.Dir(c.plist)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	build := exec.Command(c.goBin, "build", "-o", c.bin, "./scripts/deploy")
	build.Dir = c.worktree
	build.Env = os.Environ()
	if out, err := build.CombinedOutput(); err != nil {
		return fmt.Errorf("building the deploy binary: %v\n%s", err, out)
	}
	if err := os.WriteFile(c.plist, []byte(plistContent(c)), 0o644); err != nil {
		return err
	}
	domain := fmt.Sprintf("gui/%d", os.Getuid())
	launchctl("bootout", domain+"/"+label) // not loaded yet is fine
	if err := launchctl("bootstrap", domain, c.plist); err != nil {
		return err
	}
	fmt.Printf("Installed %s (every 300 s and at load). Log: %s\n", c.plist, c.logFile)
	return nil
}

func cmdUninstall(c config) error {
	launchctl("bootout", fmt.Sprintf("gui/%d/%s", os.Getuid(), label))
	if err := os.Remove(c.plist); err != nil && !os.IsNotExist(err) {
		return err
	}
	fmt.Println("Uninstalled", label, "(state, clone, backups and log are kept)")
	return nil
}

func cmdStatus(c config) error {
	s, err := readState(c.stateFile)
	if err != nil {
		return err
	}
	fmt.Printf("Last deployed SHA: %s\nLast attempt SHA:  %s\nLast result:       %s\n", orNone(s.LastDeployedSHA), orNone(s.LastAttemptSHA), orNone(s.LastResult))
	if s.FailedStep != "" {
		fmt.Printf("Failed step:       %s\nMessage:           %s\n", s.FailedStep, s.Message)
	}
	if s.LastBackup != "" {
		fmt.Println("Last backup:      ", s.LastBackup)
	}
	fmt.Println("Updated at:       ", orNone(s.UpdatedAt))
	fmt.Println("Log:              ", c.logFile)
	return nil
}

func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}
