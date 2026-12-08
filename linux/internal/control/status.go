package control

// Status is the daemon state exposed by the `status` control command.
type Status struct {
	DeviceID    string         `json:"device_id"`
	Name        string         `json:"name"`
	Backend     string         `json:"backend"`
	Port        int            `json:"port"`
	Fingerprint string         `json:"fingerprint"`
	Paused      bool           `json:"paused"`
	Peers       []StatusPeer   `json:"peers"`
	PCPeers     []PCPeerStatus `json:"pc_peers,omitempty"`
}

// StatusPeer describes a paired device.
type StatusPeer struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Platform  string `json:"platform,omitempty"`
	Online    bool   `json:"online"`
	Transport string `json:"transport,omitempty"` // "lan" or "bt"
	LastAddr  string `json:"last_addr,omitempty"`
}

// PCPeerStatus describes another desktop.
type PCPeerStatus struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Addr   string `json:"addr"`
	Online bool   `json:"online"`
}
