//go:build darwin

package main

import (
	"context"
	"log"
	"net"
)

// macOS cannot publish an SPP SDP record through IOBluetooth on recent macOS
// versions (publishedServiceRecordWithDictionary returns nil), so the desktop
// app does not act as a Bluetooth hub there. LAN sync is unaffected.
func startDesktopBT(*log.Logger) (string, func(context.Context, func(net.Conn)), error) {
	return "", nil, nil
}
