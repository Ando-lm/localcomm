// Package peerlink connects this daemon to another Localcomm daemon so that
// desktops can share the clipboard with each other (PC to PC).
//
// The connection is bidirectional: the dialer sends its own clips and applies
// the clips received from the remote; the remote sees a normal client
// connection and already forwards its clips over it.
package peerlink

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"localcomm/internal/clip"
	"localcomm/internal/config"
	"localcomm/internal/proto"
)

// Pair performs the pairing handshake with another daemon.
func Pair(addr, code, deviceID, deviceName, platform string) (config.PCPeer, error) {
	normalized := normalizeCode(code)
	if len(normalized) < 6 {
		return config.PCPeer{}, fmt.Errorf("codice troppo corto")
	}
	secret := proto.NewSecret()
	secretRaw, err := base64.StdEncoding.DecodeString(secret)
	if err != nil {
		return config.PCPeer{}, err
	}
	nonce := proto.NewNonce()
	nonceRaw, err := base64.StdEncoding.DecodeString(nonce)
	if err != nil {
		return config.PCPeer{}, err
	}
	key := proto.PairKey(normalized, nonceRaw)
	sealed, err := proto.Encrypt(key, secretRaw, nonceRaw)
	if err != nil {
		return config.PCPeer{}, err
	}

	conn, fingerprint, err := dial(addr, "")
	if err != nil {
		return config.PCPeer{}, err
	}
	defer conn.Close()

	if err := writeMessage(conn, proto.Message{
		T:         "pair",
		Proto:     proto.Version,
		DeviceID:  deviceID,
		Name:      deviceName,
		Platform:  platform,
		Nonce:     nonce,
		Proof:     proto.PairProof(normalized, "client", deviceID, nonce),
		SecretEnc: sealed,
	}); err != nil {
		return config.PCPeer{}, err
	}
	response, err := proto.ReadMessage(conn)
	if err != nil {
		return config.PCPeer{}, err
	}
	if response.T != "paired" {
		return config.PCPeer{}, fmt.Errorf("pairing rifiutato: %s", response.Error)
	}
	if !proto.VerifyProof([]byte(normalized), "server", deviceID, response.Nonce, response.Proof) {
		return config.PCPeer{}, fmt.Errorf("il daemon non conosce il codice")
	}
	if response.Fingerprint != "" && response.Fingerprint != fingerprint {
		return config.PCPeer{}, fmt.Errorf("fingerprint del certificato non corrispondente")
	}
	return config.PCPeer{
		ID:          response.ServerID,
		Name:        response.ServerName,
		Platform:    response.Platform,
		Addr:        addr,
		Fingerprint: fingerprint,
		Secret:      secret,
		AddedAt:     time.Now(),
	}, nil
}

// Link keeps a connection to one PC peer.
type Link struct {
	peer     config.PCPeer
	deviceID string
	platform string
	onClip   func(clip.Clip, string, string)
	log      *log.Logger

	out       chan []byte
	writeMu   sync.Mutex
	connMu    sync.Mutex
	conn      net.Conn
	connected atomic.Bool
	closed    chan struct{}
	closeOnce sync.Once
}

// NewLink builds a link for a configured peer.
func NewLink(peer config.PCPeer, deviceID, platform string, onClip func(clip.Clip, string, string), logger *log.Logger) *Link {
	if logger == nil {
		logger = log.Default()
	}
	return &Link{
		peer:     peer,
		deviceID: deviceID,
		platform: platform,
		onClip:   onClip,
		log:      logger,
		out:      make(chan []byte, 32),
		closed:   make(chan struct{}),
	}
}

// Connected reports whether the link is currently up.
func (l *Link) Connected() bool { return l.connected.Load() }

// SendClip forwards a clip, keeping the originating id and origin so a mesh
// of desktops applies and relays every clip exactly once.
func (l *Link) SendClip(id, origin string, c clip.Clip) {
	if !l.connected.Load() {
		return
	}
	if id == "" {
		id = proto.NewID()
	}
	if origin == "" {
		origin = l.deviceID
	}
	b, err := proto.Encode(proto.NewClipMessage(c, origin, id))
	if err != nil {
		return
	}
	select {
	case l.out <- b:
	default:
		// Peer too slow: drop rather than block the hub.
	}
}

// Close stops the link.
func (l *Link) Close() {
	l.closeOnce.Do(func() {
		close(l.closed)
		l.connMu.Lock()
		if l.conn != nil {
			_ = l.conn.Close()
		}
		l.connMu.Unlock()
	})
}

// Run keeps the link connected until ctx is cancelled or Close is called.
func (l *Link) Run(ctx context.Context) {
	backoff := 2 * time.Second
	for {
		select {
		case <-ctx.Done():
			return
		case <-l.closed:
			return
		default:
		}
		err := l.session(ctx)
		if err != nil {
			l.log.Printf("pc peer %s: %v", l.peer.Name, err)
		}
		select {
		case <-ctx.Done():
			return
		case <-l.closed:
			return
		case <-time.After(backoff):
		}
		if backoff < 30*time.Second {
			backoff *= 2
			if backoff > 30*time.Second {
				backoff = 30 * time.Second
			}
		}
	}
}

func (l *Link) session(ctx context.Context) error {
	conn, _, err := dial(l.peer.Addr, l.peer.Fingerprint)
	if err != nil {
		return err
	}
	defer conn.Close()

	l.connMu.Lock()
	l.conn = conn
	l.connMu.Unlock()
	defer func() {
		l.connMu.Lock()
		if l.conn == conn {
			l.conn = nil
		}
		l.connMu.Unlock()
	}()

	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	if err := l.handshake(conn); err != nil {
		return err
	}
	_ = conn.SetDeadline(time.Time{})
	l.connected.Store(true)
	defer l.connected.Store(false)
	l.log.Printf("pc peer online: %s (%s)", l.peer.Name, l.peer.ID)

	done := make(chan struct{})
	go l.writeLoop(conn, done)
	defer close(done)

	// Keep the link alive and detect half-open connections: a dead peer would
	// otherwise stay "online" forever and clips would be lost silently.
	stopPing := make(chan struct{})
	defer close(stopPing)
	go func() {
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-stopPing:
				return
			case <-ticker.C:
				if err := l.write(conn, proto.Message{T: "ping"}); err != nil {
					_ = conn.Close()
					return
				}
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-l.closed:
			return nil
		default:
		}
		_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		m, err := proto.ReadMessage(conn)
		if err != nil {
			return err
		}
		switch m.T {
		case "clip":
			c, ok := proto.DecodeClip(m, clip.MaxImageBytes)
			if !ok || m.Origin == l.deviceID {
				continue
			}
			if l.onClip != nil {
				l.onClip(c, m.Origin, m.ID)
			}
		case "ping":
			l.write(conn, proto.Message{T: "pong"})
		}
	}
}

func (l *Link) handshake(conn *tls.Conn) error {
	secret, err := base64.StdEncoding.DecodeString(l.peer.Secret)
	if err != nil || len(secret) != 32 {
		return fmt.Errorf("segreto non valido")
	}
	nonce := proto.NewNonce()
	if err := l.write(conn, proto.Message{
		T:        "hello",
		Proto:    proto.Version,
		DeviceID: l.deviceID,
		Platform: l.platform,
		Nonce:    nonce,
		Proof:    proto.Proof(secret, "hello", l.deviceID, nonce),
	}); err != nil {
		return err
	}
	response, err := proto.ReadMessage(conn)
	if err != nil {
		return err
	}
	if response.T != "welcome" {
		return fmt.Errorf("hello rifiutato: %s", response.Error)
	}
	if !proto.VerifyProof(secret, "welcome", l.deviceID, response.Nonce, response.Proof) {
		return fmt.Errorf("il peer non conosce il segreto")
	}
	return nil
}

func (l *Link) write(conn net.Conn, m proto.Message) error {
	b, err := proto.Encode(m)
	if err != nil {
		return err
	}
	l.writeMu.Lock()
	defer l.writeMu.Unlock()
	return proto.WriteFrame(conn, b)
}

func (l *Link) writeLoop(conn net.Conn, done <-chan struct{}) {
	for {
		select {
		case <-done:
			return
		case b := <-l.out:
			l.writeMu.Lock()
			err := proto.WriteFrame(conn, b)
			l.writeMu.Unlock()
			if err != nil {
				_ = conn.Close()
				return
			}
		}
	}
}

// Manager owns the configured PC links.
type Manager struct {
	cfg      *config.Config
	deviceID string
	name     string
	platform string
	onClip   func(clip.Clip, string, string)
	log      *log.Logger

	ctx   context.Context
	mu    sync.RWMutex
	links map[string]*Link
}

// NewManager builds a manager.
func NewManager(cfg *config.Config, deviceID, name, platform string, onClip func(clip.Clip, string, string), logger *log.Logger) *Manager {
	if logger == nil {
		logger = log.Default()
	}
	return &Manager{
		cfg:      cfg,
		deviceID: deviceID,
		name:     name,
		platform: platform,
		onClip:   onClip,
		log:      logger,
		ctx:      context.Background(),
		links:    make(map[string]*Link),
	}
}

// Start opens the links for every configured PC peer.
func (m *Manager) Start(ctx context.Context) {
	m.ctx = ctx
	for _, peer := range m.cfg.SnapshotPCPeers() {
		m.add(peer)
	}
}

// AddByPairing pairs with a remote daemon and starts the link.
func (m *Manager) AddByPairing(addr, code string) (config.PCPeer, error) {
	peer, err := Pair(addr, code, m.deviceID, m.name, m.platform)
	if err != nil {
		return config.PCPeer{}, err
	}
	m.cfg.UpsertPCPeer(peer)
	if err := m.cfg.Save(); err != nil {
		return peer, err
	}
	m.add(peer)
	return peer, nil
}

// Remove stops and forgets a PC peer.
func (m *Manager) Remove(id string) bool {
	m.mu.Lock()
	link := m.links[id]
	delete(m.links, id)
	m.mu.Unlock()
	if link != nil {
		link.Close()
	}
	return m.cfg.RemovePCPeer(id)
}

// SendClip forwards a clip to all PC peers.
func (m *Manager) SendClip(id, origin string, c clip.Clip) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, link := range m.links {
		link.SendClip(id, origin, c)
	}
}

// Online reports which PC peers are connected.
func (m *Manager) Online() map[string]bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[string]bool, len(m.links))
	for id, link := range m.links {
		out[id] = link.Connected()
	}
	return out
}

func (m *Manager) add(peer config.PCPeer) {
	m.mu.Lock()
	if _, exists := m.links[peer.ID]; exists {
		m.mu.Unlock()
		return
	}
	link := NewLink(peer, m.deviceID, m.platform, m.onClip, m.log)
	m.links[peer.ID] = link
	m.mu.Unlock()
	m.log.Printf("pc peer configurato: %s (%s) %s", peer.Name, peer.ID, peer.Addr)
	go link.Run(m.ctx)
}

func dial(addr, expectedFingerprint string) (*tls.Conn, string, error) {
	cfg := &tls.Config{
		InsecureSkipVerify: true, // pinned manually below
		MinVersion:         tls.VersionTLS13,
	}
	if expectedFingerprint != "" {
		cfg.VerifyPeerCertificate = func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return fmt.Errorf("nessun certificato")
			}
			sum := sha256.Sum256(rawCerts[0])
			got := hex.EncodeToString(sum[:])
			if got != expectedFingerprint {
				return fmt.Errorf("fingerprint inatteso: %s", got)
			}
			return nil
		}
	}
	dialer := &net.Dialer{Timeout: 6 * time.Second, KeepAlive: 15 * time.Second}
	conn, err := tls.DialWithDialer(dialer, "tcp", addr, cfg)
	if err != nil {
		return nil, "", err
	}
	state := conn.ConnectionState()
	if len(state.PeerCertificates) == 0 {
		conn.Close()
		return nil, "", fmt.Errorf("nessun certificato")
	}
	sum := sha256.Sum256(state.PeerCertificates[0].Raw)
	return conn, hex.EncodeToString(sum[:]), nil
}

func writeMessage(conn net.Conn, m proto.Message) error {
	b, err := proto.Encode(m)
	if err != nil {
		return err
	}
	return proto.WriteFrame(conn, b)
}

func normalizeCode(code string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(code) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}
