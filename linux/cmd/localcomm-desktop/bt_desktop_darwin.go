//go:build darwin

package main

import (
	"context"
	"log"
	"net"

	"localcomm/internal/btmac"
)

// startDesktopBT starts the macOS Bluetooth RFCOMM/SPP server.
func startDesktopBT(logger *log.Logger) (string, func(context.Context, func(net.Conn)), error) {
	address := btmac.Address()
	return address, func(ctx context.Context, onConn func(net.Conn)) {
		if err := btmac.Start(ctx, onConn, logger); err != nil {
			logger.Printf("bluetooth: %v", err)
		}
	}, nil
}
