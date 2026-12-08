// Package i18n picks the UI language from the system settings, falling back
// to English. Only the strings used by the local UIs live here.
package i18n

import "strings"

// Lang is a supported language code.
type Lang string

const (
	IT Lang = "it"
	EN Lang = "en"
)

// Supported reports whether lang is available.
func (l Lang) Supported() bool { return l == IT || l == EN }

// fromLocale maps a locale string like "it_IT.UTF-8" or "it-IT" to a Lang.
func fromLocale(locale string) (Lang, bool) {
	l := strings.ToLower(strings.TrimSpace(locale))
	switch {
	case l == "":
		return EN, false
	case strings.HasPrefix(l, "it"):
		return IT, true
	case strings.HasPrefix(l, "en"):
		return EN, true
	}
	return EN, false
}

// Tr translates a key for the given language, falling back to English.
func (l Lang) Tr(key string) string {
	table, ok := texts[l]
	if !ok {
		table = texts[EN]
	}
	if v, ok := table[key]; ok {
		return v
	}
	if v, ok := texts[EN][key]; ok {
		return v
	}
	return key
}

var texts = map[Lang]map[string]string{
	IT: {
		"tray.status":    "Stato",
		"tray.pair":      "Accoppia dispositivo…",
		"tray.panel":     "Apri pannello",
		"tray.pause":     "Metti in pausa",
		"tray.resume":    "Riprendi",
		"tray.autostart": "Avvio automatico",
		"tray.quit":      "Esci",
		"tray.paused":    "in pausa",
		"tray.none":      "nessun dispositivo",
		"tray.connected": "connesso a ",
		"tray.device":    "dispositivo",
		"tray.pc":        "PC",
	},
	EN: {
		"tray.status":          "Status",
		"tray.pair":            "Pair a device…",
		"tray.panel":           "Open panel",
		"tray.pause":           "Pause",
		"tray.resume":          "Resume",
		"tray.autostart":       "Start at login",
		"tray.quit":            "Quit",
		"tray.paused":          "paused",
		"tray.none":            "no device",
		"tray.connected":       "connected to ",
		"tray.device":          "device",
		"tray.pc":              "PC",
		"tray.bt":              "Pair over Bluetooth…",
		"tray.serviceStart":    "Start service",
		"tray.serviceRestart":  "Restart service",
		"tray.forget":          "Forget {name}",
		"tray.noneConnected":   "no device connected",
		"tray.readyTitle":      "Localcomm is ready",
		"tray.readyBody":       "Click the tray icon → Pair a device",
		"tray.errTitle":        "Error",
		"tray.deviceRemoved":   "Device removed",
		"tray.pairUnavailable": "Pairing unavailable",
		"tray.codeTitle":       "Code: {code}",
		"tray.codeBody":        "Valid until {until} · on the tablet: Pair a computer",
		"tray.btUnavailable":   "Bluetooth unavailable",
		"tray.btActiveTitle":   "Bluetooth active for 5 minutes",
		"tray.btActiveBody":    "On the tablet: Settings → Bluetooth → Pair {name}",
		"tray.serviceTitle":    "Service",
		"tray.noSystemctl":     "systemctl not available: {err}",
		"tray.inactive":        "Service not running",
		"tray.pausedNotif":     "Sync paused",
		"tray.panelTitle":      "Localcomm panel",
	},
}
