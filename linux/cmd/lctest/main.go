// Command lctest is a small development client for the localcomm protocol.
// It is used to validate the daemon and as a reference implementation for the
// Android client.
package main

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"localcomm/internal/proto"
)

type state struct {
	Addr   string `json:"addr"`
	FP     string `json:"fp"`
	Secret string `json:"secret"`
	ID     string `json:"id"`
}

func main() {
	mode := flag.String("mode", "send", "pair | send | listen")
	addr := flag.String("addr", "127.0.0.1:45870", "host:port")
	fp := flag.String("fp", "", "server certificate fingerprint (hex)")
	code := flag.String("code", "", "pairing code")
	id := flag.String("id", "lc_test", "device id")
	name := flag.String("name", "Test client", "device name")
	text := flag.String("text", "", "text to send")
	image := flag.String("image", "", "image file to send")
	statePath := flag.String("state", "/tmp/opencode/lctest.json", "state file")
	listen := flag.Bool("listen", false, "keep listening after sending")
	flag.Parse()

	var err error
	switch *mode {
	case "pair":
		err = runPair(*addr, *fp, *code, *id, *name, *text, *image, *statePath)
		if err == nil && *listen {
			st, _ := loadState(*statePath)
			err = runListen(*addr, st)
		}
	case "send":
		err = runSend(*addr, *text, *image, *statePath, *listen)
	case "listen":
		st, e := loadState(*statePath)
		if e != nil {
			err = e
			break
		}
		err = runListen(*addr, st)
	default:
		err = fmt.Errorf("unknown mode %q", *mode)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "errore:", err)
		os.Exit(1)
	}
}

func runPair(addr, fp, code, id, name, text, image, statePath string) error {
	conn, err := dial(addr, fp)
	if err != nil {
		return err
	}
	defer conn.Close()

	secret := proto.NewSecret()
	secretRaw, err := base64.StdEncoding.DecodeString(secret)
	if err != nil {
		return err
	}
	nonce := proto.NewNonce()
	nonceRaw, err := base64.StdEncoding.DecodeString(nonce)
	if err != nil {
		return err
	}
	code = normalizeCode(code)
	key := proto.PairKey(code, nonceRaw)
	secretEnc, err := proto.Encrypt(key, secretRaw, nonceRaw)
	if err != nil {
		return err
	}
	if err := sendMsg(conn, proto.Message{
		T:         "pair",
		Proto:     proto.Version,
		DeviceID:  id,
		Name:      name,
		Nonce:     nonce,
		Proof:     proto.PairProof(code, "client", id, nonce),
		SecretEnc: secretEnc,
	}); err != nil {
		return err
	}
	resp, err := recvMsg(conn)
	if err != nil {
		return err
	}
	if resp.T != "paired" {
		return fmt.Errorf("pairing rifiutato: %s", resp.Error)
	}
	if !proto.VerifyProof([]byte(code), "server", id, resp.Nonce, resp.Proof) {
		return fmt.Errorf("il server non conosce il codice di accoppiamento")
	}
	fmt.Printf("paired con %s (%s), fingerprint %s\n", resp.ServerName, resp.ServerID, resp.Fingerprint)

	st := state{Addr: addr, FP: resp.Fingerprint, Secret: secret, ID: id}
	if err := saveState(statePath, st); err != nil {
		return err
	}
	fmt.Printf("secret: %s\n", secret)
	return sendClip(conn, id, text, image)
}

func normalizeCode(code string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(code) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func runSend(addr, text, image, statePath string, listen bool) error {
	st, err := loadState(statePath)
	if err != nil {
		return err
	}
	conn, err := dial(addr, st.FP)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := hello(conn, st); err != nil {
		return err
	}
	if err := sendClip(conn, st.ID, text, image); err != nil {
		return err
	}
	if listen {
		return loop(conn, st)
	}
	return nil
}

func runListen(addr string, st state) error {
	conn, err := dial(addr, st.FP)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := hello(conn, st); err != nil {
		return err
	}
	return loop(conn, st)
}

func hello(conn net.Conn, st state) error {
	secret, err := base64.StdEncoding.DecodeString(st.Secret)
	if err != nil {
		return err
	}
	nonce := proto.NewNonce()
	if err := sendMsg(conn, proto.Message{
		T:        "hello",
		Proto:    proto.Version,
		DeviceID: st.ID,
		Nonce:    nonce,
		Proof:    proto.Proof(secret, "hello", st.ID, nonce),
	}); err != nil {
		return err
	}
	resp, err := recvMsg(conn)
	if err != nil {
		return err
	}
	if resp.T != "welcome" {
		return fmt.Errorf("hello rifiutato: %s", resp.Error)
	}
	if !proto.VerifyProof(secret, "welcome", st.ID, resp.Nonce, resp.Proof) {
		return fmt.Errorf("il server non conosce il segreto (proof non valida)")
	}
	fmt.Printf("autenticato con %s (%s)\n", resp.ServerName, resp.ServerID)
	return nil
}

func sendClip(conn net.Conn, id, text, imagePath string) error {
	if imagePath != "" {
		data, err := os.ReadFile(imagePath)
		if err != nil {
			return err
		}
		m := proto.Message{
			T:      "clip",
			ID:     proto.NewID(),
			Origin: id,
			Kind:   "image",
			MIME:   "image/png",
			Data:   base64.StdEncoding.EncodeToString(data),
			Size:   len(data),
		}
		fmt.Printf("invio immagine (%d byte)\n", len(data))
		return sendMsg(conn, m)
	}
	if text == "" {
		return nil
	}
	m := proto.Message{
		T:      "clip",
		ID:     proto.NewID(),
		Origin: id,
		Kind:   "text",
		Text:   text,
	}
	fmt.Printf("invio testo %q\n", text)
	return sendMsg(conn, m)
}

func loop(conn net.Conn, st state) error {
	fmt.Println("in ascolto...")
	for {
		conn.SetReadDeadline(time.Time{})
		m, err := recvMsg(conn)
		if err != nil {
			return err
		}
		switch m.T {
		case "clip":
			if m.Kind == "text" {
				fmt.Printf("<- clip testo da %s: %q\n", m.Origin, m.Text)
			} else {
				data, _ := base64.StdEncoding.DecodeString(m.Data)
				fmt.Printf("<- clip immagine da %s: %s %d byte\n", m.Origin, m.MIME, len(data))
				if len(data) > 0 {
					os.WriteFile("/tmp/opencode/received.png", data, 0o600)
				}
			}
			sendMsg(conn, proto.Message{T: "ack", ID: m.ID})
		case "pong":
			fmt.Println("<- pong")
		case "ping":
			sendMsg(conn, proto.Message{T: "pong"})
		default:
			fmt.Printf("<- %s %s\n", m.T, m.Error)
		}
	}
}

// --- transport helpers ---

func dial(addr, fp string) (net.Conn, error) {
	cfg := &tls.Config{
		InsecureSkipVerify: true, // pinned manually below
		MinVersion:         tls.VersionTLS13,
	}
	if fp != "" {
		want := fp
		cfg.VerifyPeerCertificate = func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return fmt.Errorf("nessun certificato")
			}
			sum := sha256.Sum256(rawCerts[0])
			got := hex.EncodeToString(sum[:])
			if got != want {
				return fmt.Errorf("fingerprint inatteso:\n  got  %s\n  want %s", got, want)
			}
			return nil
		}
	}
	d := &net.Dialer{Timeout: 5 * time.Second}
	return tls.DialWithDialer(d, "tcp", addr, cfg)
}

func sendMsg(conn net.Conn, m proto.Message) error {
	b, err := proto.Encode(m)
	if err != nil {
		return err
	}
	return proto.WriteFrame(conn, b)
}

func recvMsg(conn net.Conn) (proto.Message, error) {
	return proto.ReadMessage(conn)
}

func loadState(path string) (state, error) {
	var st state
	data, err := os.ReadFile(path)
	if err != nil {
		return st, err
	}
	return st, json.Unmarshal(data, &st)
}

func saveState(path string, st state) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}
