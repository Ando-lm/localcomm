//go:build windows

// Package btwin implements the Bluetooth RFCOMM/SPP server for Windows.
//
// It binds an RFCOMM socket to the first free channel, publishes an SPP SDP
// record (so Android can discover it with createRfcommSocketToServiceRecord)
// and accepts incoming connections, handing them to the hub as net.Conn.
package btwin

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	ws2_32         = syscall.NewLazyDLL("ws2_32.dll")
	pWSAStartup    = ws2_32.NewProc("WSAStartup")
	pSocket        = ws2_32.NewProc("socket")
	pBind          = ws2_32.NewProc("bind")
	pListen        = ws2_32.NewProc("listen")
	pAccept        = ws2_32.NewProc("accept")
	pGetsockname   = ws2_32.NewProc("getsockname")
	pClosesocket   = ws2_32.NewProc("closesocket")
	pRecv          = ws2_32.NewProc("recv")
	pSend          = ws2_32.NewProc("send")
	pWSASetService = ws2_32.NewProc("WSASetServiceW")
	pWSAErr        = ws2_32.NewProc("WSAGetLastError")
)

const (
	afBTH          = 32
	sockStream     = 1
	bthProtoRfcomm = 3
	nsBTH          = 16
	btPortAny      = 0xFFFFFFFF
)

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type blob struct {
	Size uint32
	Data unsafe.Pointer
}

type wsaQuerySet struct {
	Size              uint32
	ServiceName       *uint16
	ServiceClassID    *guid
	Version           unsafe.Pointer
	Comment           *uint16
	NameSpace         uint32
	NSProviderID      *guid
	Context           *uint16
	NumberOfProtocols uint32
	Protocols         unsafe.Pointer
	QueryString       *uint16
	NumberOfCsAddrs   uint32
	CsaBuffer         unsafe.Pointer
	OutputFlags       uint32
	Blob              *blob
}

// sppGUID is 00001101-0000-1000-8000-00805F9B34FB.
var sppGUID = guid{Data1: 0x00001101, Data2: 0x0000, Data3: 0x1000, Data4: [8]byte{0x80, 0x00, 0x00, 0x80, 0x5F, 0x9B, 0x34, 0xFB}}

// Server is an RFCOMM listener.
type Server struct {
	fd      uintptr
	address string
	channel uint32
	log     *log.Logger
}

// Address returns the local Bluetooth address as "AA:BB:CC:DD:EE:FF".
func (s *Server) Address() string { return s.address }

// Start binds an RFCOMM channel, publishes the SPP service and accepts
// connections until ctx is cancelled.
func Start(ctx context.Context, onConn func(net.Conn), logger *log.Logger) (*Server, error) {
	s, err := Listen(logger)
	if err != nil {
		return nil, err
	}
	s.Serve(ctx, onConn)
	return s, nil
}

// Listen binds an RFCOMM channel and publishes the SPP SDP record. Call Serve
// to accept connections (the address is needed before creating the hub).
func Listen(logger *log.Logger) (*Server, error) {
	if logger == nil {
		logger = log.Default()
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	var data [512]byte
	if r, _, _ := pWSAStartup.Call(0x202, uintptr(unsafe.Pointer(&data[0]))); int32(r) != 0 {
		return nil, fmt.Errorf("WSAStartup: %d", r)
	}

	fd, _, err := pSocket.Call(afBTH, sockStream, bthProtoRfcomm)
	if int32(fd) == -1 {
		return nil, fmt.Errorf("socket bluetooth: %v", err)
	}

	buf := make([]byte, 30)
	binary.LittleEndian.PutUint16(buf[0:], afBTH)
	binary.LittleEndian.PutUint64(buf[2:], 0)
	binary.LittleEndian.PutUint32(buf[26:], btPortAny)
	if r, _, err := pBind.Call(fd, uintptr(unsafe.Pointer(&buf[0])), 30); int32(r) != 0 {
		pClosesocket.Call(fd)
		return nil, fmt.Errorf("bind bluetooth: %v", err)
	}

	nameLen := uint32(30)
	if r, _, err := pGetsockname.Call(fd, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&nameLen))); int32(r) != 0 {
		pClosesocket.Call(fd)
		return nil, fmt.Errorf("getsockname: %v", err)
	}
	btAddr := binary.LittleEndian.Uint64(buf[2:])
	channel := binary.LittleEndian.Uint32(buf[26:])
	addr := fmt.Sprintf("%02X:%02X:%02X:%02X:%02X:%02X",
		(btAddr>>40)&0xFF, (btAddr>>32)&0xFF, (btAddr>>24)&0xFF,
		(btAddr>>16)&0xFF, (btAddr>>8)&0xFF, btAddr&0xFF)

	if r, _, err := pListen.Call(fd, 5); int32(r) != 0 {
		pClosesocket.Call(fd)
		return nil, fmt.Errorf("listen: %v", err)
	}

	s := &Server{fd: fd, address: addr, channel: channel, log: logger}
	if err := s.publish(uint8(channel)); err != nil {
		logger.Printf("bluetooth: SDP non pubblicato: %v", err)
	}
	logger.Printf("bluetooth: RFCOMM in ascolto su %s canale %d", addr, channel)
	return s, nil
}

// Serve accepts connections until ctx is cancelled.
func (s *Server) Serve(ctx context.Context, onConn func(net.Conn)) {
	go func() {
		<-ctx.Done()
		pClosesocket.Call(s.fd)
	}()
	go s.acceptLoop(ctx, onConn)
}

func (s *Server) acceptLoop(ctx context.Context, onConn func(net.Conn)) {
	for {
		fd, _, err := pAccept.Call(s.fd, 0, 0)
		if int32(fd) == -1 {
			select {
			case <-ctx.Done():
				return
			default:
			}
			s.log.Printf("bluetooth: accept: %v", err)
			time.Sleep(500 * time.Millisecond)
			continue
		}
		go onConn(&conn{fd: fd})
	}
}

// publish registers the SPP service in the local SDP server.
func (s *Server) publish(channel uint8) error {
	record := sdpRecord(channel, "Localcomm")
	handle := uintptr(0)
	version := uint32(0x0100)

	// BTH_SET_SERVICE is packed: size 45, pRecord at 44, ulRecordLength at 40.
	raw := make([]byte, 44+len(record))
	binary.LittleEndian.PutUint64(raw[0:], uint64(uintptr(unsafe.Pointer(&version))))
	binary.LittleEndian.PutUint64(raw[8:], uint64(uintptr(unsafe.Pointer(&handle))))
	// fCodService=0, fSdpCreateBlob=1 (bit 1), reserved 0.
	binary.LittleEndian.PutUint32(raw[16:], 1<<1)
	binary.LittleEndian.PutUint32(raw[40:], uint32(len(record)))
	copy(raw[44:], record)

	name, _ := syscall.UTF16PtrFromString("Localcomm")
	b := blob{Size: uint32(len(raw)), Data: unsafe.Pointer(&raw[0])}
	qs := wsaQuerySet{
		Size:           uint32(unsafe.Sizeof(wsaQuerySet{})),
		ServiceName:    name,
		ServiceClassID: &sppGUID,
		NameSpace:      nsBTH,
		Blob:           &b,
	}
	r, _, err := pWSASetService.Call(uintptr(unsafe.Pointer(&qs)), 0 /*RNRSERVICE_REGISTER*/, 0)
	runtime.KeepAlive(raw)
	runtime.KeepAlive(version)
	if int32(r) == 0 {
		return nil
	}
	code, _, _ := pWSAErr.Call()
	return fmt.Errorf("WSASetService: %v (code %d)", err, int32(code))
}

// sdpRecord builds a minimal SPP SDP record for the given channel.
func sdpRecord(channel uint8, name string) []byte {
	attr := func(id uint16, value []byte) []byte {
		out := []byte{0x09, byte(id >> 8), byte(id)}
		return append(out, value...)
	}
	seq := func(items ...[]byte) []byte {
		body := []byte{}
		for _, it := range items {
			body = append(body, it...)
		}
		if len(body) < 256 {
			return append([]byte{0x35, byte(len(body))}, body...)
		}
		return append([]byte{0x36, byte(len(body) >> 8), byte(len(body))}, body...)
	}
	uuid16 := func(v uint16) []byte { return []byte{0x19, byte(v >> 8), byte(v)} }
	uint16v := func(v uint16) []byte { return []byte{0x09, byte(v >> 8), byte(v)} }
	uint8v := func(v uint8) []byte { return []byte{0x08, v} }

	body := []byte{}
	body = append(body, attr(0x0001, seq(uuid16(0x1101)))...)
	body = append(body, attr(0x0004, seq(
		seq(uuid16(0x0100)),
		seq(uuid16(0x0003), uint8v(channel)),
	))...)
	body = append(body, attr(0x0005, seq(uuid16(0x1002)))...)
	body = append(body, attr(0x0006, seq(uint16v(0x656E), uint16v(0x006A), uint16v(0x0100)))...)
	body = append(body, attr(0x0009, seq(seq(uuid16(0x1101), uint16v(0x0102))))...)
	text := []byte(name)
	body = append(body, attr(0x0100, append([]byte{0x25, byte(len(text))}, text...))...)
	if len(body) < 256 {
		return append([]byte{0x35, byte(len(body))}, body...)
	}
	return append([]byte{0x36, byte(len(body) >> 8), byte(len(body))}, body...)
}

// conn adapts a Winsock SOCKET to net.Conn. Deadlines are not supported by
// RFCOMM sockets; the keepalive pings detect dead peers.
type conn struct {
	fd     uintptr
	closed sync.Once
}

func (c *conn) Read(b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	n, _, err := pRecv.Call(c.fd, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 0)
	if int32(n) == -1 {
		return 0, fmt.Errorf("bluetooth recv: %v", err)
	}
	if n == 0 {
		return 0, io.EOF
	}
	return int(n), nil
}

func (c *conn) Write(b []byte) (int, error) {
	written := 0
	for written < len(b) {
		n, _, err := pSend.Call(c.fd, uintptr(unsafe.Pointer(&b[written])), uintptr(len(b)-written), 0)
		if int32(n) == -1 {
			return written, fmt.Errorf("bluetooth send: %v", err)
		}
		if n == 0 {
			return written, errors.New("bluetooth send: zero")
		}
		written += int(n)
	}
	return written, nil
}

func (c *conn) Close() error {
	c.closed.Do(func() { pClosesocket.Call(c.fd) })
	return nil
}

type btAddr struct{}

func (btAddr) Network() string { return "bt" }
func (btAddr) String() string  { return "bluetooth" }

func (c *conn) LocalAddr() net.Addr              { return btAddr{} }
func (c *conn) RemoteAddr() net.Addr             { return btAddr{} }
func (c *conn) SetDeadline(time.Time) error      { return nil }
func (c *conn) SetReadDeadline(time.Time) error  { return nil }
func (c *conn) SetWriteDeadline(time.Time) error { return nil }
