// Command localcommd is the Localcomm Linux daemon: it mirrors the system
// clipboard to paired Android devices over an encrypted local connection.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/grandcat/zeroconf"

	"localcomm/internal/bt"
	"localcomm/internal/clip"
	"localcomm/internal/config"
	"localcomm/internal/control"
	"localcomm/internal/identity"
	"localcomm/internal/lan"
	"localcomm/internal/pairqr"
	"localcomm/internal/panel"
	"localcomm/internal/peerlink"
	"localcomm/internal/proto"
	"localcomm/internal/server"
)

func main() {
	log.SetFlags(log.LstdFlags)

	cfgPath := flag.String("config", config.DefaultPath(), "percorso del file di configurazione")
	debug := flag.Bool("debug", false, "log dettagliati")
	flag.Usage = usage
	flag.Parse()

	cmd := "run"
	if flag.NArg() > 0 {
		cmd = flag.Arg(0)
	}

	var err error
	switch cmd {
	case "run":
		err = runDaemon(*cfgPath, *debug)
	case "pair":
		minutes := 2
		if flag.NArg() > 1 {
			fmt.Sscanf(flag.Arg(1), "%d", &minutes)
		}
		err = cmdPair(minutes)
	case "status":
		err = cmdStatus()
	case "pause":
		err = cmdPause(true)
	case "resume":
		err = cmdPause(false)
	case "forget":
		if flag.NArg() < 2 {
			err = fmt.Errorf("specifica l'id del dispositivo (vedi `localcommd status`)")
			break
		}
		err = cmdForget(flag.Arg(1))
	case "bt-pair":
		minutes := 5
		if flag.NArg() > 1 {
			fmt.Sscanf(flag.Arg(1), "%d", &minutes)
		}
		err = cmdBTPair(minutes)
	case "panel":
		err = cmdPanel()
	case "peer-add":
		if flag.NArg() < 3 {
			err = fmt.Errorf("uso: localcommd peer-add <ip:porta> <codice>")
			break
		}
		err = cmdPeerAdd(flag.Arg(1), flag.Arg(2))
	case "peer-remove":
		if flag.NArg() < 2 {
			err = fmt.Errorf("uso: localcommd peer-remove <id>")
			break
		}
		err = cmdPeerRemove(flag.Arg(1))
	case "version":
		fmt.Println("localcommd", version)
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "errore:", err)
		os.Exit(1)
	}
}

const version = "0.2.1"

func usage() {
	fmt.Fprintf(os.Stderr, `localcommd - sincronizza gli appunti tra Linux e Android

Uso:
  localcommd [--config FILE] [--debug] run     avvia il demone (default)
  localcommd pair [minuti]                     apre una finestra di accoppiamento
  localcommd status                            mostra stato e dispositivi
  localcommd pause | resume                    sospende o riattiva la sincronizzazione
  localcommd forget ID                         rimuove un dispositivo accoppiato
  localcommd bt-pair [minuti]                  rende il PC visibile via Bluetooth
  localcommd panel                             apre il pannello di controllo
  localcommd peer-add IP:PORTA CODICE          associa un altro PC (PC↔PC)
  localcommd peer-remove ID                    rimuove un PC associato
  localcommd version

Variabili d'ambiente lette dal demone:
  XDG_CONFIG_HOME, XDG_RUNTIME_DIR
`)
}

// ---------------------------------------------------------------------------
// daemon
// ---------------------------------------------------------------------------

func runDaemon(cfgPath string, debug bool) error {
	logger := log.New(os.Stderr, "localcommd ", log.LstdFlags)
	if debug {
		logger.SetPrefix("localcommd[debug] ")
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}

	ident, err := identity.LoadOrCreate(filepath.Join(config.ConfigDir(), "identity"))
	if err != nil {
		return fmt.Errorf("identità TLS: %w", err)
	}

	btAddress := ""
	if os.Getenv("LOCALCOMM_NO_BT") != "" {
		logger.Printf("bluetooth: disattivato (LOCALCOMM_NO_BT)")
	} else if addr, err := bt.AdapterAddress(); err != nil {
		logger.Printf("bluetooth non disponibile: %v", err)
	} else {
		btAddress = addr
		logger.Printf("bluetooth: adattatore %s", btAddress)
	}

	res, err := clip.New(clip.Config{
		Backend:    cfg.Clipboard,
		PollEvery:  time.Duration(cfg.PollMS) * time.Millisecond,
		SyncImages: cfg.SyncImages,
		MaxImage:   cfg.MaxImageMB << 20,
	})
	if err != nil {
		return err
	}
	defer res.Provider.Close()
	logger.Printf("clipboard: backend %s (%s)", res.Backend, res.Reason)

	recent := newRecentStore(10 * time.Second)
	// Clip ids already applied or relayed, so a mesh of desktops does not
	// apply and forward the same clip more than once.
	seenClip := newRecentStore(30 * time.Minute)

	var srv *server.Server
	var peerMgr *peerlink.Manager

	applyRemote := func(c clip.Clip, origin, id string, forward bool) {
		recent.add(c.Hash())
		if cfg.IsPaused() {
			return
		}
		ctx, cancel := clip.SetTimeout(context.Background())
		defer cancel()
		if err := res.Provider.Set(ctx, c); err != nil {
			logger.Printf("applica clip da %s: %v", origin, err)
			return
		}
		if forward {
			srv.Broadcast(c, "", id, origin)
		}
		logger.Printf("clip da %s applicato (%s, %d byte)", origin, c.Kind, c.Size())
	}

	peerMgr = peerlink.NewManager(cfg, cfg.DeviceID, cfg.Name, "linux", func(c clip.Clip, origin, id string) {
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
		BTAddress: btAddress,
		Platform:  "linux",
		OnClip: func(c clip.Clip, origin, id string) {
			seenClip.add(id)
			applyRemote(c, origin, id, false)
			peerMgr.SendClip(id, origin, c)
		},
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	peerMgr.Start(ctx)

	// Stop the provider when the context is cancelled.
	go func() {
		<-ctx.Done()
		res.Provider.Close()
	}()

	if err := res.Provider.Start(ctx, func(c clip.Clip) {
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
		return err
	}

	go func() {
		if err := srv.Serve(ctx.Done()); err != nil && ctx.Err() == nil {
			logger.Printf("server: %v", err)
			stop()
		}
	}()

	if btAddress != "" {
		profile, err := bt.Start(ctx, func(conn net.Conn) {
			srv.Accept(conn, "bt")
		}, logger)
		if err != nil {
			logger.Printf("bluetooth: %v", err)
		} else {
			defer profile.Close()
		}
	}

	txt := []string{
		"id=" + cfg.DeviceID,
		"name=" + cfg.Name,
		"fp=" + ident.Fingerprint,
		"os=linux",
		"bt=" + btAddress,
		"v=1",
	}
	mdns, err := zeroconf.Register("localcomm-"+cfg.DeviceID, "_localcomm._tcp", "local.", cfg.Port, txt, nil)
	if err != nil {
		logger.Printf("mDNS non disponibile: %v", err)
	} else {
		logger.Printf("mDNS: _localcomm._tcp su porta %d", cfg.Port)
		defer mdns.Shutdown()
	}

	ctl := control.Handler{
		Pair: func(minutes int) (string, time.Time, error) {
			code, until := srv.StartPairing(time.Duration(minutes) * time.Minute)
			return code, until, nil
		},
		Status: func() any {
			return buildStatus(cfg, ident, res.Backend, srv, peerMgr.Online())
		},
		Pause: func(paused bool) error {
			cfg.SetPaused(paused)
			return cfg.Save()
		},
		Forget: func(id string) error {
			srv.Disconnect(id)
			if !cfg.RemovePeer(id) {
				return fmt.Errorf("dispositivo %s non trovato", id)
			}
			return cfg.Save()
		},
		BTPair: func(minutes int) error {
			return bt.MakeDiscoverable(minutes)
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
	}
	go func() {
		if err := control.Listen(ctx, controlSocketPath(), ctl, logger); err != nil && ctx.Err() == nil {
			logger.Printf("control socket: %v", err)
		}
	}()

	discover := lan.StartBrowser(ctx, cfg.DeviceID, logger)

	_ = os.MkdirAll(config.RuntimeDir(), 0o700)
	panelServer, panelErr := panel.Start(panel.Actions{
		Status: func() any { return buildStatus(cfg, ident, res.Backend, srv, peerMgr.Online()) },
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
		BTPair: func(minutes int) error { return bt.MakeDiscoverable(minutes) },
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
				Bluetooth:   btAddress,
			})
		},
		Name:         cfg.Name,
		Version:      version,
		HasBluetooth: true,
		HasService:   true,
	}, logger)
	if panelErr != nil {
		logger.Printf("pannello: %v", panelErr)
	} else {
		panelURLPath := filepath.Join(config.RuntimeDir(), "panel.url")
		_ = os.WriteFile(panelURLPath, []byte(panelServer.URL()+"\n"), 0o600)
		defer os.Remove(panelURLPath)
		defer panelServer.Close()
		logger.Printf("pannello: %s", panelServer.URL())
	}

	logger.Printf("pronto: %s (%s), porta %d", cfg.Name, cfg.DeviceID, cfg.Port)
	logger.Printf("accoppiamento: localcommd pair")

	<-ctx.Done()
	logger.Printf("arresto")
	srv.Close()
	return nil
}

// ---------------------------------------------------------------------------
// CLI commands
// ---------------------------------------------------------------------------

func cmdPair(minutes int) error {
	resp, err := control.Do(controlSocketPath(), control.Request{Cmd: "pair", Minutes: minutes})
	if err != nil {
		return err
	}
	fmt.Printf("\n  Codice di accoppiamento:  %s\n", resp.Code)
	fmt.Printf("  Valido fino alle:         %s\n\n", resp.Until)
	fmt.Println("  Sul tablet: Localcomm -> Accoppia -> scegli questo computer -> inserisci il codice.")
	fmt.Println()
	return nil
}

func cmdStatus() error {
	resp, err := control.Do(controlSocketPath(), control.Request{Cmd: "status"})
	if err != nil {
		return err
	}
	var st statusData
	if err := json.Unmarshal(resp.Data, &st); err != nil {
		return err
	}
	fmt.Printf("Localcomm: %s (%s)\n", st.Name, st.DeviceID)
	fmt.Printf("  clipboard:    %s\n", st.Backend)
	fmt.Printf("  porta:        %d\n", st.Port)
	fmt.Printf("  fingerprint:  %s\n", st.Fingerprint)
	state := "attivo"
	if st.Paused {
		state = "in pausa"
	}
	fmt.Printf("  sync:         %s\n", state)
	if len(st.Peers) == 0 {
		fmt.Println("  dispositivi:  nessuno accoppiato")
	} else {
		fmt.Println("  dispositivi:")
		for _, p := range st.Peers {
			state := "offline"
			if p.Online {
				switch p.Transport {
				case "bt":
					state = "online · Bluetooth"
				case "lan":
					state = "online · Wi-Fi"
				default:
					state = "online"
				}
			}
			fmt.Printf("    - %s (%s) %s\n", p.Name, p.ID, state)
		}
	}
	if len(st.PCPeers) > 0 {
		fmt.Println("  PC:")
		for _, p := range st.PCPeers {
			state := "offline"
			if p.Online {
				state = "online"
			}
			fmt.Printf("    - %s (%s) %s · %s\n", p.Name, p.ID, state, p.Addr)
		}
	}
	return nil
}

func cmdPause(paused bool) error {
	_, err := control.Do(controlSocketPath(), control.Request{Cmd: "pause", Paused: &paused})
	if err != nil {
		return err
	}
	if paused {
		fmt.Println("sincronizzazione sospesa")
	} else {
		fmt.Println("sincronizzazione attiva")
	}
	return nil
}

func cmdForget(id string) error {
	_, err := control.Do(controlSocketPath(), control.Request{Cmd: "forget", ID: id})
	if err != nil {
		return err
	}
	fmt.Printf("dispositivo %s rimosso\n", id)
	return nil
}

func cmdBTPair(minutes int) error {
	_, err := control.Do(controlSocketPath(), control.Request{Cmd: "bt-pair", Minutes: minutes})
	if err != nil {
		return err
	}
	fmt.Printf("Bluetooth visibile per %d minuti.\n", minutes)
	fmt.Println("Sul tablet: Impostazioni -> Bluetooth -> Abbina nuovo dispositivo -> CachyOS-QB8.")
	return nil
}

func cmdPanel() error {
	path := filepath.Join(config.RuntimeDir(), "panel.url")
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("pannello non disponibile: %w", err)
	}
	url := strings.TrimSpace(string(data))
	fmt.Println(url)
	if err := exec.Command("xdg-open", url).Start(); err != nil {
		fmt.Fprintf(os.Stderr, "apri manualmente: %v\n", err)
	}
	return nil
}

func cmdPeerAdd(addr, code string) error {
	resp, err := control.Do(controlSocketPath(), control.Request{Cmd: "peer-add", Addr: addr, Code: code})
	if err != nil {
		return err
	}
	fmt.Printf("PC associato: %s\n", strings.TrimSpace(string(resp.Data)))
	return nil
}

func cmdPeerRemove(id string) error {
	if _, err := control.Do(controlSocketPath(), control.Request{Cmd: "peer-remove", ID: id}); err != nil {
		return err
	}
	fmt.Printf("PC %s rimosso\n", id)
	return nil
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

type statusData = control.Status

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
		st.PCPeers = append(st.PCPeers, control.PCPeerStatus{
			ID:     p.ID,
			Name:   p.Name,
			Addr:   p.Addr,
			Online: pcOnline[p.ID],
		})
	}
	return st
}

func configDirJoin(elem ...string) string {
	return filepath.Join(append([]string{config.ConfigDir()}, elem...)...)
}

func controlSocketPath() string { return config.ControlSocket() }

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
