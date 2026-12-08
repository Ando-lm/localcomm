// Package identity manages the long lived TLS identity of the daemon.
package identity

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

// Identity is the daemon TLS identity.
type Identity struct {
	Cert        tls.Certificate
	Fingerprint string // hex sha256 of the DER certificate
}

// LoadOrCreate loads the identity in dir, generating it on first use.
func LoadOrCreate(dir string) (*Identity, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	certPath := filepath.Join(dir, "server.crt")
	keyPath := filepath.Join(dir, "server.key")

	if fileExists(certPath) && fileExists(keyPath) {
		cert, err := tls.LoadX509KeyPair(certPath, keyPath)
		if err == nil {
			return fromCert(cert)
		}
		// A broken identity is regenerated: peers must pair again, which is
		// safer than silently using a half written file.
	}

	cert, fp, err := generate()
	if err != nil {
		return nil, err
	}
	if err := writePEM(certPath, "CERTIFICATE", cert.Certificate[0]); err != nil {
		return nil, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		return nil, err
	}
	if err := writePEM(keyPath, "PRIVATE KEY", keyDER); err != nil {
		return nil, err
	}
	return &Identity{Cert: cert, Fingerprint: fp}, nil
}

func fromCert(cert tls.Certificate) (*Identity, error) {
	if len(cert.Certificate) == 0 {
		return nil, errors.New("empty certificate chain")
	}
	sum := sha256.Sum256(cert.Certificate[0])
	return &Identity{Cert: cert, Fingerprint: hex.EncodeToString(sum[:])}, nil
}

func generate() (tls.Certificate, string, error) {
	// ECDSA P-256 is used instead of Ed25519: Android's BoringSSL rejects
	// Ed25519 server certificates during the TLS handshake.
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return tls.Certificate{}, "", err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "localcomm", Organization: []string{"localcomm"}},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"localcomm.local"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	sum := sha256.Sum256(der)
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}
	return cert, hex.EncodeToString(sum[:]), nil
}

func writePEM(path, blockType string, der []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	return pem.Encode(f, &pem.Block{Type: blockType, Bytes: der})
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// ParseFingerprint normalizes a fingerprint string.
func ParseFingerprint(s string) (string, error) {
	if len(s) != 64 {
		return "", fmt.Errorf("invalid fingerprint length %d", len(s))
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return "", errors.New("fingerprint must be lowercase hex")
		}
	}
	return s, nil
}
