// Package config persists daemon settings and paired peers.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// Peer is a paired Android device.
type Peer struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Platform    string    `json:"platform,omitempty"`
	Secret      string    `json:"secret"` // base64 encoded 32 byte shared secret
	Fingerprint string    `json:"fingerprint,omitempty"`
	LastAddr    string    `json:"last_addr,omitempty"`
	AddedAt     time.Time `json:"added_at"`

	// Reserved for the future account service.
	AccountID string `json:"account_id,omitempty"`
	DeviceKey string `json:"device_key,omitempty"`
}

// PCPeer is another Localcomm daemon (PC to PC sync).
type PCPeer struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Platform    string    `json:"platform,omitempty"`
	Addr        string    `json:"addr"`
	Fingerprint string    `json:"fingerprint,omitempty"`
	Secret      string    `json:"secret"`
	AddedAt     time.Time `json:"added_at"`

	// Reserved for the future account service.
	AccountID string   `json:"account_id,omitempty"`
	DeviceKey string   `json:"device_key,omitempty"`
	Endpoints []string `json:"endpoints,omitempty"`
	RelayURL  string   `json:"relay_url,omitempty"`
}

// Config is the on disk configuration.
type Config struct {
	DeviceID   string   `json:"device_id"`
	Name       string   `json:"name"`
	Port       int      `json:"port"`
	Clipboard  string   `json:"clipboard"`
	PollMS     int      `json:"poll_ms"`
	SyncImages bool     `json:"sync_images"`
	MaxImageMB int      `json:"max_image_mb"`
	Paused     bool     `json:"paused"`
	Peers      []Peer   `json:"peers"`
	PCPeers    []PCPeer `json:"pc_peers,omitempty"`

	path string
	mu   sync.Mutex
}

// ConfigDir returns the configuration directory.
func ConfigDir() string {
	if x := os.Getenv("LOCALCOMM_CONFIG_DIR"); x != "" {
		return x
	}
	base, err := os.UserConfigDir()
	if err != nil {
		base = "."
	}
	return filepath.Join(base, "localcomm")
}

// RuntimeDir returns the directory used for the control socket and panel URL.
// LOCALCOMM_RUNTIME_DIR allows running a second instance (or a test) with the
// normal graphical environment.
func RuntimeDir() string {
	if x := os.Getenv("LOCALCOMM_RUNTIME_DIR"); x != "" {
		return x
	}
	if runtime.GOOS == "linux" {
		if x := os.Getenv("XDG_RUNTIME_DIR"); x != "" {
			return filepath.Join(x, "localcomm")
		}
	}
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, "localcomm")
}

// DefaultPath returns the default configuration file path.
func DefaultPath() string { return filepath.Join(ConfigDir(), "config.json") }

// ControlSocket returns the default control socket path.
func ControlSocket() string { return filepath.Join(RuntimeDir(), "control.sock") }

// Load reads the configuration, creating defaults on first run.
func Load(path string) (*Config, error) {
	if path == "" {
		path = DefaultPath()
	}
	cfg := &Config{path: path}

	data, err := os.ReadFile(path)
	firstRun := errors.Is(err, os.ErrNotExist)
	switch {
	case err == nil:
		if err := json.Unmarshal(data, cfg); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
	case firstRun:
		// defaults below
	default:
		return nil, err
	}
	cfg.path = path
	changed := cfg.applyDefaults(firstRun)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if changed {
		if err := cfg.Save(); err != nil {
			return nil, err
		}
	}
	return cfg, nil
}

func (c *Config) applyDefaults(firstRun bool) bool {
	changed := false
	if c.DeviceID == "" {
		c.DeviceID = "lc_" + randomHex(8)
		changed = true
	}
	if c.Name == "" {
		if host, err := os.Hostname(); err == nil && host != "" {
			c.Name = host
		} else {
			c.Name = "Linux"
		}
		changed = true
	}
	if c.Port == 0 {
		c.Port = 45870
		changed = true
	}
	if c.Clipboard == "" {
		c.Clipboard = "auto"
		changed = true
	}
	if c.PollMS == 0 {
		c.PollMS = 450
		changed = true
	}
	if c.MaxImageMB == 0 {
		c.MaxImageMB = 16
		changed = true
	}
	if firstRun {
		c.SyncImages = true
		changed = true
	}
	return changed
}

// Save writes the configuration atomically.
func (c *Config) Save() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(c.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".config-*")
	if err != nil {
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), c.path)
}

// Path returns the configuration file path.
func (c *Config) Path() string { return c.path }

// PeerByID returns the peer with the given id.
func (c *Config) PeerByID(id string) (Peer, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, p := range c.Peers {
		if p.ID == id {
			return p, true
		}
	}
	return Peer{}, false
}

// UpsertPeer adds or replaces a peer.
func (c *Config) UpsertPeer(p Peer) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.Peers {
		if c.Peers[i].ID == p.ID {
			c.Peers[i] = p
			return
		}
	}
	c.Peers = append(c.Peers, p)
}

// SetPeerPlatform records the platform reported by a paired device.
func (c *Config) SetPeerPlatform(id, platform string) bool {
	if platform == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.Peers {
		if c.Peers[i].ID == id {
			if c.Peers[i].Platform == platform {
				return false
			}
			c.Peers[i].Platform = platform
			return true
		}
	}
	return false
}

// TouchPeer updates the last known address of a peer.
func (c *Config) TouchPeer(id, addr string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.Peers {
		if c.Peers[i].ID == id {
			c.Peers[i].LastAddr = addr
			return
		}
	}
}

// RemovePeer deletes a paired device. It reports whether the peer existed.
func (c *Config) RemovePeer(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, p := range c.Peers {
		if p.ID == id {
			c.Peers = append(c.Peers[:i], c.Peers[i+1:]...)
			return true
		}
	}
	return false
}

// Snapshot returns a copy of the peers slice.
func (c *Config) Snapshot() []Peer {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Peer, len(c.Peers))
	copy(out, c.Peers)
	return out
}

// PCPeerByID returns another daemon by id.
func (c *Config) PCPeerByID(id string) (PCPeer, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, p := range c.PCPeers {
		if p.ID == id {
			return p, true
		}
	}
	return PCPeer{}, false
}

// UpsertPCPeer adds or replaces a PC peer.
func (c *Config) UpsertPCPeer(p PCPeer) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.PCPeers {
		if c.PCPeers[i].ID == p.ID {
			c.PCPeers[i] = p
			return
		}
	}
	c.PCPeers = append(c.PCPeers, p)
}

// RemovePCPeer deletes a PC peer.
func (c *Config) RemovePCPeer(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, p := range c.PCPeers {
		if p.ID == id {
			c.PCPeers = append(c.PCPeers[:i], c.PCPeers[i+1:]...)
			return true
		}
	}
	return false
}

// SnapshotPCPeers returns a copy of the PC peers.
func (c *Config) SnapshotPCPeers() []PCPeer {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]PCPeer, len(c.PCPeers))
	copy(out, c.PCPeers)
	return out
}

// SetPaused toggles sync.
func (c *Config) SetPaused(v bool) {
	c.mu.Lock()
	c.Paused = v
	c.mu.Unlock()
}

// IsPaused reports whether sync is paused.
func (c *Config) IsPaused() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Paused
}
