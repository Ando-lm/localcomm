//go:build !windows && !darwin

package main

import (
	"context"
	"log"
	"net"
)

// Bluetooth is implemented on Windows (btwin) and Linux (demone); the macOS
// desktop app currently has no RFCOMM server.
func startDesktopBT(*log.Logger) (string, func(context.Context, func(net.Conn)), error) {
	return "", nil, nil
}
