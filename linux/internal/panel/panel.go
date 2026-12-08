// Package panel serves a small local web UI for pairing, unpairing and status.
// It binds to loopback only and requires a random token in every request.
package panel

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os/exec"
	"strings"
	"time"
)

// Actions are the operations the panel can trigger.
type Actions struct {
	Status func() any
	Pair   func(minutes int) (code string, until time.Time, err error)
	Forget func(id string) error
	Pause  func(paused bool) error
	BTPair func(minutes int) error

	// PC peers (another Localcomm desktop).
	PeerAdd    func(addr, code string) (any, error)
	PeerRemove func(id string) error
	Discover   func() any
	PairQR     func(code string) ([]byte, error)

	// HasBluetooth hides the Bluetooth button on desktops without BlueZ.
	HasBluetooth bool

	// Name is this device's display name, used in the Bluetooth hint.
	Name string
}

// Server is the loopback HTTP panel.
type Server struct {
	ln      net.Listener
	url     string
	token   string
	actions Actions
	log     *log.Logger
}

// Start begins serving on a random loopback port.
func Start(actions Actions, logger *log.Logger) (*Server, error) {
	if logger == nil {
		logger = log.Default()
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &Server{
		ln:      ln,
		token:   randomToken(),
		actions: actions,
		log:     logger,
	}
	s.url = fmt.Sprintf("http://%s/?t=%s", ln.Addr().String(), s.token)

	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handle)
	go func() {
		if err := http.Serve(ln, mux); err != nil {
			logger.Printf("pannello: %v", err)
		}
	}()
	return s, nil
}

// URL returns the panel address, including the access token.
func (s *Server) URL() string { return s.url }

// Close stops the HTTP server.
func (s *Server) Close() error { return s.ln.Close() }

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("t") != s.token {
		http.Error(w, "token non valido", http.StatusForbidden)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")

	switch r.URL.Path {
	case "/":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		style := "display:none"
		if s.actions.HasBluetooth {
			style = ""
		}
		body := strings.Replace(page, "{{BT_STYLE}}", style, 1)
		body = strings.Replace(body, "{{NAME}}", s.actions.Name, 1)
		_, _ = w.Write([]byte(body))
	case "/api/status":
		s.writeJSON(w, s.actions.Status())
	case "/api/pair":
		code, until, err := s.actions.Pair(5)
		if err != nil {
			s.writeError(w, err)
			return
		}
		s.writeJSON(w, map[string]string{"code": code, "until": until.Format("15:04:05")})
	case "/api/forget":
		if err := r.ParseForm(); err != nil {
			s.writeError(w, err)
			return
		}
		if err := s.actions.Forget(r.FormValue("id")); err != nil {
			s.writeError(w, err)
			return
		}
		s.writeJSON(w, map[string]bool{"ok": true})
	case "/api/pause":
		if err := r.ParseForm(); err != nil {
			s.writeError(w, err)
			return
		}
		paused := r.FormValue("paused") == "1"
		if err := s.actions.Pause(paused); err != nil {
			s.writeError(w, err)
			return
		}
		s.writeJSON(w, map[string]bool{"ok": true})
	case "/api/pc-add":
		if err := r.ParseForm(); err != nil {
			s.writeError(w, err)
			return
		}
		if s.actions.PeerAdd == nil {
			http.Error(w, "PC non supportato", http.StatusNotImplemented)
			return
		}
		peer, err := s.actions.PeerAdd(r.FormValue("addr"), r.FormValue("code"))
		if err != nil {
			s.writeError(w, err)
			return
		}
		s.writeJSON(w, peer)
	case "/api/pc-remove":
		if err := r.ParseForm(); err != nil {
			s.writeError(w, err)
			return
		}
		if s.actions.PeerRemove == nil {
			http.Error(w, "PC non supportato", http.StatusNotImplemented)
			return
		}
		if err := s.actions.PeerRemove(r.FormValue("id")); err != nil {
			s.writeError(w, err)
			return
		}
		s.writeJSON(w, map[string]bool{"ok": true})
	case "/api/discover":
		if s.actions.Discover == nil {
			s.writeJSON(w, []any{})
			return
		}
		s.writeJSON(w, s.actions.Discover())
	case "/api/pair-qr":
		if s.actions.PairQR == nil {
			http.Error(w, "QR non supportato", http.StatusNotImplemented)
			return
		}
		code := r.URL.Query().Get("code")
		if code == "" {
			http.Error(w, "codice mancante", http.StatusBadRequest)
			return
		}
		png, err := s.actions.PairQR(code)
		if err != nil {
			s.writeError(w, err)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(png)
	case "/api/bt-pair":
		if err := s.actions.BTPair(5); err != nil {
			s.writeError(w, err)
			return
		}
		s.writeJSON(w, map[string]bool{"ok": true})
	case "/api/service":
		if err := r.ParseForm(); err != nil {
			s.writeError(w, err)
			return
		}
		action := r.FormValue("action")
		if action != "restart" && action != "start" && action != "stop" {
			http.Error(w, "azione non valida", http.StatusBadRequest)
			return
		}
		if err := exec.Command("systemctl", "--user", action, "localcomm").Run(); err != nil {
			s.writeError(w, err)
			return
		}
		s.writeJSON(w, map[string]bool{"ok": true})
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) writeError(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func randomToken() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

const page = `<!doctype html>
<html lang="it">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Localcomm</title>
<style>
  :root { color-scheme: dark; }
  * { box-sizing: border-box; }
  body { margin: 0; font-family: system-ui, -apple-system, "Segoe UI", sans-serif;
         background: #0e0f13; color: #f2f4f8; }
  main { max-width: 720px; margin: 0 auto; padding: 32px 20px 64px; }
  h1 { font-size: 28px; margin: 0 0 4px; }
  .sub { color: #8a91a3; margin-bottom: 24px; }
  .card { background: #171a21; border-radius: 18px; padding: 18px 20px; margin-bottom: 14px; }
  .row { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
  .dot { width: 10px; height: 10px; border-radius: 50%; display: inline-block; margin-right: 8px; }
  .green { background: #43d17a; } .blue { background: #3b82f6; }
  .gray { background: #8a91a3; } .red { background: #ff5c5c; }
  .muted { color: #8a91a3; font-size: 13px; }
  .upper { text-transform: uppercase; letter-spacing: .08em; font-size: 11px; }
  button { background: #1f232c; color: #f2f4f8; border: 1px solid #2a2f3a;
           border-radius: 12px; padding: 10px 14px; font-size: 14px; cursor: pointer; }
  button.primary { background: #ff7a45; color: #12141a; border: 0; font-weight: 600; }
  button.danger { border-color: #5c2a2a; color: #ff9a9a; }
  button:disabled { opacity: .45; cursor: default; }
  input { width: 100%; background: #1f232c; color: #f2f4f8; border: 1px solid #2a2f3a;
          border-radius: 12px; padding: 11px 14px; font-size: 14px; margin-top: 8px; }
  .actions { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 12px; }
  .peer { display: flex; align-items: center; justify-content: space-between;
          padding: 10px 0; border-top: 1px solid #222630; }
  .peer:first-of-type { border-top: 0; }
  .found { display: flex; align-items: center; justify-content: space-between;
           padding: 8px 0; border-top: 1px solid #222630; cursor: pointer; }
  .found:first-of-type { border-top: 0; }
  #out { white-space: pre-wrap; color: #ffd7c2; font-size: 14px; min-height: 20px; }
  code { background: #1f232c; padding: 3px 7px; border-radius: 6px; }
  #qrWrap { display: none; margin-top: 12px; }
  #qr { width: 220px; height: 220px; background: #fff; padding: 8px; border-radius: 12px; }
</style>
</head>
<body>
<main>
  <h1>Localcomm</h1>
  <div class="sub">Appunti condivisi tra i tuoi dispositivi.</div>

  <div class="card">
    <div class="row"><div><span id="dot" class="dot gray"></span><strong id="state">…</strong></div>
      <span class="muted" id="backend"></span></div>
    <div class="muted" id="detail" style="margin-top:8px"></div>
    <div class="actions">
      <button class="primary" onclick="pair()">Accoppia dispositivo</button>
      <button id="qrBtn" onclick="showQR()" style="display:none">Mostra QR</button>
      <button onclick="togglePause()" id="pauseBtn">Pausa</button>
      <button onclick="btPair()" style="{{BT_STYLE}}">Associa Bluetooth…</button>
      <button onclick="service('restart')">Riavvia servizio</button>
    </div>
    <div id="out" style="margin-top:12px"></div>
    <div id="qrWrap"><img id="qr" alt="QR di accoppiamento"></div>
  </div>

  <div class="card">
    <div class="muted upper">Computer sulla rete</div>
    <div id="found"><div class="muted" style="padding-top:10px">Ricerca in corso…</div></div>
    <div class="muted upper" style="margin-top:16px">Collega un PC</div>
    <input id="pcAddr" placeholder="192.168.1.42:45870" autocomplete="off">
    <input id="pcCode" placeholder="codice mostrato sull'altro PC" autocomplete="off">
    <div class="actions"><button class="primary" onclick="pcAdd()">Collega</button></div>
    <div class="muted upper" style="margin-top:16px">PC accoppiati</div>
    <div id="pcs"></div>
  </div>

  <div class="card">
    <div class="muted upper">Dispositivi</div>
    <div id="peers"></div>
  </div>

  <div class="card">
    <div class="muted">Suggerimento: copia su un dispositivo e incolla sull'altro. Dal tablet usa
      “Invia appunti” nella notifica. Se il Wi-Fi manca, il fallback Bluetooth deve essere
      associato una volta (pulsante “Associa Bluetooth…” qui sopra e conferma sul tablet).</div>
  </div>
</main>
<script>
const token = new URLSearchParams(location.search).get('t') || '';
const api = (path, body) => fetch(path + '?t=' + encodeURIComponent(token), {
  method: 'POST',
  headers: {'Content-Type': 'application/x-www-form-urlencoded'},
  body: body || ''
}).then(async r => {
  const data = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(data.error || ('HTTP ' + r.status));
  return data;
});
const getJSON = (path) => fetch(path + '?t=' + encodeURIComponent(token)).then(r => r.json());
const out = (text) => { document.getElementById('out').textContent = text || ''; };
let lastCode = '';

function stateInfo(s) {
  const peers = (s.peers || []).concat(s.pc_peers || []);
  const online = peers.filter(p => p.online);
  if (s.paused) return ['gray', 'In pausa'];
  if (online.length === 0) return ['gray', 'Nessun dispositivo collegato'];
  if (online.some(p => p.transport === 'bt')) return ['blue', 'Connesso · Bluetooth'];
  return ['green', 'Connesso · Wi-Fi'];
}

async function refresh() {
  try {
    const s = await getJSON('/api/status');
    const [color, label] = stateInfo(s);
    document.getElementById('dot').className = 'dot ' + color;
    document.getElementById('state').textContent = label;
    document.getElementById('backend').textContent = s.backend ? ('clipboard: ' + s.backend) : '';
    document.getElementById('detail').textContent = 'Computer: ' + (s.name || '—') + ' · ' + (s.device_id || '');
    document.getElementById('pauseBtn').textContent = s.paused ? 'Riprendi' : 'Pausa';
    document.getElementById('pauseBtn').dataset.paused = s.paused ? '1' : '0';
    renderDevices(s.peers || []);
    renderPCs(s.pc_peers || []);
  } catch (e) {
    document.getElementById('state').textContent = 'Servizio non attivo';
    document.getElementById('dot').className = 'dot red';
  }
}

function renderDevices(peers) {
  const box = document.getElementById('peers');
  box.innerHTML = '';
  if (peers.length === 0) {
    box.innerHTML = '<div class="muted" style="padding-top:10px">Nessun dispositivo accoppiato.</div>';
    return;
  }
  for (const p of peers) {
    const kind = p.platform === 'android' ? 'tablet' : (p.platform || 'dispositivo');
    const transport = p.online ? (p.transport === 'bt' ? ' · Bluetooth' : ' · Wi-Fi') : '';
    const div = document.createElement('div');
    div.className = 'peer';
    div.innerHTML = '<div><strong></strong><div class="muted"></div></div>';
    div.querySelector('strong').textContent = p.name;
    div.querySelector('.muted').textContent = (p.online ? 'online' : 'offline') + transport + ' · ' + kind + ' · ' + p.id;
    const b = document.createElement('button');
    b.className = 'danger';
    b.textContent = 'Dimentica';
    b.onclick = () => forget(p.id, p.name);
    div.appendChild(b);
    box.appendChild(div);
  }
}

function renderPCs(pcs) {
  const box = document.getElementById('pcs');
  box.innerHTML = '';
  if (pcs.length === 0) {
    box.innerHTML = '<div class="muted" style="padding-top:10px">Nessun PC collegato.</div>';
    return;
  }
  for (const p of pcs) {
    const div = document.createElement('div');
    div.className = 'peer';
    div.innerHTML = '<div><strong></strong><div class="muted"></div></div>';
    div.querySelector('strong').textContent = p.name;
    div.querySelector('.muted').textContent = (p.online ? 'online' : 'offline') + ' · ' + p.addr + ' · ' + p.id;
    const b = document.createElement('button');
    b.className = 'danger';
    b.textContent = 'Dimentica';
    b.onclick = () => pcRemove(p.id, p.name);
    div.appendChild(b);
    box.appendChild(div);
  }
}

async function refreshFound() {
  try {
    const hubs = await getJSON('/api/discover');
    const box = document.getElementById('found');
    box.innerHTML = '';
    if (!hubs || hubs.length === 0) {
      box.innerHTML = '<div class="muted" style="padding-top:10px">Nessun computer trovato. Inserisci l\'indirizzo a mano.</div>';
      return;
    }
    for (const h of hubs) {
      const div = document.createElement('div');
      div.className = 'found';
      div.innerHTML = '<div><strong></strong><div class="muted"></div></div><span class="muted">usa</span>';
      div.querySelector('strong').textContent = h.name;
      div.querySelector('.muted').textContent = h.addr + (h.platform ? ' · ' + h.platform : '');
      div.onclick = () => { document.getElementById('pcAddr').value = h.addr; document.getElementById('pcCode').focus(); };
      box.appendChild(div);
    }
  } catch (e) {
    /* discovery keeps the previous list */
  }
}

async function pair() {
  try {
    const r = await api('/api/pair');
    lastCode = r.code;
    out('Codice: ' + r.code + '  (valido fino alle ' + r.until + ')\nSul dispositivo da accoppiare (tablet o altro PC): inserisci il codice, oppure scansiona il QR.');
    document.getElementById('qrBtn').style.display = '';
    document.getElementById('qrWrap').style.display = 'none';
  } catch (e) { out('Errore: ' + e.message); }
}

function showQR() {
  if (!lastCode) return;
  const img = document.getElementById('qr');
  img.src = '/api/pair-qr?t=' + encodeURIComponent(token) + '&code=' + encodeURIComponent(lastCode);
  document.getElementById('qrWrap').style.display = 'block';
}

async function pcAdd() {
  const addr = document.getElementById('pcAddr').value.trim();
  const code = document.getElementById('pcCode').value.trim();
  if (!addr || !code) { out('Inserisci indirizzo e codice del PC.'); return; }
  out('Collegamento a ' + addr + '…');
  try {
    const peer = await api('/api/pc-add', 'addr=' + encodeURIComponent(addr) + '&code=' + encodeURIComponent(code));
    out('PC collegato: ' + (peer.name || addr));
    document.getElementById('pcCode').value = '';
    refresh();
  } catch (e) { out('Errore: ' + e.message); }
}

async function pcRemove(id, name) {
  if (!confirm('Scollegare ' + name + '?')) return;
  try { await api('/api/pc-remove', 'id=' + encodeURIComponent(id)); out('PC rimosso: ' + name); refresh(); }
  catch (e) { out('Errore: ' + e.message); }
}

async function forget(id, name) {
  if (!confirm('Dimenticare ' + name + '?')) return;
  try { await api('/api/forget', 'id=' + encodeURIComponent(id)); out('Dispositivo rimosso: ' + name); refresh(); }
  catch (e) { out('Errore: ' + e.message); }
}

async function togglePause() {
  const paused = document.getElementById('pauseBtn').dataset.paused === '1' ? '0' : '1';
  try { await api('/api/pause', 'paused=' + paused); refresh(); }
  catch (e) { out('Errore: ' + e.message); }
}

async function btPair() {
  try { await api('/api/bt-pair');
    out('Bluetooth attivo per 5 minuti.\nSul tablet: Impostazioni → Bluetooth → {{NAME}} (oppure “Associa Bluetooth” nell’app).');
  } catch (e) { out('Errore: ' + e.message); }
}

async function service(action) {
  try { await api('/api/service', 'action=' + action); out('Servizio: ' + action + ' inviato.'); }
  catch (e) { out('Errore: ' + e.message); }
}

refresh();
refreshFound();
setInterval(refresh, 2000);
setInterval(refreshFound, 5000);
</script>
</body>
</html>
`
