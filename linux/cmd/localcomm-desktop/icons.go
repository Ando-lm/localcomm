package main

import (
	"embed"
	"runtime"
)

//go:embed assets/*
var assets embed.FS

// iconBytes returns the tray icon for a state: ICO on Windows, PNG elsewhere.
func iconBytes(state string) []byte {
	name := "assets/icon-" + state + ".png"
	if runtime.GOOS == "windows" {
		name = "assets/icon-" + state + ".ico"
	}
	data, err := assets.ReadFile(name)
	if err != nil {
		data, _ = assets.ReadFile("assets/icon-gray.png")
	}
	return data
}
