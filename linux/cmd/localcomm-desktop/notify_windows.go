//go:build windows

package main

import "golang.org/x/sys/windows"

// notifyError shows a native dialog so a GUI-subsystem binary does not fail
// silently when there is no console.
func notifyError(title, text string) {
	t, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	m, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return
	}
	windows.MessageBox(0, m, t, windows.MB_OK|windows.MB_ICONERROR)
}
