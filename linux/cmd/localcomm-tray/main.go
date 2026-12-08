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
	"localcomm/internal/i18n"
	"localcomm/internal/tray"
)

type app struct {
	tray   *tray.Tray
	socket string
	log    *log.Logger
	lang   i18n.Lang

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

	a := &app{tray: t, socket: *socket, log: logger, lang: i18n.Detect(), quit: make(chan struct{})}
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
		state, subtitle = "error", a.lang.Tr("tray.inactive")
	case st.Paused:
		state, subtitle = "gray", a.lang.Tr("tray.pausedState")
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
		for _, pc := range st.PCPeers {
			if pc.Online && name == "" {
				name, transport = pc.Name, "lan"
			}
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
	a.notify(a.lang.Tr("tray.readyTitle"), a.lang.Tr("tray.readyBody"))
}

func (a *app) rebuildMenu() {
	a.mu.Lock()
	up, paused, st := a.serviceUp, a.paused, a.status
	a.mu.Unlock()

	statusLabel := a.lang.Tr("tray.status") + ": " + a.lang.Tr("tray.inactive")
	if up {
		statusLabel = a.lang.Tr("tray.status") + ": " + a.statusSummary(st)
		if paused {
			statusLabel = a.lang.Tr("tray.status") + ": " + a.lang.Tr("tray.paused")
		}
	}

	pauseLabel := a.lang.Tr("tray.pause")
	if paused {
		pauseLabel = a.lang.Tr("tray.resume")
	}

	serviceLabel := a.lang.Tr("tray.serviceStart")
	if up {
		serviceLabel = a.lang.Tr("tray.serviceRestart")
	}

	items := []*tray.MenuItem{
		{ID: 1, Label: statusLabel, Enabled: false, Visible: true},
		{ID: 2, Label: a.lang.Tr("tray.pair"), Enabled: up, Visible: true, OnClick: a.pair},
		{ID: 7, Label: a.lang.Tr("tray.bt"), Enabled: up, Visible: true, OnClick: a.btPair},
		{ID: 3, Label: pauseLabel, Enabled: up, Visible: true, OnClick: a.togglePause},
		{ID: 4, Label: serviceLabel, Enabled: true, Visible: true, OnClick: a.controlService},
		{ID: 5, Separator: true, Visible: true},
	}
	for index, peer := range st.Peers {
		peerID := peer.ID
		peerName := peer.Name
		items = append(items, &tray.MenuItem{
			ID:      int32(100 + index),
			Label:   strings.ReplaceAll(a.lang.Tr("tray.forget"), "{name}", peerName),
			Enabled: true,
			Visible: true,
			OnClick: func() { a.forget(peerID, peerName) },
		})
	}
	items = append(items, &tray.MenuItem{
		ID: 6, Label: a.lang.Tr("tray.quit"), Enabled: true, Visible: true, OnClick: a.quitTray,
	})
	a.tray.SetMenu(items)
}

func (a *app) forget(id, name string) {
	if _, err := control.Do(a.socket, control.Request{Cmd: "forget", ID: id}); err != nil {
		a.notify(a.lang.Tr("tray.errTitle"), err.Error())
		return
	}
	a.notify(a.lang.Tr("tray.deviceRemoved"), name)
	a.refresh()
}

func (a *app) pair() {
	resp, err := control.Do(a.socket, control.Request{Cmd: "pair", Minutes: 5})
	if err != nil {
		a.notify(a.lang.Tr("tray.pairUnavailable"), err.Error())
		return
	}
	title := strings.ReplaceAll(a.lang.Tr("tray.codeTitle"), "{code}", resp.Code)
	body := strings.ReplaceAll(a.lang.Tr("tray.codeBody"), "{until}", resp.Until)
	a.notify(title, body)
}

func (a *app) btPair() {
	if _, err := control.Do(a.socket, control.Request{Cmd: "bt-pair", Minutes: 5}); err != nil {
		a.notify(a.lang.Tr("tray.btUnavailable"), err.Error())
		return
	}
	a.notify(a.lang.Tr("tray.btActiveTitle"), strings.ReplaceAll(a.lang.Tr("tray.btActiveBody"), "{name}", a.deviceName()))
}

func (a *app) togglePause() {
	a.mu.Lock()
	paused := a.paused
	a.mu.Unlock()

	want := !paused
	if _, err := control.Do(a.socket, control.Request{Cmd: "pause", Paused: &want}); err != nil {
		a.notify(a.lang.Tr("tray.errTitle"), err.Error())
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
		a.notify(a.lang.Tr("tray.serviceTitle"), strings.ReplaceAll(a.lang.Tr("tray.noSystemctl"), "{err}", err.Error()))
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
		a.notify("Localcomm", a.lang.Tr("tray.inactive"))
	case paused:
		a.notify("Localcomm", a.lang.Tr("tray.pausedNotif"))
	default:
		a.notify("Localcomm", a.statusSummary(st))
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
		a.notify(a.lang.Tr("tray.panelTitle"), url)
	}
}

func (a *app) notify(title, body string) {
	cmd := exec.Command("notify-send", "-a", "Localcomm", "-t", "6000", title, body)
	_ = cmd.Run()
}

func (a *app) statusSummary(st control.Status) string {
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
	for _, pc := range st.PCPeers {
		if pc.Online {
			names = append(names, pc.Name)
		}
	}
	if len(names) == 0 {
		return a.lang.Tr("tray.noneConnected")
	}
	return a.lang.Tr("tray.connected") + strings.Join(names, ", ")
}

func (a *app) deviceName() string {
	if cfg, err := config.Load(config.DefaultPath()); err == nil && cfg.Name != "" {
		return cfg.Name
	}
	return "Localcomm"
}
