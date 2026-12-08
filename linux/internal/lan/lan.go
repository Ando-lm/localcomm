// Package lan exposes the host addresses and discovers other Localcomm hubs
// with mDNS, so the panel can offer nearby PCs without typing an IP.
package lan

import (
	"context"
	"log"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/grandcat/zeroconf"
)

// Addrs lists the non-loopback IPv4 addresses of this host as "ip:port".
func Addrs(port int) []string {
	var out []string
	ifaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipnet.IP.To4()
			if ip == nil || ip.IsLinkLocalUnicast() {
				continue
			}
			out = append(out, net.JoinHostPort(ip.String(), strconv.Itoa(port)))
		}
	}
	sort.Strings(out)
	return out
}

// Hub is another Localcomm instance found on the local network.
type Hub struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Addr        string `json:"addr"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Platform    string `json:"platform,omitempty"`
	LAN         bool   `json:"lan"`
	Bluetooth   string `json:"bluetooth,omitempty"`
}

// Browser keeps the set of hubs announced on the local network.
type Browser struct {
	self string
	log  *log.Logger

	mu   sync.Mutex
	hubs map[string]Hub
}

// StartBrowser begins browsing _localcomm._tcp until ctx is cancelled.
func StartBrowser(ctx context.Context, selfID string, logger *log.Logger) *Browser {
	if logger == nil {
		logger = log.Default()
	}
	b := &Browser{self: selfID, log: logger, hubs: make(map[string]Hub)}

	entries := make(chan *zeroconf.ServiceEntry)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case e := <-entries:
				if e != nil {
					b.upsert(e)
				}
			}
		}
	}()
	go func() {
		resolver, err := zeroconf.NewResolver(nil)
		if err != nil {
			logger.Printf("mDNS resolver: %v", err)
			return
		}
		if err := resolver.Browse(ctx, "_localcomm._tcp", "local.", entries); err != nil && ctx.Err() == nil {
			logger.Printf("mDNS browse: %v", err)
		}
	}()
	return b
}

// Snapshot returns the discovered hubs, sorted by name.
func (b *Browser) Snapshot() []Hub {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Hub, 0, len(b.hubs))
	for _, h := range b.hubs {
		out = append(out, h)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (b *Browser) upsert(e *zeroconf.ServiceEntry) {
	id := txtValue(e, "id")
	if id == "" || id == b.self {
		return
	}
	ip := ""
	for _, cand := range e.AddrIPv4 {
		if v4 := cand.To4(); v4 != nil && !v4.IsLinkLocalUnicast() {
			ip = v4.String()
			break
		}
	}
	if ip == "" {
		return
	}
	name := txtValue(e, "name")
	if name == "" {
		name = strings.TrimPrefix(e.Instance, "localcomm-")
	}
	hub := Hub{
		ID:          id,
		Name:        name,
		Addr:        net.JoinHostPort(ip, strconv.Itoa(e.Port)),
		Fingerprint: txtValue(e, "fp"),
		Platform:    txtValue(e, "os"),
		LAN:         true,
		Bluetooth:   txtValue(e, "bt"),
	}
	b.mu.Lock()
	b.hubs[id] = hub
	b.mu.Unlock()
}

func txtValue(e *zeroconf.ServiceEntry, key string) string {
	prefix := key + "="
	for _, kv := range e.Text {
		if strings.HasPrefix(kv, prefix) {
			return strings.TrimPrefix(kv, prefix)
		}
	}
	return ""
}
