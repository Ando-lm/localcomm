// Package pairqr builds the QR payload shown by the panel and the PNG image
// the tablet scans to pair without typing the address.
package pairqr

import (
	"encoding/json"

	qrcode "github.com/skip2/go-qrcode"
)

// Payload is the JSON content of the pairing QR code. Keys are short to keep
// the QR small and easy to scan.
type Payload struct {
	Version     int      `json:"v"`
	Name        string   `json:"n"`
	Addrs       []string `json:"a"` // "ip:port", tried in order by the tablet
	Fingerprint string   `json:"f"`
	Code        string   `json:"c"`
	Bluetooth   string   `json:"b,omitempty"`
}

// PNG encodes the payload as a QR code image.
func PNG(p Payload) ([]byte, error) {
	p.Version = 1
	data, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	return qrcode.Encode(string(data), qrcode.Medium, 640)
}
