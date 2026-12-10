# Localcomm

[![CI](https://github.com/Ando-lm/localcomm/actions/workflows/ci.yml/badge.svg)](https://github.com/Ando-lm/localcomm/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

Condivisione degli appunti tra **Linux** e **Android** senza cloud, senza
account e senza aprire l'app ogni volta.

- **Linux → Android è automatico**: copi sul PC e il contenuto è già nel
  clipboard del telefono. Fai long-press → Incolla, come su iPhone/Mac.
- **Android → Linux**: seleziona il testo e tocca **Invia a Linux** nel menu di
  selezione, oppure usa **Condividi**. (La modalità completamente automatica
  con Shizuku è la prossima fase.)
- Testo e immagini, connessione cifrata TLS 1.3, scoperta mDNS, pairing con
  codice monouso.

```
┌──────────────────────── Linux ────────────────────────┐
│  wl-clipboard / xclip / Klipper                       │
│        ⇅                                              │
│  localcommd (Go)  ── mDNS ── TLS 1.3 ── hub multi-peer│
│  localcomm-tray (icona di stato SNI)                 │
└──────────────────────────┬────────────────────────────┘
                           │  LAN
┌──────────────────────────┴─────────────────── Android ─┐
│  SyncService (foreground connectedDevice)              │
│  ClipboardManager (scrittura sempre permessa)          │
│  PROCESS_TEXT + share sheet (invio manuale)            │
└────────────────────────────────────────────────────────┘
```

## Stato

| Componente | Stato |
|---|---|
| Demone Linux (Go, Wayland/X11/Klipper) | ✅ funzionante |
| Sync testo e immagini L→A | ✅ |
| A→L: azione **Invia appunti** (senza Shizuku) | ✅ |
| A→L: PROCESS_TEXT / share | ✅ |
| Fallback Bluetooth (RFCOMM/SPP) | ✅ |
| Lista multi-PC con preferito e failover | ✅ |
| Peer PC ↔ PC | ✅ |
| Pairing con codice + TLS pinnato | ✅ |
| mDNS multi-dispositivo | ✅ |
| Icona di stato nel tray (SNI) | ✅ |
| Pannello di controllo locale (browser) | ✅ |
| Notifica e icona launcher colorate su Android | ✅ |
| Shizuku (A→L automatico) | 🔜 fase 3 |

## Screenshot

| App Android | Notifica |
|---|---|
| ![App Android](docs/screenshots/android.png) | ![Notifica](docs/screenshots/android-notification.png) |

| Stati dell'icona (Linux) |
|---|
| ![Icone](docs/screenshots/tray-states.png) |

## Struttura

```
Localcomm/
├── linux/        codice Go condiviso: demone (localcommd), tray, app desktop Windows/macOS
│                 (cmd/localcomm-desktop con file clipboard_windows/darwin, tray_systray),
│                 client di test (lctest)
├── android/      app Kotlin (QR, multi-PC, trasporto LAN/Bluetooth)
├── packaging/    installer Windows (Inno Setup), PKGBUILD
├── docs/         PROTOCOL.md, PAIRING.md, MAGICOS-NOTES.md
└── Makefile

Le build per Windows e macOS non hanno cartelle separate: sono lo stesso
modulo Go in `linux/` con file selezionati dai build tag. I binari pronti
sono nelle **Release** (`localcomm-desktop-...-windows-amd64.zip`,
`Localcomm-Setup-...exe`, `...-macos-arm64.dmg`).
```

## Installazione

### Linux

Requisiti: Go 1.22+, `wl-clipboard` (Wayland) oppure `xclip` (X11).

```bash
cd linux
go build -o bin/localcommd ./cmd/localcommd
go build -o bin/localcomm-tray ./cmd/localcomm-tray
./bin/localcommd run
```

Per installare demone e icona come servizi utente:

```bash
./linux/scripts/install.sh
```

### Dalla release (nessun Go richiesto)

Scarica `localcomm-<versione>-linux-amd64.tar.gz` dalla pagina
[Releases](https://github.com/Ando-lm/localcomm/releases), poi:

```bash
tar xzf localcomm-0.2.2-linux-amd64.tar.gz
cd localcomm-0.2.2-linux-amd64
./install.sh
```

Il tarball contiene i binari **statici** (`localcommd`, `localcomm-tray`),
i servizi systemd utente, `install.sh` e `uninstall.sh`. Su ARM usa
`linux-arm64`.

### Arch / CachyOS (PKGBUILD)

```bash
git clone https://github.com/Ando-lm/localcomm
cd localcomm/packaging
makepkg -si
```

Installa in `/usr/bin` con i servizi utente in `/usr/lib/systemd/user`.
Dopo l'installazione abilita le unit:

```bash
systemctl --user daemon-reload
systemctl --user enable --now localcomm.service localcomm-tray.service
```

Se hai già compilato in precedenza, pulisci la cache dei sorgenti prima di
ricompilare: `rm -rf packaging/src packaging/pkg` oppure `makepkg -C`.

Il tray usa **StatusNotifierItem**, lo standard cross-desktop:

- **KDE Plasma**: supportato nativamente.
- **GNOME**: serve l'estensione [AppIndicator](https://extensions.gnome.org/extension/615/appindicator-support/)
  (`gnome-shell-extension-appindicator`). Senza estensione il demone funziona
  comunque, ma l'icona non è visibile.
- **XFCE, Cinnamon, Budgie, LXQt, Waybar, Sway/Hyprland**: supportati tramite
  i rispettivi plugin SNI.

Se l'icona compare nell'area nascosta del tray, trascinala fuori oppure
attivala da *Configura il vassoio del sistema → Voci → Localcomm*.

Apri la porta se hai un firewall:

```bash
sudo ufw allow 45870/tcp
# oppure
sudo firewall-cmd --add-port=45870/tcp --permanent && sudo firewall-cmd --reload
```

### Android

```bash
cd android
JAVA_HOME=/usr/lib/jvm/java-17-openjdk ./gradlew assembleDebug
adb install -r app/build/outputs/apk/debug/app-debug.apk
```

L'app non usa AndroidX né altre dipendenze: solo la piattaforma Android.

### Windows e macOS (app desktop)

L'app desktop è un **hub completo**: contiene demone, pannello e icona di
notifica, quindi può accoppiarsi direttamente con tablet e altri PC.

- **Windows**: `Localcomm-Setup-<versione>-windows-amd64.exe` (installazione
  per-utente, senza prompt di amministratore) oppure lo zip
  `localcomm-desktop-<versione>-windows-amd64.zip`. Se SmartScreen avvisa,
  scegli *Ulteriori informazioni → Esegui comunque*; al primo avvio consenti
  l'accesso alla rete privata nel firewall.
- **macOS**: `localcomm-desktop-<versione>-macos-arm64.dmg` (trascina
  `Localcomm` in *Applicazioni*) oppure lo zip. L'icona compare nella barra dei
  menu (`LSUIElement`, niente icona nel Dock). Al primo avvio macOS può chiedere
  di consentire le connessioni in ingresso: accetta.

Menu dell'icona: **Stato**, **Accoppia dispositivo…** (apre il pannello),
**Apri pannello**, **Metti in pausa**, **Avvio automatico**, **Esci**. Il colore
dell'icona segue lo stato (grigio = nessun dispositivo, verde = connesso).

Nel pannello:

- **Accoppia dispositivo** genera il codice; **Mostra QR** mostra il QR code con
  indirizzi, fingerprint, codice e MAC Bluetooth del PC;
- la card **Computer sulla rete** elenca gli hub scoperti via mDNS: clicca per
  precompilare l'indirizzo, poi inserisci il codice dell'altro PC e premi
  **Collega**;
- **PC accoppiati** mostra i link PC↔PC con lo stato online e **Dimentica**;
- **Dispositivi** mostra tablet e PC collegati a questo hub.

Dati: `%AppData%\localcomm` su Windows, `~/Library/Application Support/localcomm`
su macOS. Log: `desktop.log` nella stessa cartella.

Per costruire i pacchetti:

```bash
./linux/scripts/dist-desktop.sh 0.2.2
```

Windows viene cross-compilato ovunque; il bundle macOS e il DMG richiedono un
host macOS (la tray usa cgo). L'installer Windows si compila con Inno Setup
(`packaging/localcomm.iss`). La CI produce zip, DMG e installer.

## Uso

1. Avvia il demone: `localcommd run` (o `systemctl --user start localcomm`).
2. Genera un codice: `localcommd pair`.
3. Sul tablet apri **Localcomm** → **Accoppia un computer** → scegli il PC →
   inserisci il codice, oppure tocca **Inquadra QR dal PC** e inquadra il QR
   mostrato nel pannello.
4. Copia su Linux: il testo è già pronto da incollare sul tablet.
5. Dal tablet: copia quello che ti serve, tira giù la notifica e tocca
   **Invia appunti**. In alternativa seleziona il testo → **Invia a Linux**,
   oppure usa **Condividi**.

> Android 10+ vieta la lettura del clipboard in background: un normale
> "Copia" non parte da solo. L'azione **Invia appunti** legge il clipboard
> mentre l'app è in primo piano, quindi funziona senza permessi speciali.
> Con Shizuku (fase 3) l'invio diventerà completamente automatico.

Dettagli in [docs/PAIRING.md](docs/PAIRING.md).

## Più computer

Puoi accoppiare più PC (casa, ufficio, notebook) senza perdere i precedenti:

- la card **COMPUTER** elenca i profili; la **stella** indica il **preferito**;
- **Usa** sposta subito la sincronizzazione su quel PC;
- **Dimentica** rimuove solo quel profilo;
- **Bluetooth** associa il tablet a quel PC (una volta);
- **Inquadra QR** accoppia in un colpo solo indirizzo e codice;
- l'app prova prima il **preferito**, poi gli altri (LAN e poi Bluetooth);
- se il preferito torna raggiungibile mentre sei su un altro PC, l'app **resta**
  su quello attivo e mostra una **notifica “Passa”** per spostarti quando vuoi.

Il clipboard è condiviso con **un PC alla volta**: è la connessione attiva a
ricevere i clip. Il failover scatta se quel PC sparisce.

## PC ↔ PC

Ogni coppia di PC condivide gli appunti in modo **bidirezionale**. Si possono
collegare dal pannello (Windows, macOS, Linux):

1. sul PC che deve accettare: pannello → **Accoppia dispositivo** → codice;
2. sull'altro PC: pannello → card **Computer sulla rete** → scegli il PC (o
   inserisci l'indirizzo) → incolla il codice → **Collega**.

Il codice non è legato al tablet: è un codice usa-e-getta che vale per qualsiasi
dispositivo, tablet o PC.

### Mesh: tutti i PC si parlano

Accoppiando **ogni coppia** (con 3 PC: 3 accoppiamenti) si forma una mesh
completa: ogni PC apre un link diretto con tutti gli altri all'avvio.

- Se un PC è spento, gli altri **continuano a scambiarsi i clip** tra loro.
- Se un link diretto cade ma i due PC sono accesi, il clip passa **via relay**
  da un terzo PC.
- Ogni clip ha un ID stabile e un `origin`: i nodi applicano e inoltrano ogni
  clip **una sola volta**, quindi niente duplicati e niente loop anche con più
  percorsi.
- Il tablet resta un client: per funzionare senza un PC specifico deve avere il
  profilo di ogni PC a cui vuole collegarsi (l'app prova il preferito, poi gli
  altri).

Da terminale (Linux) restano disponibili `localcommd peer-add <ip:porta> <codice>`,
`peer-remove <id>` e la sezione **PC** in `localcommd status`.

I profili PC hanno già i campi riservati per un futuro servizio di presenza
(`account_id`, `device_key`, `endpoints`, `relay_url`).

## Icona nel tray

`localcomm-tray` mostra lo stato senza aprire nulla:

| Icona | Significato |
|---|---|
| 🟩 **verde** | connesso a un dispositivo via Wi-Fi/LAN |
| 🟦 **blu** | connesso via Bluetooth |
| ⬜ **grigia** | nessun dispositivo collegato (o sync in pausa) |
| ❌ **grigia con X rossa** | servizio non attivo |

Clic sinistro: riepilogo dello stato. Clic destro: accoppia un dispositivo
(mostra il codice in una notifica), pausa/riprendi, avvia/riavvia il servizio,
esci.

L'icona è un **StatusNotifierItem**, quindi funziona su KDE, GNOME (con
l'estensione AppIndicator), XFCE, Cinnamon, Budgie, LXQt, Waybar e altri.
Su GNOME senza estensione il demone continua a funzionare: manca solo l'icona.

## Icona su Android

Sul tablet gli stessi colori sono su:

- **notifica persistente**: large icon colorata, accento e testo di stato;
- **barra di stato**: la piccola icona è monocromatica (Android la tinge) ma
  cambia **forma** per stato: clipboard con ✓ (connesso), con — (offline), con
  pausa, con X (errore). Nota: alcune ROM (HONOR) nascondono dalla barra le
  notifiche a importanza LOW, quindi il canale è DEFAULT ma **silenzioso**;
- **icona del launcher**: cambia colore tramite gli alias dell'app. Alcuni
  launcher (HONOR, MIUI) la aggiornano con qualche secondo di ritardo; si può
  disattivare da **Icona in base allo stato** nelle impostazioni dell'app.

Grigio = nessun dispositivo, verde = Wi-Fi, blu = Bluetooth, grigio con X
rossa = servizio non attivo.

## Batteria e risveglio

Puoi **lasciare attiva l'ottimizzazione batteria**: con lo schermo spento
Android sospende la rete (Doze), la connessione cade e al risveglio l'app si
ricollega subito, grazie ai trigger su `SCREEN_ON` / `USER_PRESENT` e sul
ritorno della rete.

Alla riconnessione il PC **reinvia l'ultimo clip**: quello che hai copiato su
Linux mentre il tablet dormiva è già nel clipboard. Si perdono solo gli
eventuali clip intermedi.

L'impostazione che conta davvero su HONOR/MagicOS è **Avvio automatico**: se il
sistema force-stoppa l'app, solo aprirla (o toccare "Invia appunti") la
riavvia. Non serve togliere l'ottimizzazione batteria.

## Bluetooth

Quando il Wi-Fi non c'è, Localcomm usa il Bluetooth (RFCOMM/SPP) con lo stesso
protocollo e lo stesso handshake HMAC del Wi-Fi. L'icona diventa **blu**.

Serve un'associazione Bluetooth di sistema, **una sola volta**:

1. Sul PC: tasto destro sull'icona del tray → **Associa via Bluetooth…**
   (oppure `localcommd bt-pair`, o il pulsante **Associa Bluetooth…** nel
   pannello). Il PC diventa visibile per 5 minuti e accetta automaticamente
   l'associazione.
2. Sul tablet: **Impostazioni → Bluetooth → Abbina nuovo dispositivo →
   CachyOS-QB8**, oppure il pulsante **Associa Bluetooth** nell'app (compare
   la richiesta di sistema: conferma).
3. Da quel momento il fallback è automatico: Wi-Fi preferito, Bluetooth se il
   Wi-Fi manca. Quando il Wi-Fi torna, l'app passa di nuovo a Wi-Fi da sola.

Il pairing Bluetooth è accettato dall'agent integrato nel demone; l'accesso ai
clip resta protetto dal segreto condiviso Localcomm (HMAC), quindi associare un
dispositivo non basta per leggere gli appunti. Il link è cifrato dal sistema
quando i dispositivi sono associati.

## Pannello di controllo

Un **clic sull'icona** nel tray (oppure `localcommd panel`) apre un piccolo
pannello nel browser:

- stato e trasporto (Wi-Fi / Bluetooth);
- **Accoppia dispositivo** (codice);
- **Dimentica** un dispositivo;
- pausa / riprendi;
- **Associa Bluetooth…**;
- riavvia il servizio.

![Pannello](docs/screenshots/panel.png)

Il pannello ascolta solo su `127.0.0.1`, su una porta casuale, e richiede un
token casuale nell'URL. Funziona su qualsiasi desktop, GNOME compreso.

## Disaccoppiare un dispositivo

Lato Linux:

- **clic sull'icona** → pannello → **Dimentica**;
- **CLI**: `localcommd forget <id>` (l'id si vede in `localcommd status`);
- se il menu contestuale del tray è supportato dal desktop:
  tasto destro → **Dimentica &lt;nome&gt;**.

La rimozione chiude subito la connessione e cancella il segreto condiviso.
Se vuoi rimuovere anche l'associazione Bluetooth di sistema, usa le
impostazioni Bluetooth del desktop.

## Comandi

```
localcommd run              avvia il demone
localcommd pair [minuti]    apre una finestra di accoppiamento (default 2)
localcommd status           stato, backend clipboard, dispositivi online
localcommd pause | resume   sospende o riattiva la sincronizzazione
localcommd forget ID        rimuove un dispositivo accoppiato
localcommd bt-pair [minuti] rende il PC visibile via Bluetooth
localcommd peer-add IP:PORTA CODICE  associa un altro PC
localcommd peer-remove ID   rimuove un PC associato
```

## Configurazione

`~/.config/localcomm/config.json`:

```json
{
  "name": "CachyOS",
  "port": 45870,
  "clipboard": "auto",
  "poll_ms": 450,
  "sync_images": true,
  "max_image_mb": 16,
  "peers": []
}
```

`clipboard` accetta `auto`, `wayland`, `x11`, `klipper`.
Con `auto` viene usato Klipper (KDE) come sorgente di eventi e `wl-clipboard`
per leggere/scrivere i contenuti; su altri desktop si usa il polling.

## Sicurezza

- Nessun cloud, nessun account: i dati restano sulla LAN.
- TLS 1.3 con certificato self-signed e **fingerprint pinnato**.
- Il codice di accoppiamento non viaggia mai in chiaro: HMAC + segreto cifrato
  con una chiave derivata dal codice (PBKDF2, 100k iterazioni).
- Finestra di accoppiamento di 2 minuti, massimo 5 tentativi.
- Limiti: testo 1 MiB, immagini 16 MiB.

Dettagli in [docs/PROTOCOL.md](docs/PROTOCOL.md).

## Limiti noti

- **Android 10+** vieta la lettura del clipboard in background alle app normali:
  un normale "Copia" non parte da solo. Usa **Invia appunti** dalla notifica
  (nessun permesso speciale) oppure `PROCESS_TEXT`/share. Con Shizuku l'invio
  diventerà automatico.
- **HONOR Photos** non copia le foto nel clipboard di sistema: usa lo share
  sheet. Vedi [docs/MAGICOS-NOTES.md](docs/MAGICOS-NOTES.md).
- MagicOS/HyperOS/One UI chiudono i servizi in background: abilita
  l'**avvio automatico**; l'ottimizzazione batteria può restare attiva (al
  risveglio l'app si ricollega e riceve l'ultimo clip).
- Il clipboard non viene sincronizzato a dispositivo bloccato (limite Android).
- Il fallback Bluetooth richiede l'associazione di sistema una tantum; con
  alcuni adattatori/ROM SPP può non essere disponibile.
- L'icona del launcher può richiedere qualche secondo per aggiornarsi su alcuni
  launcher OEM.

## Sviluppo

Client di test (utile come riferimento per il protocollo):

```bash
cd linux
go build -o bin/lctest ./cmd/lctest
./bin/lctest -mode pair -addr 127.0.0.1:45870 -fp "$(./bin/localcommd status | awk '/fingerprint/{print $2}')" \
  -code "$(./bin/localcommd pair | awk '/Codice/{print $4}')" -text "ciao"
```

Build:

```bash
make build   # demone + tray
make apk     # APK debug
```

## Licenza

MIT — vedi [LICENSE](LICENSE).
