//go:build windows

package i18n

import "golang.org/x/sys/windows"

var (
	kernel32                     = windows.NewLazySystemDLL("kernel32.dll")
	procGetUserDefaultUILanguage = kernel32.NewProc("GetUserDefaultUILanguage")
)

// Detect asks Windows for the user UI language and maps the primary language.
func Detect() Lang {
	r, _, _ := procGetUserDefaultUILanguage.Call()
	primary := uint16(r) & 0x3ff
	if primary == 0x10 { // Italian
		return IT
	}
	return EN
}
