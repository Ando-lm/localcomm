//go:build linux

package main

import (
	"time"

	"localcomm/internal/clip"
	"localcomm/internal/config"
)

func newClipboardProvider(cfg *config.Config) (clip.Provider, error) {
	res, err := clip.New(clip.Config{
		Backend:    cfg.Clipboard,
		PollEvery:  time.Duration(cfg.PollMS) * time.Millisecond,
		SyncImages: cfg.SyncImages,
		MaxImage:   cfg.MaxImageMB << 20,
	})
	if err != nil {
		return nil, err
	}
	return res.Provider, nil
}
