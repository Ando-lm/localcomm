# Contribuire

Grazie per l'interesse. Localcomm è un progetto piccolo: keep it simple.

## Struttura

```
linux/
  cmd/localcommd        demone: clipboard, pairing, hub TLS
  cmd/localcomm-tray    icona StatusNotifierItem
  cmd/lctest            client di test del protocollo
  internal/clip         backend clipboard (klipper, wayland, x11)
  internal/server       listener TLS, peer, pairing
  internal/proto        frame JSON, HMAC, cifratura del pairing
  internal/control      socket di controllo (pair/status/pause/forget)
  internal/tray         SNI + dbusmenu + icone
  internal/identity     certificato ECDSA P-256
android/
  app/src/main/java/dev/localcomm/
    service             SyncService (foreground connectedDevice)
    proto               TLS, frame, crypto, pairing
    discovery           mDNS via NsdManager
    clip                scrittura clipboard + ContentProvider immagini
    ui, process, share   attività
docs/                   protocollo, pairing, note MagicOS
```

## Prerequisiti

- Go 1.22+ (`go version`)
- JDK 17 e Android SDK 35 per l'app
- Su Linux: `wl-clipboard` (Wayland) o `xclip` (X11)

## Build e test

```bash
make build          # demone + tray + lctest
make vet            # go vet
make apk            # APK debug (JAVA_HOME su JDK 17)
```

Test end-to-end del protocollo senza tablet:

```bash
cd linux
go build -o bin/localcommd ./cmd/localcommd
go build -o bin/lctest ./cmd/lctest
./bin/localcommd run &
./bin/lctest -mode pair \
  -addr 127.0.0.1:45870 \
  -fp "$(./bin/localcommd status | awk '/fingerprint/{print $2}')" \
  -code "$(./bin/localcommd pair | awk '/Codice/{print $4}')" \
  -text "ciao"
```

## Regole

- `gofmt` e `go vet` devono passare. Il codice Go non usa CGO.
- L'app Android non deve aggiungere dipendenze AndroidX/Compose senza una
  buona ragione: oggi usa solo la piattaforma.
- Il protocollo è documentato in [docs/PROTOCOL.md](docs/PROTOCOL.md): se lo
  cambi, aggiorna il documento e la versione `proto`.
- Non committare segreti, percorsi personali, `local.properties`, APK o
  configurazioni di `~/.config/localcomm`.
- I test su device reale sono importanti: annota modello e versione Android
  nella PR se tocchi il lato Android.

## Sicurezza

Localcomm sincronizza appunti, quindi può contenere dati sensibili. Per
problemi di sicurezza **non aprire una issue pubblica**: vedi
[SECURITY.md](SECURITY.md).

## Pull request

1. Un cambiamento per PR.
2. Descrivi il problema e come lo hai verificato (comandi, log, device).
3. Se aggiungi un backend o un trasporto, aggiorna README e docs.
