//go:build windows

package main

import (
	"context"
	"log"
	"net"

	"localcomm/internal/btwin"
)

// startDesktopBT starts the Bluetooth RFCOMM/SPP server on Windows and returns
// its address plus the function that accepts connections.
func startDesktopBT(logger *log.Logger) (string, func(context.Context, func(net.Conn)), error) {
	srv, err := btwin.Listen(logger)
	if err != nil {
		return "", nil, err
	}
	return srv.Address(), srv.Serve, nil
}
