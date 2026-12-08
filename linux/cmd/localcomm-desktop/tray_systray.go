//go:build windows || darwin

package main

import (
	"context"
	"time"

	"fyne.io/systray"
)

func runTray(ctx context.Context, model *trayModel) {
	systray.Run(func() {
		trayReady(ctx, model)
	}, func() {})
}

func trayReady(ctx context.Context, model *trayModel) {
	systray.SetIcon(iconBytes("gray"))
	systray.SetTooltip("Localcomm")

	tr := model.lang.Tr
	status := systray.AddMenuItem(tr("tray.status")+": …", "")
	status.Disable()
	pairItem := systray.AddMenuItem(tr("tray.pair"), "")
	panelItem := systray.AddMenuItem(tr("tray.panel"), "")
	pauseItem := systray.AddMenuItem(tr("tray.pause"), "")
	autoItem := systray.AddMenuItemCheckbox(tr("tray.autostart"), "", autostartEnabled())
	systray.AddSeparator()
	quitItem := systray.AddMenuItem(tr("tray.quit"), "")

	// Start Bluetooth now that the GUI run loop is active (required by
	// IOBluetooth to publish the SDP service).
	if model.startBT != nil {
		model.startBT()
	}

	// First run: no devices yet, open the panel so the pairing code is one
	// click away.
	if len(model.cfg.Snapshot()) == 0 && len(model.cfg.SnapshotPCPeers()) == 0 {
		go func() {
			time.Sleep(1500 * time.Millisecond)
			model.openPanel()
		}()
	}

	go func() {
		for {
			select {
			case <-ctx.Done():
				systray.Quit()
				return
			case <-pairItem.ClickedCh:
				model.openPanel()
			case <-panelItem.ClickedCh:
				model.openPanel()
			case <-pauseItem.ClickedCh:
				model.togglePause()
			case <-autoItem.ClickedCh:
				on := !autoItem.Checked()
				if err := setAutostart(on); err != nil {
					model.logger.Printf("avvio automatico: %v", err)
					continue
				}
				if on {
					autoItem.Check()
				} else {
					autoItem.Uncheck()
				}
			case <-quitItem.ClickedCh:
				model.quit()
				systray.Quit()
				return
			}
		}
	}()

	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		update := func() {
			state, label, paused := model.state()
			systray.SetIcon(iconBytes(state))
			systray.SetTooltip("Localcomm — " + label)
			status.SetTitle(tr("tray.status") + ": " + label)
			if paused {
				pauseItem.SetTitle(tr("tray.resume"))
			} else {
				pauseItem.SetTitle(tr("tray.pause"))
			}
		}
		update()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				update()
			}
		}
	}()
}
