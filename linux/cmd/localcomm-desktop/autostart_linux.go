//go:build linux

package main

// Linux uses the systemd user units installed by install.sh; the desktop app
// is meant for Windows and macOS, so autostart is a no-op here.

func autostartEnabled() bool { return false }

func setAutostart(bool) error { return nil }
