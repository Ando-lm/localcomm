package server

import (
	"encoding/json"
	"io"
	"log"
	"net"
	"path/filepath"
	"testing"

	"localcomm/internal/clip"
	"localcomm/internal/config"
	"localcomm/internal/identity"
	"localcomm/internal/proto"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	cfg, err := config.Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	ident, err := identity.LoadOrCreate(filepath.Join(t.TempDir(), "id"))
	if err != nil {
		t.Fatal(err)
	}
	return New(Options{Config: cfg, Ident: ident, Save: cfg.Save, Log: log.New(io.Discard, "", 0)})
}

func testPeer(id string) *peer {
	a, _ := net.Pipe()
	return newPeer(id, "Test "+id, "lan", a)
}

func TestReplayOnlyToDevicesThatMissed(t *testing.T) {
	s := newTestServer(t)

	p1 := testPeer("dev1")
	s.register(p1)
	s.Broadcast(clip.Clip{Kind: clip.KindText, Text: "ciao"}, "", "", "")
	if got := len(p1.send); got != 1 {
		t.Fatalf("primo invio: atteso 1 clip, ottenuti %d", got)
	}
	<-p1.send
	s.unregister("dev1", p1)

	// La stessa identità si riconnette: non deve ricevere di nuovo il clip.
	p1b := testPeer("dev1")
	s.register(p1b)
	if got := len(p1b.send); got != 0 {
		t.Fatalf("replay inatteso alla riconnessione: %d", got)
	}

	// Anche un clip inviato da un peer non deve tornargli indietro.
	p3 := testPeer("dev3")
	s.register(p3)
	s.dispatch(p3, proto.Message{T: "clip", Kind: "text", Text: "da dev3"})
	s.unregister("dev3", p3)
	p3b := testPeer("dev3")
	s.register(p3b)
	if got := len(p3b.send); got != 0 {
		t.Fatalf("replay del proprio clip alla riconnessione: %d", got)
	}

	// Un'identità nuova deve invece ricevere l'ultimo clip.
	p2 := testPeer("dev2")
	s.register(p2)
	if got := len(p2.send); got != 1 {
		t.Fatalf("replay atteso per il nuovo dispositivo, ottenuti %d", got)
	}
}

func TestForwardedClipKeepsIDAndOrigin(t *testing.T) {
	s := newTestServer(t)
	p := testPeer("dev9")
	s.register(p)

	id := s.Broadcast(clip.Clip{Kind: clip.KindText, Text: "mesh"}, "", "clip-1", "origin-1")
	if id != "clip-1" {
		t.Fatalf("id non preservato: %q", id)
	}
	frame := <-p.send
	var m proto.Message
	if err := decodeFrame(frame, &m); err != nil {
		t.Fatal(err)
	}
	if m.ID != "clip-1" || m.Origin != "origin-1" {
		t.Fatalf("id/origin cambiati: %q %q", m.ID, m.Origin)
	}
}

func decodeFrame(b []byte, m *proto.Message) error {
	return json.Unmarshal(b, m)
}
