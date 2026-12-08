// Package control implements the small local control socket used by the CLI
// (pairing, status, pause) to talk to the running daemon.
package control

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"time"
)

// Handler implements the daemon side commands.
type Handler struct {
	Pair       func(minutes int) (code string, until time.Time, err error)
	Status     func() any
	Pause      func(paused bool) error
	Forget     func(id string) error
	BTPair     func(minutes int) error
	PeerAdd    func(addr, code string) (any, error)
	PeerRemove func(id string) error
}

// Request is sent by the CLI.
type Request struct {
	Cmd     string `json:"cmd"`
	Minutes int    `json:"minutes,omitempty"`
	Paused  *bool  `json:"paused,omitempty"`
	ID      string `json:"id,omitempty"`
	Addr    string `json:"addr,omitempty"`
	Code    string `json:"code,omitempty"`
}

// Response is returned by the daemon.
type Response struct {
	OK    bool            `json:"ok"`
	Error string          `json:"error,omitempty"`
	Code  string          `json:"code,omitempty"`
	Until string          `json:"until,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
}

// Listen serves the control socket until ctx is cancelled.
func Listen(ctx context.Context, path string, h Handler, logger *log.Logger) error {
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create %s: %w", dir, err)
		}
	}
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return fmt.Errorf("listen %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		ln.Close()
		return err
	}
	go func() {
		<-ctx.Done()
		ln.Close()
		os.Remove(path)
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-ctx.Done():
				return nil
			default:
			}
			return err
		}
		go serveConn(conn, h, logger)
	}
}

func serveConn(conn net.Conn, h Handler, logger *log.Logger) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))

	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 0, 4096), 1<<20)
	if !sc.Scan() {
		return
	}
	var req Request
	if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
		writeResp(conn, Response{Error: "richiesta non valida"})
		return
	}

	resp := Response{}
	switch req.Cmd {
	case "pair":
		if h.Pair == nil {
			resp.Error = "pairing non disponibile"
			break
		}
		minutes := req.Minutes
		if minutes <= 0 || minutes > 30 {
			minutes = 2
		}
		code, until, err := h.Pair(minutes)
		if err != nil {
			resp.Error = err.Error()
			break
		}
		resp.OK = true
		resp.Code = code
		resp.Until = until.Format("15:04:05")
	case "status":
		if h.Status == nil {
			resp.Error = "status non disponibile"
			break
		}
		data, err := json.Marshal(h.Status())
		if err != nil {
			resp.Error = err.Error()
			break
		}
		resp.OK = true
		resp.Data = data
	case "pause":
		if h.Pause == nil {
			resp.Error = "pause non disponibile"
			break
		}
		v := true
		if req.Paused != nil {
			v = *req.Paused
		}
		if err := h.Pause(v); err != nil {
			resp.Error = err.Error()
			break
		}
		resp.OK = true
	case "forget":
		if h.Forget == nil {
			resp.Error = "forget non disponibile"
			break
		}
		if req.ID == "" {
			resp.Error = "id del dispositivo mancante"
			break
		}
		if err := h.Forget(req.ID); err != nil {
			resp.Error = err.Error()
			break
		}
		resp.OK = true
	case "bt-pair":
		if h.BTPair == nil {
			resp.Error = "bluetooth non disponibile"
			break
		}
		minutes := req.Minutes
		if minutes <= 0 || minutes > 30 {
			minutes = 5
		}
		if err := h.BTPair(minutes); err != nil {
			resp.Error = err.Error()
			break
		}
		resp.OK = true
	case "peer-add":
		if h.PeerAdd == nil {
			resp.Error = "peer non disponibile"
			break
		}
		if req.Addr == "" || req.Code == "" {
			resp.Error = "indirizzo e codice sono obbligatori"
			break
		}
		peer, err := h.PeerAdd(req.Addr, req.Code)
		if err != nil {
			resp.Error = err.Error()
			break
		}
		data, err := json.Marshal(peer)
		if err != nil {
			resp.Error = err.Error()
			break
		}
		resp.OK = true
		resp.Data = data
	case "peer-remove":
		if h.PeerRemove == nil {
			resp.Error = "peer non disponibile"
			break
		}
		if req.ID == "" {
			resp.Error = "id del peer mancante"
			break
		}
		if err := h.PeerRemove(req.ID); err != nil {
			resp.Error = err.Error()
			break
		}
		resp.OK = true
	default:
		resp.Error = "comando sconosciuto: " + req.Cmd
	}
	writeResp(conn, resp)
}

func writeResp(conn net.Conn, r Response) {
	b, err := json.Marshal(r)
	if err != nil {
		return
	}
	conn.Write(append(b, '\n'))
}

// Do sends a request to a running daemon.
func Do(path string, req Request) (Response, error) {
	var resp Response
	conn, err := net.DialTimeout("unix", path, 2*time.Second)
	if err != nil {
		return resp, fmt.Errorf("demone non in esecuzione (%s)", path)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))

	b, err := json.Marshal(req)
	if err != nil {
		return resp, err
	}
	if _, err := conn.Write(append(b, '\n')); err != nil {
		return resp, err
	}
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 0, 4096), 1<<20)
	if !sc.Scan() {
		return resp, errors.New("nessuna risposta dal demone")
	}
	if err := json.Unmarshal(sc.Bytes(), &resp); err != nil {
		return resp, err
	}
	if !resp.OK && resp.Error != "" {
		return resp, errors.New(resp.Error)
	}
	return resp, nil
}
