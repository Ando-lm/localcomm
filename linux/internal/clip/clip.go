// Package clip defines the clipboard abstraction used by localcomm.
//
// A Provider watches the system clipboard and writes to it. Backends are
// selected at runtime so the same daemon works on Wayland, X11 and KDE
// (via Klipper's D-Bus interface).
package clip

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// Kind is the type of a clipboard payload.
type Kind string

const (
	KindText  Kind = "text"
	KindImage Kind = "image"
)

// MaxImageBytes is the hard limit for a single image payload (16 MiB).
const MaxImageBytes = 16 << 20

// Clip is a single clipboard payload, independent from the backend.
type Clip struct {
	Kind Kind
	Text string
	MIME string
	Data []byte
}

// Hash returns a stable identity for the payload, used for de-duplication.
func (c Clip) Hash() string {
	h := sha256.New()
	h.Write([]byte(string(c.Kind)))
	h.Write([]byte{0})
	if c.Kind == KindText {
		h.Write([]byte(c.Text))
	} else {
		h.Write([]byte(c.MIME))
		h.Write([]byte{0})
		h.Write(c.Data)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Size returns the payload size in bytes.
func (c Clip) Size() int {
	if c.Kind == KindText {
		return len(c.Text)
	}
	return len(c.Data)
}

// Validate checks that a clip is well formed and within limits.
func (c Clip) Validate(maxImage int) error {
	switch c.Kind {
	case KindText:
		if c.Text == "" {
			return errors.New("empty text clip")
		}
		if len(c.Text) > 1<<20 {
			return fmt.Errorf("text too large: %d bytes", len(c.Text))
		}
		return nil
	case KindImage:
		if len(c.Data) == 0 {
			return errors.New("empty image clip")
		}
		if maxImage <= 0 {
			maxImage = MaxImageBytes
		}
		if len(c.Data) > maxImage {
			return fmt.Errorf("image too large: %d > %d bytes", len(c.Data), maxImage)
		}
		if !strings.HasPrefix(c.MIME, "image/") {
			return fmt.Errorf("invalid image mime %q", c.MIME)
		}
		return nil
	default:
		return fmt.Errorf("unknown clip kind %q", c.Kind)
	}
}

// Provider is a clipboard backend.
type Provider interface {
	// Name identifies the backend (wayland, x11, klipper).
	Name() string
	// Start begins watching the clipboard. onChange is called on every
	// payload that differs from the previous one.
	Start(ctx context.Context, onChange func(Clip)) error
	// Set writes a payload to the system clipboard.
	Set(ctx context.Context, c Clip) error
	// Close releases backend resources.
	Close() error
}

// textMIMEs lists clipboard targets that carry plain text, most specific first.
var textMIMEs = []string{
	"text/plain;charset=utf-8",
	"text/plain",
	"UTF8_STRING",
	"STRING",
}

// imageMIMEs lists supported image targets, most preferred first.
var imageMIMEs = []string{
	"image/png",
	"image/jpeg",
	"image/webp",
}

func hasAny(have []string, want []string) (string, bool) {
	set := make(map[string]struct{}, len(have))
	for _, h := range have {
		set[strings.TrimSpace(h)] = struct{}{}
	}
	for _, w := range want {
		if _, ok := set[w]; ok {
			return w, true
		}
	}
	return "", false
}
