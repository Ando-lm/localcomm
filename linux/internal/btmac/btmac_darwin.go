//go:build darwin

// Package btmac implements the Bluetooth RFCOMM/SPP server on macOS using the
// IOBluetooth framework. An Objective-C bridge publishes the SDP record,
// accepts incoming RFCOMM channels and exposes each one as a net.Conn through
// a Unix socketpair.
package btmac

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework IOBluetooth -framework Foundation
#include <stdlib.h>

char *lcbt_address(void);
int lcbt_start(const char *name, int *channelOut);
void lcbt_stop(void);
*/
import "C"

import (
	"context"
	"fmt"
	"log"
	"net"
	"os"
	"unsafe"
)

var handler func(net.Conn)

//export goLcbtConn
func goLcbtConn(fd C.int) {
	if handler == nil {
		return
	}
	f := os.NewFile(uintptr(fd), "localcomm-bt")
	if f == nil {
		return
	}
	conn, err := net.FileConn(f)
	_ = f.Close()
	if err != nil {
		return
	}
	handler(conn)
}

// Address returns the local Bluetooth address ("AA:BB:CC:DD:EE:FF").
func Address() string {
	p := C.lcbt_address()
	if p == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(p))
	return C.GoString(p)
}

// Start publishes the SPP service and registers for incoming RFCOMM channels.
func Start(ctx context.Context, onConn func(net.Conn), logger *log.Logger) error {
	if logger == nil {
		logger = log.Default()
	}
	handler = onConn
	name := C.CString("Localcomm")
	defer C.free(unsafe.Pointer(name))

	var channel C.int
	if rc := C.lcbt_start(name, &channel); rc != 0 {
		return fmt.Errorf("IOBluetooth: errore %d", int(rc))
	}
	logger.Printf("bluetooth: RFCOMM SPP in ascolto (canale %d)", int(channel))
	go func() {
		<-ctx.Done()
		C.lcbt_stop()
	}()
	return nil
}
