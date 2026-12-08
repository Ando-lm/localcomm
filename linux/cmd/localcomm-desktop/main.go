package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"

	"github.com/grandcat/zeroconf"

	"localcomm/internal/clip"
	"localcomm/internal/config"
	"localcomm/internal/control"
	"localcomm/internal/i18n"
	"localcomm/internal/identity"
	"localcomm/internal/lan"
	"localcomm/internal/pairqr"
	"localcomm/internal/panel"
	"localcomm/internal/peerlink"
	"localcomm/internal/proto"
	"localcomm/internal/server"
)

const version = "0.2.2"

func main() {
	cfgPath := flag.String("config", config.DefaultPath(), "percorso del file di configurazione")
	port := flag.Int("port", 0, "porta TCP (override)")
	flag.Parse()

	logger := log.New(os.Stderr, "localcomm ", log.LstdFlags)
	lang := i18n.Detect()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fatal(logger, "config: %v", err)
	}
	if err := os.MkdirAll(config.ConfigDir(), 0o700); err == nil {
		if f, ferr := os.OpenFile(filepath.Join(config.ConfigDir(), "desktop.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); ferr == nil {
			logger.SetOutput(io.MultiWriter(os.Stderr, f))
			defer f.Close()
		}
	}
	if *port > 0 {
		cfg.Port = *port
	}

	ident, err := identity.LoadOrCreate(filepath.Join(config.ConfigDir(), "identity"))
	if err != nil {
		fatal(logger, "identità TLS: %v", err)
	}

	btAddress, btServe, err := startDesktopBT(logger)
	if err != nil {
		logger.Printf("bluetooth: %v", err)
		btAddress, btServe = "", nil
	}

	provider, err := newClipboardProvider(cfg)
	if err != nil {
		fatal(logger, "clipboard: %v", err)
	}
	defer provider.Close()
	logger.Printf("clipboard: %s", provider.Name())

	recent := newRecentStore(10 * time.Second)
	seenClip := newRecentStore(30 * time.Minute)

	var srv *server.Server
	var peerMgr *peerlink.Manager

	applyRemote := func(c clip.Clip, origin, id string, forward bool) {
		recent.add(c.Hash())
		if cfg.IsPaused() {
			return
		}
		setCtx, setCancel := clip.SetTimeout(context.Background())
		defer setCancel()
		if err := provider.Set(setCtx, c); err != nil {
			logger.Printf("applica clip da %s: %v", origin, err)
			return
		}
		if forward {
			srv.Broadcast(c, "", id, origin)
		}
		logger.Printf("clip da %s applicato (%s, %d byte)", origin, c.Kind, c.Size())
	}

	peerMgr = peerlink.NewManager(cfg, cfg.DeviceID, cfg.Name, runtime.GOOS, func(c clip.Clip, origin, id string) {
		if seenClip.has(id) {
			return
		}
		seenClip.add(id)
		applyRemote(c, origin, id, true)
		peerMgr.SendClip(id, origin, c)
	}, logger)

	srv = server.New(server.Options{
		Config:    cfg,
		Ident:     ident,
		Save:      cfg.Save,
		Log:       logger,
		Platform:  runtime.GOOS,
		BTAddress: btAddress,
		OnClip: func(c clip.Clip, origin, id string) {
			seenClip.add(id)
			applyRemote(c, origin, id, false)
			peerMgr.SendClip(id, origin, c)
		},
	})

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	peerMgr.Start(ctx)

	// The Bluetooth server is started from the tray callback (once the
	// macOS run loop is active); see trayReady.

	if err := provider.Start(ctx, func(c clip.Clip) {
		if cfg.IsPaused() {
			return
		}
		h := c.Hash()
		if recent.has(h) {
			return
		}
		recent.add(h)
		id := proto.NewID()
		seenClip.add(id)
		logger.Printf("clip locale (%s, %d byte)", c.Kind, c.Size())
		srv.Broadcast(c, "", id, "")
		peerMgr.SendClip(id, "", c)
	}); err != nil {
		fatal(logger, "clipboard start: %v", err)
	}

	go func() {
		if err := srv.Serve(ctx.Done()); err != nil && ctx.Err() == nil {
			logger.Printf("server: %v", err)
			cancel()
		}
	}()

	txt := []string{
		"id=" + cfg.DeviceID,
		"name=" + cfg.Name,
		"fp=" + ident.Fingerprint,
		"os=" + runtime.GOOS,
		"bt=" + btAddress,
		"v=1",
	}
	mdns, err := zeroconf.Register("localcomm-"+cfg.DeviceID, "_localcomm._tcp", "local.", cfg.Port, txt, nil)
	if err != nil {
		logger.Printf("mDNS: %v", err)
	} else {
		logger.Printf("mDNS: _localcomm._tcp porta %d", cfg.Port)
		defer mdns.Shutdown()
	}

	discover := lan.StartBrowser(ctx, cfg.DeviceID, logger)

	panelURL := ""
	panelServer, panelErr := panel.Start(panel.Actions{
		Status: func() any { return buildStatus(cfg, ident, provider.Name(), srv, peerMgr.Online()) },
		Pair: func(minutes int) (string, time.Time, error) {
			code, until := srv.StartPairing(time.Duration(minutes) * time.Minute)
			return code, until, nil
		},
		Forget: func(id string) error {
			srv.Disconnect(id)
			if !cfg.RemovePeer(id) {
				return fmt.Errorf("dispositivo %s non trovato", id)
			}
			return cfg.Save()
		},
		Pause: func(paused bool) error {
			cfg.SetPaused(paused)
			return cfg.Save()
		},
		PeerAdd: func(addr, code string) (any, error) {
			return peerMgr.AddByPairing(addr, code)
		},
		PeerRemove: func(id string) error {
			if !peerMgr.Remove(id) {
				return fmt.Errorf("peer %s non trovato", id)
			}
			return cfg.Save()
		},
		Discover: func() any { return discover.Snapshot() },
		PairQR: func(code string) ([]byte, error) {
			return pairqr.PNG(pairqr.Payload{
				Name:        cfg.Name,
				Addrs:       lan.Addrs(cfg.Port),
				Fingerprint: ident.Fingerprint,
				Code:        code,
			})
		},
		Name:         cfg.Name,
		Version:      version,
		HasBluetooth: false,
	}, logger)
	if panelErr != nil {
		logger.Printf("pannello: %v", panelErr)
	} else {
		panelURL = panelServer.URL()
		_ = os.MkdirAll(config.RuntimeDir(), 0o700)
		_ = os.WriteFile(filepath.Join(config.RuntimeDir(), "panel.url"), []byte(panelURL+"\n"), 0o600)
		defer panelServer.Close()
		logger.Printf("pannello: %s", panelURL)
	}

	model := &trayModel{
		cfg:      cfg,
		srv:      srv,
		peerMgr:  peerMgr,
		lang:     lang,
		panelURL: panelURL,
		logger:   logger,
		openPanel: func() {
			if panelURL != "" {
				openURL(panelURL)
			}
		},
		togglePause: func() {
			cfg.SetPaused(!cfg.IsPaused())
			_ = cfg.Save()
		},
		quit: cancel,
	}
	if btServe != nil {
		model.startBT = func() {
			btServe(ctx, func(conn net.Conn) { srv.Accept(conn, "bt") })
		}
	}

	runTray(ctx, model)

	srv.Close()
	logger.Printf("arresto")
}

func buildStatus(cfg *config.Config, ident *identity.Identity, backend string, srv *server.Server, pcOnline map[string]bool) control.Status {
	online := srv.OnlinePeers()
	st := control.Status{
		DeviceID:    cfg.DeviceID,
		Name:        cfg.Name,
		Backend:     backend,
		Port:        cfg.Port,
		Fingerprint: ident.Fingerprint,
		Paused:      cfg.IsPaused(),
	}
	for _, p := range cfg.Snapshot() {
		transport, isOnline := online[p.ID]
		st.Peers = append(st.Peers, control.StatusPeer{
			ID:        p.ID,
			Name:      p.Name,
			Platform:  p.Platform,
			Online:    isOnline,
			Transport: transport,
			LastAddr:  p.LastAddr,
		})
	}
	for _, p := range cfg.SnapshotPCPeers() {
		isOnline := pcOnline[p.ID]
		st.PCPeers = append(st.PCPeers, control.PCPeerStatus{
			ID:     p.ID,
			Name:   p.Name,
			Addr:   p.Addr,
			Online: isOnline,
		})
	}
	return st
}

type trayModel struct {
	cfg         *config.Config
	srv         *server.Server
	peerMgr     *peerlink.Manager
	lang        i18n.Lang
	panelURL    string
	logger      *log.Logger
	openPanel   func()
	togglePause func()
	quit        func()
	startBT     func()
}

func (m *trayModel) state() (state, label string, paused bool) {
	tr := m.lang.Tr
	if m.cfg.IsPaused() {
		return "gray", tr("tray.paused"), true
	}
	online := m.srv.OnlinePeers()
	name := ""
	for _, p := range m.cfg.Snapshot() {
		if _, ok := online[p.ID]; ok {
			name = p.Name
			break
		}
	}
	if name == "" && m.peerMgr != nil {
		pcOnline := m.peerMgr.Online()
		for _, p := range m.cfg.SnapshotPCPeers() {
			if pcOnline[p.ID] {
				name = p.Name
				break
			}
		}
	}
	if name == "" {
		return "gray", tr("tray.none"), false
	}
	return "green", tr("tray.connected") + name, false
}

func fatal(logger *log.Logger, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	logger.Print(msg)
	notifyError("Localcomm", msg)
	os.Exit(1)
}

type recentStore struct {
	mu  sync.Mutex
	ttl time.Duration
	m   map[string]time.Time
}

func newRecentStore(ttl time.Duration) *recentStore {
	return &recentStore{ttl: ttl, m: make(map[string]time.Time)}
}

func (r *recentStore) add(h string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.m[h] = time.Now()
	r.pruneLocked()
}

func (r *recentStore) has(h string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked()
	_, ok := r.m[h]
	return ok
}

func (r *recentStore) pruneLocked() {
	cut := time.Now().Add(-r.ttl)
	for k, t := range r.m {
		if t.Before(cut) {
			delete(r.m, k)
		}
	}
}
