package clip

import (
	"context"
	"errors"
	"time"
)

// Config selects how the clipboard is accessed.
type Config struct {
	// Backend is one of "auto", "wayland", "x11", "klipper" or "none".
	Backend    string
	PollEvery  time.Duration
	SyncImages bool
	MaxImage   int
}

// Result describes the chosen backend.
type Result struct {
	Provider Provider
	Backend  string
	Reason   string
}

// New builds a clipboard provider according to cfg.
func New(cfg Config) (Result, error) {
	if cfg.Backend == "none" {
		return Result{Provider: nullProvider{}, Backend: "none", Reason: "clipboard disabled"}, nil
	}

	detected, err := Detect()
	if err != nil {
		return Result{}, err
	}

	switch cfg.Backend {
	case "", "auto":
		if KlipperAvailable() {
			return Result{
				Provider: NewKlipperProvider(detected.Tool, cfg.SyncImages, cfg.MaxImage),
				Backend:  "klipper",
				Reason:   "Klipper detected; text via D-Bus, images via " + detected.Name,
			}, nil
		}
		return Result{
			Provider: NewKlipperProviderDetached(detected.Tool, cfg),
			Backend:  detected.Name,
			Reason:   detected.Reason,
		}, nil
	case "klipper":
		if !KlipperAvailable() {
			return Result{}, errors.New("klipper backend requested but Klipper is not running")
		}
		return Result{
			Provider: NewKlipperProvider(detected.Tool, cfg.SyncImages, cfg.MaxImage),
			Backend:  "klipper",
			Reason:   "forced Klipper backend",
		}, nil
	case "wayland":
		if detected.Name != "wayland" {
			return Result{}, errors.New("wayland backend requested but wl-clipboard is not available")
		}
		return Result{
			Provider: NewPollProvider(detected.Tool, cfg.PollEvery, cfg.SyncImages, cfg.MaxImage),
			Backend:  "wayland",
			Reason:   "forced Wayland backend",
		}, nil
	case "x11":
		if detected.Name != "x11" {
			return Result{}, errors.New("x11 backend requested but xclip is not available")
		}
		return Result{
			Provider: NewPollProvider(detected.Tool, cfg.PollEvery, cfg.SyncImages, cfg.MaxImage),
			Backend:  "x11",
			Reason:   "forced X11 backend",
		}, nil
	default:
		return Result{}, errors.New("unknown clipboard backend: " + cfg.Backend)
	}
}

// NewKlipperProviderDetached is used by New for the auto case.
func NewKlipperProviderDetached(t toolchain, cfg Config) Provider {
	return NewPollProvider(t, cfg.PollEvery, cfg.SyncImages, cfg.MaxImage)
}

// SetTimeout returns the standard timeout for clipboard operations.
func SetTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, 5*time.Second)
}
