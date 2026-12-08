//go:build linux

package main

import "context"

// On Linux the real tray comes from localcomm-tray; the desktop app is meant
// for Windows and macOS. This stub keeps the code buildable/testable on Linux.
func runTray(ctx context.Context, model *trayModel) {
	model.logger.Printf("desktop app attiva; pannello: %s", model.panelURL)
	<-ctx.Done()
}
