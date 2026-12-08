//go:build !windows

package main

// notifyError is a no-op away from Windows: stderr and desktop.log already
// carry the message.
func notifyError(string, string) {}
