// Package proto implements the localcomm wire format: length prefixed JSON
// frames exchanged over TLS 1.3.
package proto

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Version is the wire protocol version.
const Version = 1

// MaxFrameBytes limits a single frame, including base64 image payloads.
const MaxFrameBytes = 32 << 20

// Message is every frame exchanged by the protocol. Unused fields are omitted
// so the same struct works for all message types.
type Message struct {
	T     string `json:"t"`
	Proto int    `json:"proto,omitempty"`
	Error string `json:"error,omitempty"`

	// Handshake
	DeviceID    string `json:"device_id,omitempty"`
	Name        string `json:"name,omitempty"`
	Code        string `json:"code,omitempty"`
	Secret      string `json:"secret,omitempty"`
	SecretEnc   string `json:"secret_enc,omitempty"`
	Nonce       string `json:"nonce,omitempty"`
	Proof       string `json:"proof,omitempty"`
	ServerID    string `json:"server_id,omitempty"`
	ServerName  string `json:"server_name,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	BTAddress   string `json:"bt_addr,omitempty"`
	Platform    string `json:"platform,omitempty"` // android, linux, windows, darwin
	OK          bool   `json:"ok,omitempty"`

	// Clipboard
	ID     string `json:"id,omitempty"`
	Origin string `json:"origin,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Text   string `json:"text,omitempty"`
	MIME   string `json:"mime,omitempty"`
	Data   string `json:"data,omitempty"`
	Size   int    `json:"size,omitempty"`
}

// Encode marshals a message to its wire representation.
func Encode(v any) ([]byte, error) {
	return json.Marshal(v)
}

// WriteFrame writes a length prefixed frame.
func WriteFrame(w io.Writer, payload []byte) error {
	if len(payload) > MaxFrameBytes {
		return fmt.Errorf("frame too large: %d", len(payload))
	}
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

// ReadFrame reads a length prefixed frame.
func ReadFrame(r io.Reader) ([]byte, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n == 0 {
		return nil, errors.New("empty frame")
	}
	if n > MaxFrameBytes {
		return nil, fmt.Errorf("frame too large: %d", n)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

// ReadMessage reads and decodes a frame.
func ReadMessage(r io.Reader) (Message, error) {
	var m Message
	b, err := ReadFrame(r)
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, err
	}
	return m, nil
}

// NewNonce returns a fresh 32 byte nonce encoded as base64.
func NewNonce() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.StdEncoding.EncodeToString(b)
}

// NewID returns a random message identifier.
func NewID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// NewSecret returns a fresh shared secret encoded as base64.
func NewSecret() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.StdEncoding.EncodeToString(b)
}

// Proof computes a keyed proof binding a label, device id and nonce.
func Proof(secret []byte, label, deviceID, nonce string) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(label))
	mac.Write([]byte{0})
	mac.Write([]byte(deviceID))
	mac.Write([]byte{0})
	mac.Write([]byte(nonce))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// VerifyProof checks a proof in constant time.
func VerifyProof(secret []byte, label, deviceID, nonce, proof string) bool {
	want := Proof(secret, label, deviceID, nonce)
	return hmac.Equal([]byte(want), []byte(proof))
}
