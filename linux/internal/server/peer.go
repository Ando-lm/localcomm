package server

import (
	"crypto/tls"
	"net"
	"sync"
	"time"

	"localcomm/internal/identity"
)

func tlsConfig(ident *identity.Identity) *tls.Config {
	return &tls.Config{
		Certificates: []tls.Certificate{ident.Cert},
		MinVersion:   tls.VersionTLS13,
	}
}

func listenTLS(port int, cfg *tls.Config) (net.Listener, error) {
	return tls.Listen("tcp", net.JoinHostPort("", itoa(port)), cfg)
}

// peer is a connected Android device.
type peer struct {
	id        string
	name      string
	transport string
	conn      net.Conn
	send      chan []byte
	done      chan struct{}
	once      sync.Once
}

func newPeer(id, name, transport string, conn net.Conn) *peer {
	return &peer{
		id:        id,
		name:      name,
		transport: transport,
		conn:      conn,
		send:      make(chan []byte, 64),
		done:      make(chan struct{}),
	}
}

func (p *peer) enqueue(b []byte) bool {
	select {
	case <-p.done:
		return false
	default:
	}
	select {
	case p.send <- b:
		return true
	default:
		// The peer is not keeping up: drop it rather than blocking the hub.
		p.close()
		return false
	}
}

func (p *peer) close() {
	p.once.Do(func() {
		close(p.done)
		_ = p.conn.Close()
	})
}

func (p *peer) run(s *Server) {
	go p.writeLoop()
	defer func() {
		s.unregister(p.id, p)
		p.close()
	}()
	for {
		// Clients ping when idle; if nothing arrives for a long time the
		// connection is dead and must be dropped (otherwise it stays online).
		_ = p.conn.SetReadDeadline(time.Now().Add(180 * time.Second))
		m, err := readMessage(p.conn)
		if err != nil {
			return
		}
		if !s.dispatch(p, m) {
			return
		}
	}
}

func (p *peer) writeLoop() {
	for {
		select {
		case <-p.done:
			return
		case b := <-p.send:
			if err := writeFrame(p.conn, b); err != nil {
				p.close()
				return
			}
		}
	}
}
