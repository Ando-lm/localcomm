//go:build darwin

package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"os"
	"time"

	"localcomm/internal/btmac"
)

func main() {
	f, _ := os.Create("/tmp/lcbt-test.log")
	lg := log.New(f, "bt ", 0)
	fmt.Fprintln(f, "address:", btmac.Address())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := btmac.Start(ctx, func(c net.Conn) { fmt.Fprintln(f, "CONNESSIONE BT RICEVUTA") }, lg)
	fmt.Fprintln(f, "start err:", err)
	f.Sync()
	time.Sleep(40 * time.Second)
}
