//go:build !windows

package i18n

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// Detect reads the locale from the environment; on macOS a Finder-launched
// app has no LANG, so it also asks the system defaults.
func Detect() Lang {
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG", "LANGUAGE"} {
		if v := os.Getenv(key); v != "" {
			if lang, ok := fromLocale(v); ok {
				return lang
			}
		}
	}
	if runtime.GOOS == "darwin" {
		if out, err := exec.Command("/usr/bin/defaults", "read", "-g", "AppleLocale").Output(); err == nil {
			if lang, ok := fromLocale(string(out)); ok {
				return lang
			}
		}
		if out, err := exec.Command("/usr/bin/defaults", "read", "-g", "AppleLanguages").Output(); err == nil {
			s := strings.NewReplacer("\n", "", "(", "", ")", "", " ", "", "\"", "", ",", "").Replace(string(out))
			if lang, ok := fromLocale(s); ok {
				return lang
			}
		}
	}
	return EN
}
