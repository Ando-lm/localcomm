// Command localcomm-tray shows a StatusNotifierItem (tray icon) with the sync
// state: gray when no device is connected, green over Wi-Fi/LAN, blue over
// Bluetooth, gray with a red cross when the service is not running.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"localcomm/internal/config"
	"localcomm/internal/control"
	"localcomm/internal/tray"
)

type app struct {
	tray   *tray.Tray
	socket string
	log    *log.Logger

	mu        sync.Mutex
	status    control.Status
	serviceUp bool
	paused    bool
	signature string
	hinted    bool

	quit     chan struct{}
	quitOnce sync.Once
}

func main() {
	socket := flag.String("socket", config.ControlSocket(), "percorso del control socket")
	interval := flag.Duration("interval", 2*time.Second, "intervallo di aggiornamento")
	flag.Parse()

	logger := log.New(os.Stderr, "localcomm-tray ", log.LstdFlags|log.Lmsgprefix)

	t, err := tray.New(logger)
	if err != nil {
		logger.Fatalf("tray: %v", err)
	}
	defer t.Close()

	a := &app{tray: t, socket: *socket, log: logger, quit: make(chan struct{})}
	t.OnActivate = a.openPanel

	if err := t.Export(); err != nil {
		logger.Fatalf("export: %v", err)
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	go t.WaitForWatcher(ctx)
	go t.WatchWatcher(ctx)

	a.refresh()
	ticker := time.NewTicker(*interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-a.quit:
			return
		case <-ticker.C:
			a.refresh()
		}
	}
}

func (a *app) refresh() {
	resp, err := control.Do(a.socket, control.Request{Cmd: "status"})
	if err != nil {
		a.update(false, control.Status{}, err)
		return
	}
	var st control.Status
	if err := json.Unmarshal(resp.Data, &st); err != nil {
		a.update(false, control.Status{}, err)
		return
	}
	a.update(true, st, nil)
}

func (a *app) update(serviceUp bool, st control.Status, _ error) {
	state, subtitle := "gray", "Nessun dispositivo collegato"
	switch {
	case !serviceUp:
		state, subtitle = "error", "Servizio non attivo"
	case st.Paused:
		state, subtitle = "gray", "In pausa"
	default:
		transport, name := "", ""
		for _, peer := range st.Peers {
			if !peer.Online {
				continue
			}
			name = peer.Name
			if peer.Transport == "bt" {
				transport = "bt"
				break
			}
			transport = "lan"
		}
		switch transport {
		case "bt":
			state, subtitle = "blue", "Bluetooth · "+name
		case "lan":
			state, subtitle = "green", "Wi-Fi · "+name
		}
	}

	signature := fmt.Sprintf("%s|%v|%v|%s", state, serviceUp, st.Paused, subtitle)
	a.mu.Lock()
	changed := signature != a.signature
	a.signature = signature
	a.status = st
	a.serviceUp = serviceUp
	a.paused = st.Paused
	a.mu.Unlock()

	if !changed {
		return
	}
	a.tray.SetState(state, "Localcomm", subtitle)
	a.log.Printf("stato: %s (%s)", state, subtitle)
	a.rebuildMenu()
	if serviceUp && len(st.Peers) == 0 && len(st.PCPeers) == 0 {
		a.maybeHintFirstRun()
	}
}

func (a *app) maybeHintFirstRun() {
	if a.hinted {
		return
	}
	a.hinted = true
	marker := filepath.Join(config.ConfigDir(), "first-run-notified")
	if _, err := os.Stat(marker); err == nil {
		return
	}
	_ = os.MkdirAll(config.ConfigDir(), 0o700)
	_ = os.WriteFile(marker, []byte(time.Now().Format(time.RFC3339)), 0o600)
	a.notify("Localcomm è pronto", "Clicca sull'icona nel tray → Accoppia dispositivo")
}

func (a *app) rebuildMenu() {
	a.mu.Lock()
	up, paused, st := a.serviceUp, a.paused, a.status
	a.mu.Unlock()

	statusLabel := "Stato: servizio non attivo"
	if up {
		statusLabel = "Stato: " + statusSummary(st)
		if paused {
			statusLabel = "Stato: in pausa"
		}
	}

	pauseLabel := "Metti in pausa"
	if paused {
		pauseLabel = "Riprendi la sincronizzazione"
	}

	serviceLabel := "Avvia servizio"
	if up {
		serviceLabel = "Riavvia servizio"
	}

	items := []*tray.MenuItem{
		{ID: 1, Label: statusLabel, Enabled: false, Visible: true},
		{ID: 2, Label: "Accoppia dispositivo…", Enabled: up, Visible: true, OnClick: a.pair},
		{ID: 7, Label: "Associa via Bluetooth…", Enabled: up, Visible: true, OnClick: a.btPair},
		{ID: 3, Label: pauseLabel, Enabled: up, Visible: true, OnClick: a.togglePause},
		{ID: 4, Label: serviceLabel, Enabled: true, Visible: true, OnClick: a.controlService},
		{ID: 5, Separator: true, Visible: true},
	}
	for index, peer := range st.Peers {
		peerID := peer.ID
		peerName := peer.Name
		items = append(items, &tray.MenuItem{
			ID:      int32(100 + index),
			Label:   "Dimentica " + peerName,
			Enabled: true,
			Visible: true,
			OnClick: func() { a.forget(peerID, peerName) },
		})
	}
	items = append(items, &tray.MenuItem{
		ID: 6, Label: "Esci", Enabled: true, Visible: true, OnClick: a.quitTray,
	})
	a.tray.SetMenu(items)
}

func (a *app) forget(id, name string) {
	if _, err := control.Do(a.socket, control.Request{Cmd: "forget", ID: id}); err != nil {
		a.notify("Errore", err.Error())
		return
	}
	a.notify("Dispositivo rimosso", name)
	a.refresh()
}

func (a *app) pair() {
	resp, err := control.Do(a.socket, control.Request{Cmd: "pair", Minutes: 5})
	if err != nil {
		a.notify("Accoppiamento non disponibile", err.Error())
		return
	}
	a.notify("Codice: "+resp.Code, "Valido fino alle "+resp.Until+" · sul tablet: Accoppia un computer")
}

func (a *app) btPair() {
	if _, err := control.Do(a.socket, control.Request{Cmd: "bt-pair", Minutes: 5}); err != nil {
		a.notify("Bluetooth non disponibile", err.Error())
		return
	}
	a.notify("Bluetooth attivo per 5 minuti", "Sul tablet: Impostazioni → Bluetooth → Abbina CachyOS-QB8")
}

func (a *app) togglePause() {
	a.mu.Lock()
	paused := a.paused
	a.mu.Unlock()

	want := !paused
	if _, err := control.Do(a.socket, control.Request{Cmd: "pause", Paused: &want}); err != nil {
		a.notify("Errore", err.Error())
		return
	}
	a.refresh()
}

func (a *app) controlService() {
	a.mu.Lock()
	up := a.serviceUp
	a.mu.Unlock()

	action := "start"
	if up {
		action = "restart"
	}
	if err := exec.Command("systemctl", "--user", action, "localcomm").Run(); err != nil {
		a.notify("Servizio", "systemctl non disponibile: "+err.Error())
		return
	}
	go func() {
		time.Sleep(1500 * time.Millisecond)
		a.refresh()
	}()
}

func (a *app) quitTray() {
	a.quitOnce.Do(func() { close(a.quit) })
}

func (a *app) showStatus() {
	a.mu.Lock()
	up, paused, st := a.serviceUp, a.paused, a.status
	a.mu.Unlock()

	switch {
	case !up:
		a.notify("Localcomm", "Servizio non attivo")
	case paused:
		a.notify("Localcomm", "Sincronizzazione in pausa")
	default:
		a.notify("Localcomm", statusSummary(st))
	}
}

func (a *app) openPanel() {
	data, err := os.ReadFile(filepath.Join(config.RuntimeDir(), "panel.url"))
	if err != nil {
		a.showStatus()
		return
	}
	url := strings.TrimSpace(string(data))
	if err := exec.Command("xdg-open", url).Start(); err != nil {
		a.notify("Pannello Localcomm", url)
	}
}

func (a *app) notify(title, body string) {
	cmd := exec.Command("notify-send", "-a", "Localcomm", "-t", "6000", title, body)
	_ = cmd.Run()
}

func statusSummary(st control.Status) string {
	var names []string
	for _, peer := range st.Peers {
		if peer.Online {
			label := peer.Name
			if peer.Transport == "bt" {
				label += " (Bluetooth)"
			}
			names = append(names, label)
		}
	}
	if len(names) == 0 {
		return "nessun dispositivo collegato"
	}
	return "connesso a " + strings.Join(names, ", ")
}
