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

	status := systray.AddMenuItem("Stato: avvio…", "")
	status.Disable()
	pairItem := systray.AddMenuItem("Accoppia dispositivo…", "")
	panelItem := systray.AddMenuItem("Apri pannello", "")
	pauseItem := systray.AddMenuItem("Metti in pausa", "")
	systray.AddSeparator()
	quitItem := systray.AddMenuItem("Esci", "")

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
			status.SetTitle("Stato: " + label)
			if paused {
				pauseItem.SetTitle("Riprendi")
			} else {
				pauseItem.SetTitle("Metti in pausa")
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
