//go:build windows || darwin

package main

import (
	"context"
	"runtime"
	"sync"
	"time"

	"golang.design/x/clipboard"

	"localcomm/internal/clip"
	"localcomm/internal/config"
)

// nativeClipboard uses golang.design/x/clipboard, which speaks the native
// clipboard on Windows and macOS (text and PNG images).
type nativeClipboard struct {
	maxImage int
	mu       sync.Mutex
	last     string
	prev     string
	lastSet  time.Time
}

func newClipboardProvider(cfg *config.Config) (clip.Provider, error) {
	if err := clipboard.Init(); err != nil {
		return nil, err
	}
	return &nativeClipboard{maxImage: cfg.MaxImageMB << 20}, nil
}

func (n *nativeClipboard) Name() string { return runtime.GOOS }

func (n *nativeClipboard) Start(ctx context.Context, onChange func(clip.Clip)) error {
	if data, err := clipboard.Read(ctx, clipboard.FmtText); err == nil && len(data) > 0 {
		c := clip.Clip{Kind: clip.KindText, Text: string(data)}
		n.mu.Lock()
		n.last = c.Hash()
		n.mu.Unlock()
	}

	changes := clipboard.Watch(ctx)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case data, ok := <-changes:
				if !ok || data.Sensitive {
					continue
				}
				switch data.Format {
				case clipboard.FmtText:
					if len(data.Bytes) == 0 {
						continue
					}
					c := clip.Clip{Kind: clip.KindText, Text: string(data.Bytes)}
					if n.changed(c) {
						onChange(c)
					}
				case clipboard.FmtImage:
					if len(data.Bytes) == 0 || len(data.Bytes) > n.maxImage {
						continue
					}
					c := clip.Clip{Kind: clip.KindImage, MIME: "image/png", Data: data.Bytes}
					if n.changed(c) {
						onChange(c)
					}
				}
			}
		}
	}()
	return nil
}

func (n *nativeClipboard) changed(c clip.Clip) bool {
	h := c.Hash()
	n.mu.Lock()
	defer n.mu.Unlock()
	if h == n.last {
		return false
	}
	// Right after our own Write the watcher may still deliver the previous
	// clipboard content (read racing with the write). Dropping it prevents
	// the old clip from bouncing back to the peers.
	if !n.lastSet.IsZero() && time.Since(n.lastSet) < 2*time.Second && h == n.prev {
		return false
	}
	n.last = h
	n.prev = ""
	return true
}

func (n *nativeClipboard) Set(ctx context.Context, c clip.Clip) error {
	h := c.Hash()
	n.mu.Lock()
	n.prev = n.last
	n.last = h
	n.lastSet = time.Now()
	n.mu.Unlock()

	if c.Kind == clip.KindText {
		_, err := clipboard.Write(ctx, clipboard.FmtText, []byte(c.Text))
		return err
	}
	_, err := clipboard.Write(ctx, clipboard.FmtImage, c.Data)
	return err
}

func (n *nativeClipboard) Close() error { return nil }
