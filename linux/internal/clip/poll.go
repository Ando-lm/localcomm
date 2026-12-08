package clip

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// toolchain abstracts the command line utilities of a display server.
type toolchain interface {
	name() string
	listTypes(ctx context.Context) ([]string, error)
	readText(ctx context.Context) (string, error)
	readImage(ctx context.Context, mime string) ([]byte, error)
	write(ctx context.Context, c Clip) error
}

// pollProvider watches the clipboard by sampling it on a ticker. This is the
// portable path: it only needs wl-clipboard (Wayland) or xclip (X11).
type pollProvider struct {
	tool       toolchain
	interval   time.Duration
	syncImages bool
	maxImage   int

	mu     sync.Mutex
	closed bool
}

// NewPollProvider builds a polling provider for the given toolchain.
func NewPollProvider(t toolchain, interval time.Duration, syncImages bool, maxImage int) Provider {
	if interval <= 0 {
		interval = 450 * time.Millisecond
	}
	if maxImage <= 0 {
		maxImage = MaxImageBytes
	}
	return &pollProvider{tool: t, interval: interval, syncImages: syncImages, maxImage: maxImage}
}

func (p *pollProvider) Name() string { return p.tool.name() }

func (p *pollProvider) Start(ctx context.Context, onChange func(Clip)) error {
	var lastHash string

	// Prime with the current clipboard so that whatever is already there is
	// not re-broadcast as a new copy. If the clipboard is empty, lastHash
	// stays empty and the first real copy is emitted normally.
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	if c, _, ok := p.sample(cctx, ""); ok {
		lastHash = c.Hash()
	}
	cancel()

	go p.loop(ctx, onChange, lastHash)
	return nil
}

func (p *pollProvider) loop(ctx context.Context, onChange func(Clip), lastHash string) {
	ticker := time.NewTicker(p.interval)
	defer ticker.Stop()

	lastTypes := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p.mu.Lock()
			closed := p.closed
			p.mu.Unlock()
			if closed {
				return
			}

			c, key, ok := p.sample(ctx, lastTypes)
			lastTypes = key
			if !ok {
				continue
			}
			h := c.Hash()
			if h == lastHash {
				continue
			}
			lastHash = h
			onChange(c)
		}
	}
}

// sample returns the current clipboard payload, the type signature and
// whether a payload is available.
func (p *pollProvider) sample(ctx context.Context, prevKey string) (Clip, string, bool) {
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	types, err := p.tool.listTypes(cctx)
	if err != nil || len(types) == 0 {
		return Clip{}, "", false
	}
	key := strings.Join(types, ",")

	// Text wins when available: a clip carrying both text/html and an image
	// (for example a selection from a web page) is far more useful as text.
	if _, ok := hasAny(types, textMIMEs); ok {
		if text, err := p.tool.readText(cctx); err == nil && text != "" {
			return Clip{Kind: KindText, Text: text}, key, true
		}
	}

	if p.syncImages {
		if mime, ok := hasAny(types, imageMIMEs); ok {
			// Images are expensive to read: only re-read when the type
			// signature changes.
			if key == prevKey {
				return Clip{}, key, false
			}
			data, err := p.tool.readImage(cctx, mime)
			if err == nil && len(data) > 0 && len(data) <= p.maxImage {
				return Clip{Kind: KindImage, MIME: mime, Data: data}, key, true
			}
		}
	}
	return Clip{}, key, false
}

func (p *pollProvider) Set(ctx context.Context, c Clip) error {
	if err := c.Validate(p.maxImage); err != nil {
		return err
	}
	return p.tool.write(ctx, c)
}

func (p *pollProvider) Close() error {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	return nil
}

// ---------------------------------------------------------------------------
// Wayland toolchain (wl-clipboard)
// ---------------------------------------------------------------------------

type waylandTool struct{}

func (waylandTool) name() string { return "wayland" }

func (waylandTool) listTypes(ctx context.Context) ([]string, error) {
	out, err := exec.CommandContext(ctx, "wl-paste", "--list-types").Output()
	if err != nil {
		return nil, err
	}
	return splitLines(string(out)), nil
}

func (waylandTool) readText(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, "wl-paste", "--no-newline", "--type", "text/plain;charset=utf-8").Output()
	if err != nil {
		out, err = exec.CommandContext(ctx, "wl-paste", "--no-newline").Output()
	}
	return string(out), err
}

func (waylandTool) readImage(ctx context.Context, mime string) ([]byte, error) {
	return exec.CommandContext(ctx, "wl-paste", "--no-newline", "--type", mime).Output()
}

func (waylandTool) write(ctx context.Context, c Clip) error {
	var cmd *exec.Cmd
	if c.Kind == KindText {
		cmd = exec.CommandContext(ctx, "wl-copy")
	} else {
		cmd = exec.CommandContext(ctx, "wl-copy", "--type", c.MIME)
	}
	cmd.Stdin = bytes.NewReader(payload(c))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("wl-copy: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// ---------------------------------------------------------------------------
// X11 toolchain (xclip)
// ---------------------------------------------------------------------------

type x11Tool struct{}

func (x11Tool) name() string { return "x11" }

func (x11Tool) listTypes(ctx context.Context) ([]string, error) {
	out, err := exec.CommandContext(ctx, "xclip", "-selection", "clipboard", "-t", "TARGETS", "-o").Output()
	if err != nil {
		return nil, err
	}
	return splitLines(string(out)), nil
}

func (x11Tool) readText(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, "xclip", "-selection", "clipboard", "-o").Output()
	return string(out), err
}

func (x11Tool) readImage(ctx context.Context, mime string) ([]byte, error) {
	return exec.CommandContext(ctx, "xclip", "-selection", "clipboard", "-t", mime, "-o").Output()
}

func (x11Tool) write(ctx context.Context, c Clip) error {
	cmd := exec.CommandContext(ctx, "xclip", "-selection", "clipboard", "-t", mimeOf(c), "-i")
	cmd.Stdin = bytes.NewReader(payload(c))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("xclip: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// ---------------------------------------------------------------------------
// detection
// ---------------------------------------------------------------------------

// Backend describes the detected display environment.
type Backend struct {
	Name   string
	Tool   toolchain
	Reason string
}

// Detect picks the best available toolchain for the current session.
func Detect() (Backend, error) {
	ensureDisplayEnvironment()

	wayland := os.Getenv("WAYLAND_DISPLAY") != ""
	display := os.Getenv("DISPLAY") != ""
	_, hasWl := lookPath("wl-paste")
	_, hasWlCopy := lookPath("wl-copy")
	_, hasXclip := lookPath("xclip")

	switch {
	case wayland && hasWl && hasWlCopy:
		return Backend{Name: "wayland", Tool: waylandTool{}, Reason: "WAYLAND_DISPLAY set and wl-clipboard available"}, nil
	case display && hasXclip:
		reason := "DISPLAY set and xclip available"
		if wayland {
			reason = "Wayland session without wl-clipboard, falling back to XWayland/xclip"
		}
		return Backend{Name: "x11", Tool: x11Tool{}, Reason: reason}, nil
	case display && !wayland && hasXclip:
		return Backend{Name: "x11", Tool: x11Tool{}, Reason: "X11 session"}, nil
	}
	return Backend{}, errors.New("no supported clipboard backend found (need wl-clipboard for Wayland or xclip for X11)")
}

// ensureDisplayEnvironment fills WAYLAND_DISPLAY and DISPLAY when the daemon
// was started by systemd without the graphical session environment.
func ensureDisplayEnvironment() {
	if os.Getenv("WAYLAND_DISPLAY") == "" {
		if name := findWaylandSocket(); name != "" {
			_ = os.Setenv("WAYLAND_DISPLAY", name)
		}
	}
	if os.Getenv("DISPLAY") == "" {
		if _, err := os.Stat("/tmp/.X11-unix/X0"); err == nil {
			_ = os.Setenv("DISPLAY", ":0")
		}
	}
}

func findWaylandSocket() string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		return ""
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, "wayland-") && !strings.HasSuffix(name, ".lock") {
			return name
		}
	}
	return ""
}

func mimeOf(c Clip) string {
	if c.Kind == KindText {
		return "text/plain"
	}
	return c.MIME
}

func payload(c Clip) []byte {
	if c.Kind == KindText {
		return []byte(c.Text)
	}
	return c.Data
}

func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	var out []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

// lookPath is a thin wrapper to keep the detection testable.
func lookPath(name string) (string, bool) {
	p, err := exec.LookPath(name)
	if err != nil {
		// Also try the usual user paths, in case the daemon was started by
		// systemd without a full environment.
		for _, dir := range []string{"/usr/bin", "/usr/local/bin", "/bin"} {
			candidate := dir + "/" + name
			if _, statErr := os.Stat(candidate); statErr == nil {
				return candidate, true
			}
		}
		return "", false
	}
	return p, true
}

// LocalAddrFor tries to find a non-loopback IPv4 address of this host.
func LocalAddrFor(port int) string {
	conn, err := net.DialTimeout("udp", "1.1.1.1:53", 500*time.Millisecond)
	if err != nil {
		return ""
	}
	defer conn.Close()
	return conn.LocalAddr().String()
}
