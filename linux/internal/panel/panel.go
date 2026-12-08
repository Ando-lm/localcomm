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

	"localcomm/internal/i18n"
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
	// Version is shown in the panel header.
	Version string
}

// Server is the loopback HTTP panel.
type Server struct {
	ln      net.Listener
	url     string
	token   string
	actions Actions
	lang    i18n.Lang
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
		lang:    i18n.Detect(),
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
		body = strings.ReplaceAll(body, "{{NAME}}", s.actions.Name)
		body = strings.ReplaceAll(body, "{{LANG}}", string(s.lang))
		body = strings.ReplaceAll(body, "{{VERSION}}", s.actions.Version)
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
<html lang="{{LANG}}">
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
  <div class="row" style="align-items:baseline">
    <h1>Localcomm</h1><span class="muted">v{{VERSION}}</span>
  </div>
  <div class="sub" data-i18n="sub">Clipboard shared across your devices.</div>

  <div class="card">
    <div class="row"><div><span id="dot" class="dot gray"></span><strong id="state">…</strong></div>
      <span class="muted" id="backend"></span></div>
    <div class="muted" id="detail" style="margin-top:8px"></div>
    <div class="actions">
      <button class="primary" onclick="pair()" data-i18n="pair">Pair a device</button>
      <button id="qrBtn" onclick="showQR()" style="display:none" data-i18n="qr">Show QR</button>
      <button onclick="togglePause()" id="pauseBtn" data-i18n="pause">Pause</button>
      <button onclick="btPair()" style="{{BT_STYLE}}" data-i18n="bt">Pair Bluetooth…</button>
      <button onclick="service('restart')" data-i18n="service">Restart service</button>
    </div>
    <div id="out" style="margin-top:12px"></div>
    <div id="qrWrap"><img id="qr" alt="QR"></div>
  </div>

  <div class="card">
    <div class="muted upper" data-i18n="pcPaired">Paired PCs</div>
    <div id="pcs"></div>
  </div>

  <div class="card">
    <div class="muted upper" data-i18n="connectPc">Connect a PC</div>
    <input id="pcAddr" placeholder="192.168.1.42:45870" autocomplete="off">
    <input id="pcCode" data-i18n-ph="codePh" placeholder="code shown on the other PC" autocomplete="off">
    <div class="actions"><button class="primary" onclick="pcAdd()" data-i18n="connect">Connect</button></div>
  </div>

  <div class="card">
    <div class="muted upper" data-i18n="devices">Devices</div>
    <div id="peers"></div>
  </div>

  <div class="card">
    <div class="muted" data-i18n="hint">Tip: copy on one device and paste on the other.</div>
  </div>

  <div class="card">
    <div class="muted upper" data-i18n="net">Computers on the network</div>
    <div id="found"><div class="muted" style="padding-top:10px" data-i18n="searching">Searching…</div></div>
  </div>
</main>
<script>
const LANG = '{{LANG}}' === 'it' ? 'it' : 'en';
const DEVICE_NAME = '{{NAME}}';
const TEXTS = {
  it: {
    sub: "Appunti condivisi tra i tuoi dispositivi.",
    pair: "Accoppia dispositivo", qr: "Mostra QR", pause: "Pausa", resume: "Riprendi",
    bt: "Associa Bluetooth…", service: "Riavvia servizio",
    pcPaired: "PC accoppiati", connectPc: "Collega un PC",
    codePh: "codice mostrato sull'altro PC", connect: "Collega",
    devices: "Dispositivi", net: "Computer sulla rete",
    searching: "Ricerca in corso…", noNet: "Nessun computer trovato. Inserisci l'indirizzo a mano.",
    use: "usa", noDevices: "Nessun dispositivo accoppiato.", noPcs: "Nessun PC collegato.",
    none: "Nessun dispositivo collegato", pausedState: "In pausa",
    wifiOk: "Connesso · Wi-Fi", btOk: "Connesso · Bluetooth", off: "Servizio non attivo",
    online: "online", offline: "offline", tablet: "tablet", device: "dispositivo", forget: "Dimentica",
    computer: "Computer: ", clipboard: "clipboard: ",
    pairMsg: "Codice: {code}  (valido fino alle {until})\nSul dispositivo da accoppiare (tablet o altro PC): inserisci il codice, oppure scansiona il QR.",
    needPc: "Inserisci indirizzo e codice del PC.",
    connecting: "Collegamento a {addr}…", pcAdded: "PC collegato: {name}",
    confirmPc: "Scollegare {name}?", pcRemoved: "PC rimosso: {name}",
    confirmDev: "Dimenticare {name}?", devRemoved: "Dispositivo rimosso: {name}",
    error: "Errore: {msg}",
    btActive: "Bluetooth attivo per 5 minuti.\nSul tablet: Impostazioni → Bluetooth → {name} (oppure “Associa Bluetooth” nell’app).",
    serviceSent: "Servizio: {action} inviato.",
    hint: "Suggerimento: copia su un dispositivo e incolla sull'altro. Dal tablet usa “Invia appunti” nella notifica. Se il Wi-Fi manca, il fallback Bluetooth deve essere associato una volta."
  },
  en: {
    sub: "Clipboard shared across your devices.",
    pair: "Pair a device", qr: "Show QR", pause: "Pause", resume: "Resume",
    bt: "Pair Bluetooth…", service: "Restart service",
    pcPaired: "Paired PCs", connectPc: "Connect a PC",
    codePh: "code shown on the other PC", connect: "Connect",
    devices: "Devices", net: "Computers on the network",
    searching: "Searching…", noNet: "No computer found. Enter the address by hand.",
    use: "use", noDevices: "No paired devices.", noPcs: "No connected PC.",
    none: "No device connected", pausedState: "Paused",
    wifiOk: "Connected · Wi-Fi", btOk: "Connected · Bluetooth", off: "Service not running",
    online: "online", offline: "offline", tablet: "tablet", device: "device", forget: "Forget",
    computer: "Computer: ", clipboard: "clipboard: ",
    pairMsg: "Code: {code}  (valid until {until})\nOn the device to pair (tablet or another PC): enter the code, or scan the QR.",
    needPc: "Enter the PC address and code.",
    connecting: "Connecting to {addr}…", pcAdded: "PC connected: {name}",
    confirmPc: "Disconnect {name}?", pcRemoved: "PC removed: {name}",
    confirmDev: "Forget {name}?", devRemoved: "Device removed: {name}",
    error: "Error: {msg}",
    btActive: "Bluetooth active for 5 minutes.\nOn the tablet: Settings → Bluetooth → {name} (or “Pair Bluetooth” in the app).",
    serviceSent: "Service: {action} sent.",
    hint: "Tip: copy on one device and paste on the other. On the tablet use “Send clipboard” in the notification. If Wi-Fi is unavailable, pair Bluetooth once (button above and confirm on the tablet)."
  }
};
const t = (k) => (TEXTS[LANG] && TEXTS[LANG][k]) || TEXTS.en[k] || k;
const tf = (k, vars) => {
  let s = t(k);
  for (const [key, value] of Object.entries(vars || {})) s = s.split('{' + key + '}').join(value);
  return s;
};
document.querySelectorAll('[data-i18n]').forEach(el => { el.textContent = t(el.dataset.i18n); });
document.querySelectorAll('[data-i18n-ph]').forEach(el => { el.placeholder = t(el.dataset.i18nPh); });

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
  if (s.paused) return ['gray', t('pausedState')];
  if (online.length === 0) return ['gray', t('none')];
  if (online.some(p => p.transport === 'bt')) return ['blue', t('btOk')];
  return ['green', t('wifiOk')];
}

async function refresh() {
  try {
    const s = await getJSON('/api/status');
    const [color, label] = stateInfo(s);
    document.getElementById('dot').className = 'dot ' + color;
    document.getElementById('state').textContent = label;
    document.getElementById('backend').textContent = s.backend ? (t('clipboard') + s.backend) : '';
    document.getElementById('detail').textContent = t('computer') + (s.name || '—') + ' · ' + (s.device_id || '');
    document.getElementById('pauseBtn').textContent = s.paused ? t('resume') : t('pause');
    document.getElementById('pauseBtn').dataset.paused = s.paused ? '1' : '0';
    const devices = s.peers || [];
    const isPC = (p) => p.platform && p.platform !== 'android';
    renderDevices(devices.filter(p => !isPC(p)));
    const pcs = (s.pc_peers || []).map(p => ({ ...p, fromDevice: false }));
    for (const p of devices.filter(isPC)) pcs.push({ ...p, fromDevice: true });
    renderPCs(pcs);
  } catch (e) {
    document.getElementById('state').textContent = t('off');
    document.getElementById('dot').className = 'dot red';
  }
}

function renderDevices(peers) {
  const box = document.getElementById('peers');
  box.innerHTML = '';
  if (peers.length === 0) {
    box.innerHTML = '<div class="muted" style="padding-top:10px">' + t('noDevices') + '</div>';
    return;
  }
  for (const p of peers) {
    const kind = p.platform === 'android' ? t('tablet') : (p.platform || t('device'));
    const transport = p.online ? (p.transport === 'bt' ? ' · Bluetooth' : ' · Wi-Fi') : '';
    const div = document.createElement('div');
    div.className = 'peer';
    div.innerHTML = '<div><strong></strong><div class="muted"></div></div>';
    div.querySelector('strong').textContent = p.name;
    div.querySelector('.muted').textContent = (p.online ? t('online') : t('offline')) + transport + ' · ' + kind + ' · ' + p.id;
    const b = document.createElement('button');
    b.className = 'danger';
    b.textContent = t('forget');
    b.onclick = () => forget(p.id, p.name);
    div.appendChild(b);
    box.appendChild(div);
  }
}

function renderPCs(pcs) {
  const box = document.getElementById('pcs');
  box.innerHTML = '';
  if (pcs.length === 0) {
    box.innerHTML = '<div class="muted" style="padding-top:10px">' + t('noPcs') + '</div>';
    return;
  }
  for (const p of pcs) {
    const platform = p.platform && p.platform !== 'android' ? ' · ' + p.platform : '';
    const where = p.fromDevice ? '' : (p.addr ? ' · ' + p.addr : '');
    const div = document.createElement('div');
    div.className = 'peer';
    div.innerHTML = '<div><strong></strong><div class="muted"></div></div>';
    div.querySelector('strong').textContent = p.name;
    div.querySelector('.muted').textContent = (p.online ? t('online') : t('offline')) + where + platform + ' · ' + p.id;
    const b = document.createElement('button');
    b.className = 'danger';
    b.textContent = t('forget');
    b.onclick = () => p.fromDevice ? forget(p.id, p.name) : pcRemove(p.id, p.name);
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
      box.innerHTML = '<div class="muted" style="padding-top:10px">' + t('noNet') + '</div>';
      return;
    }
    for (const h of hubs) {
      const div = document.createElement('div');
      div.className = 'found';
      div.innerHTML = '<div><strong></strong><div class="muted"></div></div><span class="muted"></span>';
      div.querySelector('strong').textContent = h.name;
      div.querySelector('.muted').textContent = h.addr + (h.platform ? ' · ' + h.platform : '');
      div.querySelector('span').textContent = t('use');
      div.onclick = () => { document.getElementById('pcAddr').value = h.addr; document.getElementById('pcCode').focus(); };
      box.appendChild(div);
    }
  } catch (e) {
    /* keep the previous list */
  }
}

async function pair() {
  try {
    const r = await api('/api/pair');
    lastCode = r.code;
    out(tf('pairMsg', {code: r.code, until: r.until}));
    document.getElementById('qrBtn').style.display = '';
    document.getElementById('qrWrap').style.display = 'none';
  } catch (e) { out(tf('error', {msg: e.message})); }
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
  if (!addr || !code) { out(t('needPc')); return; }
  out(tf('connecting', {addr: addr}));
  try {
    const peer = await api('/api/pc-add', 'addr=' + encodeURIComponent(addr) + '&code=' + encodeURIComponent(code));
    out(tf('pcAdded', {name: peer.name || addr}));
    document.getElementById('pcCode').value = '';
    refresh();
  } catch (e) { out(tf('error', {msg: e.message})); }
}

async function pcRemove(id, name) {
  if (!confirm(tf('confirmPc', {name: name}))) return;
  try { await api('/api/pc-remove', 'id=' + encodeURIComponent(id)); out(tf('pcRemoved', {name: name})); refresh(); }
  catch (e) { out(tf('error', {msg: e.message})); }
}

async function forget(id, name) {
  if (!confirm(tf('confirmDev', {name: name}))) return;
  try { await api('/api/forget', 'id=' + encodeURIComponent(id)); out(tf('devRemoved', {name: name})); refresh(); }
  catch (e) { out(tf('error', {msg: e.message})); }
}

async function togglePause() {
  const paused = document.getElementById('pauseBtn').dataset.paused === '1' ? '0' : '1';
  try { await api('/api/pause', 'paused=' + paused); refresh(); }
  catch (e) { out(tf('error', {msg: e.message})); }
}

async function btPair() {
  try { await api('/api/bt-pair'); out(tf('btActive', {name: DEVICE_NAME})); }
  catch (e) { out(tf('error', {msg: e.message})); }
}

async function service(action) {
  try { await api('/api/service', 'action=' + action); out(tf('serviceSent', {action: action})); }
  catch (e) { out(tf('error', {msg: e.message})); }
}

refresh();
refreshFound();
setInterval(refresh, 2000);
setInterval(refreshFound, 5000);
</script>
</body>
</html>
`
