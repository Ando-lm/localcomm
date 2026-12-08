package server

import (
	"crypto/tls"
	"encoding/base64"
	"log"
	"net"
	"sync"
	"time"

	"localcomm/internal/clip"
	"localcomm/internal/config"
	"localcomm/internal/identity"
	"localcomm/internal/proto"
)

// Options configures a Server.
type Options struct {
	Config    *config.Config
	Ident     *identity.Identity
	OnClip    func(c clip.Clip, origin, id string) // apply a clip received from a peer
	Save      func() error
	Log       *log.Logger
	BTAddress string
	Platform  string
}

// Server is the TLS hub. Every Android device connects to it and clips are
// fanned out to all the other connected devices.
type Server struct {
	cfg    *config.Config
	ident  *identity.Identity
	onClip func(clip.Clip, string, string)
	save   func() error
	log    *log.Logger

	btAddress string
	platform  string

	mu    sync.RWMutex
	peers map[string]*peer

	pairMu    sync.Mutex
	pairUntil time.Time
	pairCode  string
	pairTries int

	seen *seenSet

	lastMu     sync.RWMutex
	lastClip   *clip.Clip
	lastID     string
	lastOrigin string

	// sent records the last clip id delivered to each peer so a reconnect
	// does not replay a clip the device already has.
	sentMu sync.Mutex
	sent   map[string]string

	ln net.Listener
}

// New builds a Server.
func New(opts Options) *Server {
	if opts.Log == nil {
		opts.Log = log.Default()
	}
	return &Server{
		cfg:       opts.Config,
		ident:     opts.Ident,
		onClip:    opts.OnClip,
		save:      opts.Save,
		log:       opts.Log,
		btAddress: opts.BTAddress,
		platform:  opts.Platform,
		peers:     make(map[string]*peer),
		sent:      make(map[string]string),
		seen:      newSeenSet(1024),
	}
}

// Serve accepts connections until ctx is cancelled.
func (s *Server) Serve(ctxDone <-chan struct{}) error {
	tlsCfg := tlsConfig(s.ident)
	ln, err := listenTLS(s.cfg.Port, tlsCfg)
	if err != nil {
		return err
	}
	s.ln = ln

	go func() {
		<-ctxDone
		ln.Close()
		s.closeAll()
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-ctxDone:
				return nil
			default:
			}
			if ne, ok := err.(net.Error); ok && ne.Temporary() {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			return err
		}
		go s.handle(conn, "lan")
	}
}

// Broadcast sends a clip to every connected device. When id/origin are empty
// the clip is treated as local; forwarded clips keep the originating id and
// origin so the same clip is not applied or relayed twice.
func (s *Server) Broadcast(c clip.Clip, exclude, id, origin string) string {
	if s.cfg.Paused {
		return ""
	}
	if id == "" {
		id = proto.NewID()
	}
	if origin == "" {
		origin = s.cfg.DeviceID
	}
	m := proto.Message{
		T:      "clip",
		ID:     id,
		Origin: origin,
		Kind:   string(c.Kind),
		Text:   c.Text,
		MIME:   c.MIME,
	}
	if c.Kind == clip.KindImage {
		m.Data = base64.StdEncoding.EncodeToString(c.Data)
		m.Size = len(c.Data)
	}
	s.setLast(c, m.ID, m.Origin)
	s.seen.add(m.ID)
	s.fanout(m, exclude, "")
	return id
}

func (s *Server) fanout(m proto.Message, exclude, excludeOrigin string) {
	b, err := proto.Encode(m)
	if err != nil {
		s.log.Printf("encode clip: %v", err)
		return
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for id, p := range s.peers {
		if id == exclude || id == excludeOrigin {
			continue
		}
		if p.enqueue(b) {
			s.sentMu.Lock()
			s.sent[id] = m.ID
			s.sentMu.Unlock()
		}
	}
}

// Accept hands an externally accepted connection (Bluetooth) to the server.
func (s *Server) Accept(conn net.Conn, transport string) {
	s.handle(conn, transport)
}

func (s *Server) handle(conn net.Conn, transport string) {
	defer func() {
		if r := recover(); r != nil {
			s.log.Printf("panic handling connection: %v", r)
			conn.Close()
		}
	}()

	conn.SetDeadline(time.Now().Add(20 * time.Second))
	first, err := proto.ReadMessage(conn)
	if err != nil {
		conn.Close()
		return
	}

	var p *peer
	switch first.T {
	case "pair":
		p = s.handlePair(conn, first, transport)
	case "hello":
		p = s.handleHello(conn, first, transport)
	default:
		conn.Close()
		return
	}
	if p == nil {
		conn.Close()
		return
	}
	conn.SetDeadline(time.Time{})
	raw := conn
	if tc, ok := conn.(*tls.Conn); ok {
		raw = tc.NetConn()
	}
	if tcp, ok := raw.(*net.TCPConn); ok {
		_ = tcp.SetKeepAlive(true)
		_ = tcp.SetKeepAlivePeriod(15 * time.Second)
	}
	s.register(p)
	p.run(s)
}

func (s *Server) handlePair(conn net.Conn, m proto.Message, transport string) *peer {
	if m.Proto != proto.Version {
		reply(conn, proto.Message{T: "error", Error: "unsupported protocol version"})
		return nil
	}
	if m.DeviceID == "" || len(m.DeviceID) > 64 || len(m.Name) > 64 {
		reply(conn, proto.Message{T: "error", Error: "identità non valida"})
		return nil
	}
	nonceRaw, err := base64.StdEncoding.DecodeString(m.Nonce)
	if err != nil || len(nonceRaw) < 16 {
		reply(conn, proto.Message{T: "error", Error: "nonce non valido"})
		return nil
	}

	// The pairing code never travels on the wire: the client proves knowledge
	// of it with an HMAC and encrypts the shared secret with a key derived
	// from it.
	code, ok := s.takePairCode(m.DeviceID, m.Nonce, m.Proof)
	if !ok {
		reply(conn, proto.Message{T: "error", Error: "codice di accoppiamento non valido o scaduto"})
		return nil
	}
	key := proto.PairKey(code, nonceRaw)
	secret, err := proto.Decrypt(key, m.SecretEnc, nonceRaw)
	if err != nil || len(secret) != 32 {
		reply(conn, proto.Message{T: "error", Error: "segreto non valido"})
		return nil
	}
	secretB64 := base64.StdEncoding.EncodeToString(secret)

	s.cfg.UpsertPeer(config.Peer{
		ID:       m.DeviceID,
		Name:     m.Name,
		Platform: m.Platform,
		Secret:   secretB64,
		LastAddr: conn.RemoteAddr().String(),
		AddedAt:  time.Now(),
	})
	if s.save != nil {
		if err := s.save(); err != nil {
			s.log.Printf("save config: %v", err)
		}
	}

	nonce2 := proto.NewNonce()
	if err := reply(conn, proto.Message{
		T:           "paired",
		Proto:       proto.Version,
		OK:          true,
		ServerID:    s.cfg.DeviceID,
		ServerName:  s.cfg.Name,
		Fingerprint: s.ident.Fingerprint,
		BTAddress:   s.btAddress,
		Platform:    s.platform,
		Nonce:       nonce2,
		Proof:       proto.PairProof(code, "server", m.DeviceID, nonce2),
	}); err != nil {
		return nil
	}
	s.log.Printf("paired new device %q (%s) from %s", m.Name, m.DeviceID, conn.RemoteAddr())
	return newPeer(m.DeviceID, m.Name, transport, conn)
}

func (s *Server) handleHello(conn net.Conn, m proto.Message, transport string) *peer {
	if m.Proto != proto.Version {
		reply(conn, proto.Message{T: "error", Error: "unsupported protocol version"})
		return nil
	}
	cp, ok := s.cfg.PeerByID(m.DeviceID)
	if !ok {
		reply(conn, proto.Message{T: "error", Error: "dispositivo non accoppiato"})
		return nil
	}
	secret, err := base64.StdEncoding.DecodeString(cp.Secret)
	if err != nil || len(secret) != 32 {
		reply(conn, proto.Message{T: "error", Error: "segreto corrotto"})
		return nil
	}
	if !proto.VerifyProof(secret, "hello", m.DeviceID, m.Nonce, m.Proof) {
		reply(conn, proto.Message{T: "error", Error: "autenticazione fallita"})
		return nil
	}
	nonce2 := proto.NewNonce()
	if err := reply(conn, proto.Message{
		T:          "welcome",
		Proto:      proto.Version,
		ServerID:   s.cfg.DeviceID,
		ServerName: s.cfg.Name,
		BTAddress:  s.btAddress,
		Nonce:      nonce2,
		Proof:      proto.Proof(secret, "welcome", m.DeviceID, nonce2),
	}); err != nil {
		return nil
	}
	if s.cfg.SetPeerPlatform(cp.ID, m.Platform) && s.save != nil {
		if err := s.save(); err != nil {
			s.log.Printf("save config: %v", err)
		}
	}
	s.cfg.TouchPeer(cp.ID, conn.RemoteAddr().String())
	return newPeer(cp.ID, cp.Name, transport, conn)
}

func (s *Server) register(p *peer) {
	s.mu.Lock()
	old := s.peers[p.id]
	s.peers[p.id] = p
	s.mu.Unlock()
	if old != nil {
		old.close()
	}
	s.log.Printf("device online: %q (%s)", p.name, p.id)

	// Give the freshly connected device the latest known clip.
	s.lastMu.RLock()
	c, id, origin := s.lastClip, s.lastID, s.lastOrigin
	s.lastMu.RUnlock()
	if c != nil {
		s.sentMu.Lock()
		already := s.sent[p.id] == id
		s.sentMu.Unlock()
		if !already {
			m := proto.Message{T: "clip", ID: id, Origin: origin, Kind: string(c.Kind), Text: c.Text, MIME: c.MIME}
			if c.Kind == clip.KindImage {
				m.Data = base64.StdEncoding.EncodeToString(c.Data)
				m.Size = len(c.Data)
			}
			if b, err := proto.Encode(m); err == nil && p.enqueue(b) {
				s.sentMu.Lock()
				s.sent[p.id] = id
				s.sentMu.Unlock()
			}
		}
	}
}

func (s *Server) unregister(id string, p *peer) {
	s.mu.Lock()
	if s.peers[id] == p {
		delete(s.peers, id)
		s.mu.Unlock()
		s.log.Printf("device offline: %q (%s)", p.name, id)
		return
	}
	s.mu.Unlock()
}

func (s *Server) dispatch(p *peer, m proto.Message) bool {
	switch m.T {
	case "clip":
		c, ok := decodeClip(m, s.cfg.MaxImageMB<<20)
		if !ok {
			s.log.Printf("invalid clip from %s", p.id)
			return true
		}
		if m.ID == "" {
			m.ID = proto.NewID()
		}
		if s.seen.has(m.ID) {
			return true
		}
		s.seen.add(m.ID)
		if m.Origin == "" {
			m.Origin = p.id
		}
		s.setLast(c, m.ID, m.Origin)
		// The origin already has this clip: do not replay it on reconnect.
		s.sentMu.Lock()
		s.sent[m.Origin] = m.ID
		s.sentMu.Unlock()
		if !s.cfg.Paused && s.onClip != nil {
			s.onClip(c, m.Origin, m.ID)
		}
		s.fanout(m, p.id, m.Origin)
		return true
	case "ping":
		if b, err := proto.Encode(proto.Message{T: "pong"}); err == nil {
			p.enqueue(b)
		}
	case "ack", "pong":
		// nothing to do
	}
	return true
}

func (s *Server) setLast(c clip.Clip, id, origin string) {
	s.lastMu.Lock()
	cc := c
	s.lastClip = &cc
	s.lastID = id
	s.lastOrigin = origin
	s.lastMu.Unlock()
}

// StartPairing opens a pairing window and returns the one time code.
func (s *Server) StartPairing(d time.Duration) (string, time.Time) {
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	s.pairCode = proto.NewPairCode()
	s.pairUntil = time.Now().Add(d)
	s.pairTries = 0
	return s.pairCode, s.pairUntil
}

// takePairCode verifies a pairing proof and, on success, returns the code and
// closes the pairing window. The code itself is never sent by the client.
func (s *Server) takePairCode(deviceID, nonce, proof string) (string, bool) {
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	if s.pairCode == "" || time.Now().After(s.pairUntil) || s.pairTries >= 5 {
		s.log.Printf("pairing: nessuna finestra attiva (device=%q, scaduta=%v, tentativi=%d)",
			deviceID, time.Now().After(s.pairUntil), s.pairTries)
		return "", false
	}
	s.pairTries++
	if !proto.VerifyProof([]byte(s.pairCode), "client", deviceID, nonce, proof) {
		s.log.Printf("pairing: proof non valida (device=%q, tentativo %d/5)", deviceID, s.pairTries)
		return "", false
	}
	code := s.pairCode
	s.pairCode = ""
	s.pairUntil = time.Time{}
	return code, true
}

// Disconnect closes the connection of a peer, if it is connected.
func (s *Server) Disconnect(id string) {
	s.mu.RLock()
	p := s.peers[id]
	s.mu.RUnlock()
	if p != nil {
		p.close()
	}
}

// OnlinePeers returns a map of connected peer ids to their transport
// ("lan" or "bt").
func (s *Server) OnlinePeers() map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]string, len(s.peers))
	for id, p := range s.peers {
		out[id] = p.transport
	}
	return out
}

// Close stops the server.
func (s *Server) Close() {
	if s.ln != nil {
		s.ln.Close()
	}
	s.closeAll()
}

func (s *Server) closeAll() {
	s.mu.Lock()
	peers := s.peers
	s.peers = make(map[string]*peer)
	s.mu.Unlock()
	for _, p := range peers {
		p.close()
	}
}

func reply(conn net.Conn, m proto.Message) error {
	b, err := proto.Encode(m)
	if err != nil {
		return err
	}
	return proto.WriteFrame(conn, b)
}

func decodeClip(m proto.Message, maxImage int) (clip.Clip, bool) {
	switch clip.Kind(m.Kind) {
	case clip.KindText:
		c := clip.Clip{Kind: clip.KindText, Text: m.Text}
		return c, c.Validate(maxImage) == nil
	case clip.KindImage:
		data, err := base64.StdEncoding.DecodeString(m.Data)
		if err != nil {
			return clip.Clip{}, false
		}
		c := clip.Clip{Kind: clip.KindImage, MIME: m.MIME, Data: data}
		return c, c.Validate(maxImage) == nil
	}
	return clip.Clip{}, false
}
