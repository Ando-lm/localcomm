//go:build darwin

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const launchAgent = "dev.localcomm.desktop.plist"

// autostartEnabled reports whether the LaunchAgent plist is installed.
func autostartEnabled() bool {
	_, err := os.Stat(plistPath())
	return err == nil
}

func plistPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "LaunchAgents", launchAgent)
}

// programCommand returns the command LaunchAgent should run. When the binary
// lives inside a bundle we restart the bundle so LSUIElement applies.
func programCommand() ([]string, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if i := strings.Index(exe, ".app/Contents/MacOS/"); i >= 0 {
		return []string{"/usr/bin/open", "-a", exe[:i+len(".app")]}, nil
	}
	return []string{exe}, nil
}

// setAutostart installs or removes the per-user LaunchAgent.
func setAutostart(on bool) error {
	path := plistPath()
	uid := os.Getuid()
	if !on {
		_ = exec.Command("launchctl", "bootout", fmt.Sprintf("gui/%d", uid), path).Run()
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	args, err := programCommand()
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString(`<plist version="1.0"><dict>` + "\n")
	b.WriteString(`  <key>Label</key><string>dev.localcomm.desktop</string>` + "\n")
	b.WriteString(`  <key>ProgramArguments</key><array>` + "\n")
	for _, a := range args {
		b.WriteString("    <string>" + xmlEscape(a) + "</string>\n")
	}
	b.WriteString(`  </array>` + "\n")
	b.WriteString(`  <key>RunAtLoad</key><true/>` + "\n")
	b.WriteString(`  <key>KeepAlive</key><false/>` + "\n")
	b.WriteString(`</dict></plist>` + "\n")

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		return err
	}
	// Load now; it is fine if it is already loaded.
	_ = exec.Command("launchctl", "bootstrap", fmt.Sprintf("gui/%d", uid), path).Run()
	return nil
}

func xmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}
