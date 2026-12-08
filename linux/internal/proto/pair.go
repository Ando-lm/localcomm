package proto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"

	"golang.org/x/crypto/pbkdf2"
)

// pairAlphabet avoids ambiguous characters (no 0/O, 1/I/L, U).
const pairAlphabet = "ABCDEFGHJKMNPQRSTVWXYZ23456789"

// NewPairCode returns a 9 character pairing code (~3.5e13 combinations).
func NewPairCode() string {
	b := make([]byte, 9)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	out := make([]byte, 9)
	for i, v := range b {
		out[i] = pairAlphabet[int(v)%len(pairAlphabet)]
	}
	return string(out)
}

// PairKey derives the AES key used to protect the pairing secret.
func PairKey(code string, nonce []byte) []byte {
	return pbkdf2.Key([]byte(code), nonce, 100_000, 32, sha256.New)
}

// PairProof proves knowledge of the pairing code without sending it.
func PairProof(code, label, deviceID, nonce string) string {
	return Proof([]byte(code), label, deviceID, nonce)
}

// Encrypt seals plaintext with AES-256-GCM. The returned value is base64 of
// iv||ciphertext.
func Encrypt(key, plaintext, aad []byte) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	iv := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(iv); err != nil {
		return "", err
	}
	sealed := gcm.Seal(iv, iv, plaintext, aad)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt opens a value produced by Encrypt.
func Decrypt(key []byte, blob string, aad []byte) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(blob)
	if err != nil {
		return nil, fmt.Errorf("base64: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(raw) < gcm.NonceSize() {
		return nil, fmt.Errorf("payload troppo corto")
	}
	iv, ct := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	return gcm.Open(nil, iv, ct, aad)
}
