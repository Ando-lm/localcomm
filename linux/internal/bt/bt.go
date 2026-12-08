// Package bt implements the Bluetooth RFCOMM/SPP transport for localcomm.
//
// The daemon registers an SPP profile with BlueZ and receives a file
// descriptor for every incoming connection. The descriptor is wrapped in TLS
// (same identity and pinning as the LAN transport) and then handed to the
// server, so the wire protocol is identical on both transports.
package bt

import (
	"context"
	"fmt"
	"log"
	"net"
	"os"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

// SPPUUID is the standard Serial Port Profile UUID.
const SPPUUID = "00001101-0000-1000-8000-00805F9B34FB"

const (
	bluezService = "org.bluez"
	bluezPath    = dbus.ObjectPath("/org/bluez")
	profilePath  = dbus.ObjectPath("/org/localcomm/profile")
	agentPath    = dbus.ObjectPath("/org/localcomm/agent")
)

// agent is a minimal BlueZ pairing agent. Pairing is accepted automatically:
// the Bluetooth link only provides transport, access to clips still requires
// the Localcomm shared secret (HMAC handshake).
type agent struct{}

func (agent) Release() *dbus.Error                                       { return nil }
func (agent) Cancel() *dbus.Error                                        { return nil }
func (agent) RequestPinCode(dbus.ObjectPath) (string, *dbus.Error)       { return "0000", nil }
func (agent) DisplayPinCode(dbus.ObjectPath, string) *dbus.Error         { return nil }
func (agent) RequestPasskey(dbus.ObjectPath) (uint32, *dbus.Error)       { return 0, nil }
func (agent) DisplayPasskey(dbus.ObjectPath, uint32, uint16) *dbus.Error { return nil }
func (agent) RequestConfirmation(dbus.ObjectPath, uint32) *dbus.Error    { return nil }
func (agent) RequestAuthorization(dbus.ObjectPath) *dbus.Error           { return nil }
func (agent) AuthorizeService(dbus.ObjectPath, string) *dbus.Error       { return nil }

// MakeDiscoverable exposes the adapter for a pairing window.
func MakeDiscoverable(minutes int) error {
	if minutes <= 0 || minutes > 30 {
		minutes = 5
	}
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return err
	}
	defer conn.Close()

	objects, err := managedObjects(conn)
	if err != nil {
		return err
	}
	for path, interfaces := range objects {
		if _, ok := interfaces["org.bluez.Adapter1"]; !ok {
			continue
		}
		obj := conn.Object(bluezService, path)
		set := func(name string, value interface{}) error {
			return obj.Call("org.freedesktop.DBus.Properties.Set", 0,
				"org.bluez.Adapter1", name, dbus.MakeVariant(value)).Err
		}
		if err := set("Pairable", true); err != nil {
			return err
		}
		if err := set("DiscoverableTimeout", uint32(minutes*60)); err != nil {
			return err
		}
		return set("Discoverable", true)
	}
	return fmt.Errorf("nessun adattatore bluetooth")
}

// AdapterAddress returns the Bluetooth address of the first adapter, if any.
func AdapterAddress() (string, error) {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return "", err
	}
	defer conn.Close()

	objects, err := managedObjects(conn)
	if err != nil {
		return "", err
	}
	for path, interfaces := range objects {
		if _, ok := interfaces["org.bluez.Adapter1"]; !ok {
			continue
		}
		var address string
		obj := conn.Object(bluezService, path)
		if err := obj.Call("org.freedesktop.DBus.Properties.Get", 0,
			"org.bluez.Adapter1", "Address").Store(&address); err != nil {
			continue
		}
		return address, nil
	}
	return "", fmt.Errorf("nessun adattatore bluetooth")
}

func managedObjects(conn *dbus.Conn) (map[dbus.ObjectPath]map[string]map[string]dbus.Variant, error) {
	var objects map[dbus.ObjectPath]map[string]map[string]dbus.Variant
	err := conn.Object(bluezService, "/").Call("org.freedesktop.DBus.ObjectManager.GetManagedObjects", 0).Store(&objects)
	return objects, err
}

// setAdapterProperty writes a property on the first Bluetooth adapter.
func setAdapterProperty(name string, value interface{}) error {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return err
	}
	defer conn.Close()
	objects, err := managedObjects(conn)
	if err != nil {
		return err
	}
	for path, interfaces := range objects {
		if _, ok := interfaces["org.bluez.Adapter1"]; !ok {
			continue
		}
		return conn.Object(bluezService, path).Call("org.freedesktop.DBus.Properties.Set", 0,
			"org.bluez.Adapter1", name, dbus.MakeVariant(value)).Err
	}
	return fmt.Errorf("nessun adattatore bluetooth")
}

// Server is a registered SPP profile.
type Server struct {
	conn   *dbus.Conn
	log    *log.Logger
	onConn func(net.Conn)

	mu     sync.Mutex
	active net.Conn
	closed bool
}

// Start registers the SPP profile and calls onConn for every connection.
func Start(ctx context.Context, onConn func(net.Conn), logger *log.Logger) (*Server, error) {
	if logger == nil {
		logger = log.Default()
	}
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return nil, fmt.Errorf("system bus: %w", err)
	}

	s := &Server{
		conn:   conn,
		log:    logger,
		onConn: onConn,
	}
	if err := conn.Export(s, profilePath, "org.bluez.Profile1"); err != nil {
		conn.Close()
		return nil, err
	}
	if err := conn.Export(agent{}, agentPath, "org.bluez.Agent1"); err != nil {
		conn.Close()
		return nil, err
	}
	if err := setAdapterProperty("Pairable", true); err != nil {
		s.log.Printf("bluetooth: pairable: %v", err)
	}
	agentManager := conn.Object(bluezService, bluezPath)
	if err := agentManager.Call("org.bluez.AgentManager1.RegisterAgent", 0, agentPath, "NoInputNoOutput").Err; err != nil {
		s.log.Printf("bluetooth: registrazione agent: %v", err)
	} else {
		if err := agentManager.Call("org.bluez.AgentManager1.RequestDefaultAgent", 0, agentPath).Err; err != nil {
			s.log.Printf("bluetooth: agent predefinito: %v", err)
		} else {
			s.log.Printf("bluetooth: agent di pairing attivo")
		}
	}

	var lastErr error
	for channel := uint16(12); channel <= 20; channel++ {
		options := map[string]dbus.Variant{
			"Name":          dbus.MakeVariant("Localcomm"),
			"Role":          dbus.MakeVariant("server"),
			"Channel":       dbus.MakeVariant(channel),
			"AutoConnect":   dbus.MakeVariant(false),
			"ServiceRecord": dbus.MakeVariant(sdpRecord(channel)),
		}
		err = conn.Object(bluezService, bluezPath).
			Call("org.bluez.ProfileManager1.RegisterProfile", 0, profilePath, SPPUUID, options).Err
		if err == nil {
			s.log.Printf("bluetooth: profilo SPP registrato (canale %d)", channel)
			break
		}
		lastErr = err
	}
	if lastErr != nil {
		conn.Close()
		return nil, fmt.Errorf("registrazione profilo SPP: %w", lastErr)
	}

	go func() {
		<-ctx.Done()
		s.Close()
	}()
	return s, nil
}

// NewConnection is called by BlueZ when a client connects.
func (s *Server) NewConnection(device dbus.ObjectPath, fd dbus.UnixFD, _ map[string]dbus.Variant) *dbus.Error {
	file := os.NewFile(uintptr(fd), "rfcomm")
	if file == nil {
		return nil
	}
	conn := &fileConn{file: file, remote: btAddr(string(device))}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		file.Close()
		return nil
	}
	if s.active != nil {
		s.active.Close()
	}
	s.active = conn
	s.mu.Unlock()

	s.log.Printf("bluetooth: connessione da %s", device)

	go func() {
		defer conn.Close()
		s.onConn(conn)
	}()
	return nil
}

// RequestDisconnection is called by BlueZ when the client disconnects.
func (s *Server) RequestDisconnection(_ dbus.ObjectPath) *dbus.Error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active != nil {
		_ = s.active.Close()
		s.active = nil
	}
	return nil
}

// Release is required by org.bluez.Profile1.
func (s *Server) Release() *dbus.Error { return nil }

// Close unregisters the profile.
func (s *Server) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	active := s.active
	s.active = nil
	s.mu.Unlock()

	if active != nil {
		_ = active.Close()
	}
	_ = s.conn.Object(bluezService, bluezPath).
		Call("org.bluez.AgentManager1.UnregisterAgent", 0, agentPath).Err
	_ = s.conn.Object(bluezService, bluezPath).
		Call("org.bluez.ProfileManager1.UnregisterProfile", 0, profilePath).Err
	s.conn.Close()
}

func sdpRecord(channel uint16) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" ?>
<record>
  <attribute id="0x0001">
    <sequence><uuid value="0x1101"/></sequence>
  </attribute>
  <attribute id="0x0004">
    <sequence>
      <sequence><uuid value="0x0100"/></sequence>
      <sequence><uuid value="0x0003"/><uint8 value="0x%02x"/></sequence>
    </sequence>
  </attribute>
  <attribute id="0x0005">
    <sequence><uuid value="0x1002"/></sequence>
  </attribute>
  <attribute id="0x0009">
    <sequence>
      <sequence><uuid value="0x1101"/><uint16 value="0x0102"/></sequence>
    </sequence>
  </attribute>
  <attribute id="0x0100"><text value="Localcomm"/></attribute>
</record>`, channel)
}

// fileConn exposes an RFCOMM file descriptor as a net.Conn.
type fileConn struct {
	file   *os.File
	remote net.Addr
}

func (c *fileConn) Read(p []byte) (int, error)  { return c.file.Read(p) }
func (c *fileConn) Write(p []byte) (int, error) { return c.file.Write(p) }
func (c *fileConn) Close() error                { return c.file.Close() }
func (c *fileConn) LocalAddr() net.Addr         { return btAddr("local") }
func (c *fileConn) RemoteAddr() net.Addr        { return c.remote }
func (c *fileConn) SetDeadline(t time.Time) error {
	return c.file.SetDeadline(t)
}
func (c *fileConn) SetReadDeadline(t time.Time) error {
	return c.file.SetReadDeadline(t)
}
func (c *fileConn) SetWriteDeadline(t time.Time) error {
	return c.file.SetWriteDeadline(t)
}

type btAddr string

func (a btAddr) Network() string { return "bluetooth" }
func (a btAddr) String() string  { return string(a) }
