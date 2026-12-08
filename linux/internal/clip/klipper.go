package clip

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

const klipperService = "org.kde.klipper"
const klipperPath = "/klipper"
const klipperIface = "org.kde.klipper.klipper"

// KlipperAvailable reports whether the KDE clipboard manager is reachable.
func KlipperAvailable() bool {
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		return false
	}
	defer bus.Close()
	var has bool
	if err := bus.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, klipperService).Store(&has); err != nil {
		return false
	}
	return has
}

// klipperProvider uses Klipper's D-Bus signal for change notification (event
// driven) and the display server toolchain to read the actual payload.
//
// Klipper is only used as a signal source: its getClipboardContents() returns
// a placeholder such as "▨ 32x32" for images, so the real content is always
// read through wl-paste/xclip.
type klipperProvider struct {
	bus      *dbus.Conn
	obj      dbus.BusObject
	tool     toolchain
	syncImg  bool
	maxImage int

	mu       sync.Mutex
	lastHash string
	lastKey  string
	closed   bool
}

// NewKlipperProvider builds a provider backed by Klipper + a display toolchain.
func NewKlipperProvider(t toolchain, syncImages bool, maxImage int) Provider {
	if maxImage <= 0 {
		maxImage = MaxImageBytes
	}
	return &klipperProvider{tool: t, syncImg: syncImages, maxImage: maxImage}
}

func (k *klipperProvider) Name() string { return "klipper" }

func (k *klipperProvider) Start(ctx context.Context, onChange func(Clip)) error {
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		return fmt.Errorf("session bus: %w", err)
	}
	k.bus = bus
	k.obj = bus.Object(klipperService, dbus.ObjectPath(klipperPath))

	if err := bus.AddMatchSignal(
		dbus.WithMatchInterface(klipperIface),
		dbus.WithMatchMember("clipboardHistoryUpdated"),
	); err != nil {
		bus.Close()
		return fmt.Errorf("subscribe klipper signal: %w", err)
	}

	ch := make(chan *dbus.Signal, 64)
	bus.Signal(ch)

	go k.loop(ctx, ch, onChange)
	return nil
}

func (k *klipperProvider) loop(ctx context.Context, ch <-chan *dbus.Signal, onChange func(Clip)) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	// Prime with the current clipboard: whatever is already there must not be
	// broadcast as a new copy.
	k.check(ctx, onChange, false, false)

	for {
		select {
		case <-ctx.Done():
			return
		case <-ch:
			k.check(ctx, onChange, true, true)
		case <-ticker.C:
			k.check(ctx, onChange, true, false)
		}
	}
}

// check samples the clipboard. signal reports whether this was triggered by a
// clipboard event (image payloads are re-read even if the type signature is
// unchanged, because two images from the same app share it). emit controls
// whether a change is reported to the caller.
func (k *klipperProvider) check(ctx context.Context, onChange func(Clip), signal, emit bool) {
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	types, err := k.tool.listTypes(cctx)
	if err != nil || len(types) == 0 {
		return
	}
	key := strings.Join(types, ",")

	// Text takes precedence, but only when a real text target exists:
	// Klipper's own getClipboardContents() is not trusted for images.
	if _, ok := hasAny(types, textMIMEs); ok {
		var text string
		if err := k.obj.CallWithContext(cctx, klipperIface+".getClipboardContents", 0).Store(&text); err == nil && text != "" {
			k.setLastKey(key)
			k.emit(Clip{Kind: KindText, Text: text}, onChange, emit)
			return
		}
	}

	if !k.syncImg {
		return
	}

	k.mu.Lock()
	sameKey := key == k.lastKey
	k.mu.Unlock()
	if sameKey && !signal {
		return
	}

	mime, ok := hasAny(types, imageMIMEs)
	if !ok {
		k.setLastKey(key)
		return
	}
	data, err := k.tool.readImage(cctx, mime)
	if err != nil || len(data) == 0 || len(data) > k.maxImage {
		return
	}
	k.setLastKey(key)
	k.emit(Clip{Kind: KindImage, MIME: mime, Data: data}, onChange, emit)
}

func (k *klipperProvider) emit(c Clip, onChange func(Clip), emit bool) {
	h := c.Hash()
	k.mu.Lock()
	changed := h != k.lastHash
	k.lastHash = h
	k.mu.Unlock()
	if changed && emit {
		onChange(c)
	}
}

func (k *klipperProvider) setLastKey(key string) {
	k.mu.Lock()
	k.lastKey = key
	k.mu.Unlock()
}

func (k *klipperProvider) Set(ctx context.Context, c Clip) error {
	if err := c.Validate(k.maxImage); err != nil {
		return err
	}
	return k.tool.write(ctx, c)
}

func (k *klipperProvider) Close() error {
	k.mu.Lock()
	k.closed = true
	k.mu.Unlock()
	if k.bus != nil {
		return k.bus.Close()
	}
	return nil
}
