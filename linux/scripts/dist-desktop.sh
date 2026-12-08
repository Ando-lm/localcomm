#!/usr/bin/env bash
# Build self-contained desktop packages for Windows and macOS.
#
#   ./linux/scripts/dist-desktop.sh [version]
#
# Windows is cross-compiled on any host. The macOS .app is only produced when
# the script runs on macOS, because fyne.io/systray needs cgo there.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
VERSION="${1:-0.2.1}"
DIST="$ROOT/dist"
mkdir -p "$DIST"
cd "$ROOT/linux"

# pack <archive path> <entry name>: zip a directory of $DIST, with or without
# the zip(1) tool (macOS and most Linux have it; keep a python fallback).
pack() {
    local out="$1" entry="$2"
    if command -v zip >/dev/null 2>&1; then
        (cd "$DIST" && rm -f "$(basename "$out")" && zip -qry "$(basename "$out")" "$entry")
    else
        python3 - "$DIST" "$out" "$entry" <<'PY'
import os, shutil, sys
dist, out, entry = sys.argv[1], sys.argv[2], sys.argv[3]
base = out[:-4] if out.endswith(".zip") else out
shutil.make_archive(base, "zip", root_dir=dist, base_dir=entry)
PY
    fi
}

# sha <file>: portable sha256 sidecar.
sha() {
    local f="$1"
    if command -v sha256sum >/dev/null 2>&1; then
        (cd "$DIST" && sha256sum "$(basename "$f")" > "$(basename "$f").sha256")
    else
        (cd "$DIST" && shasum -a 256 "$(basename "$f")" > "$(basename "$f").sha256")
    fi
}

echo "==> Windows (amd64)"
WIN="$DIST/localcomm-desktop-$VERSION-windows-amd64"
rm -rf "$WIN"; mkdir -p "$WIN"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
    go build -trimpath -ldflags "-s -w -H windowsgui" \
    -o "$WIN/localcomm-desktop.exe" ./cmd/localcomm-desktop
cat > "$WIN/LEGGIMI.txt" <<'TXT'
Localcomm per Windows
=====================

Avvio
-----
1. Doppio clic su localcomm-desktop.exe.
   Se SmartScreen avvisa: "Ulteriori informazioni" -> "Esegui comunque".
2. Se Windows chiede l'accesso alla rete: Consenti (rete privata).
3. L'icona di Localcomm compare nell'area di notifica (accanto all'orologio,
   eventualmente sotto la freccia ^). Tasto destro -> "Apri pannello".

Accoppiare un dispositivo
-------------------------
1. Tasto destro sull'icona -> "Accoppia dispositivo..." (apre il pannello).
2. Premi "Accoppia dispositivo" e copia il codice di 9 caratteri.
3. Sul tablet Android: apri Localcomm -> "Accoppia un computer" e inserisci
   il codice (il PC deve essere raggiungibile sulla stessa rete).
4. Da un altro PC Linux con localcommd installato:
     localcommd peer-add <IP-del-Windows>:45870 <codice>

Il menu dell'icona permette anche di mettere in pausa la sincronizzazione e
di attivare l'avvio automatico all'accesso.

Dati e log
----------
Configurazione: %AppData%\localcomm
Log:            %AppData%\localcomm\desktop.log
TXT
pack "$DIST/localcomm-desktop-$VERSION-windows-amd64.zip" "$(basename "$WIN")"
sha "$DIST/localcomm-desktop-$VERSION-windows-amd64.zip"
echo "    $DIST/localcomm-desktop-$VERSION-windows-amd64.zip"

if [ "$(uname -s)" = "Darwin" ]; then
    echo "==> macOS (arm64)"
    APP="$DIST/Localcomm.app"
    rm -rf "$APP"; mkdir -p "$APP/Contents/MacOS"
    CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 \
        go build -trimpath -ldflags "-s -w" \
        -o "$APP/Contents/MacOS/localcomm-desktop" ./cmd/localcomm-desktop
    cat > "$APP/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleExecutable</key><string>localcomm-desktop</string>
  <key>CFBundleIdentifier</key><string>dev.localcomm.app</string>
  <key>CFBundleName</key><string>Localcomm</string>
  <key>CFBundleDisplayName</key><string>Localcomm</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>$VERSION</string>
  <key>CFBundleVersion</key><string>$VERSION</string>
  <key>LSMinimumSystemVersion</key><string>11.0</string>
  <key>LSUIElement</key><true/>
  <key>NSHighResolutionCapable</key><true/>
  <key>NSLocalNetworkUsageDescription</key>
  <string>Localcomm usa la rete locale per trovare e collegare i tuoi PC e il tablet.</string>
  <key>NSBluetoothAlwaysUsageDescription</key>
  <string>Localcomm usa il Bluetooth per sincronizzare gli appunti quando il Wi-Fi non è disponibile.</string>
  <key>NSBluetoothPeripheralUsageDescription</key>
  <string>Localcomm usa il Bluetooth per sincronizzare gli appunti quando il Wi-Fi non è disponibile.</string>
  <key>NSBonjourServices</key>
  <array>
    <string>_localcomm._tcp</string>
  </array>
</dict>
</plist>
PLIST
    # Code signature. Set LOCALCOMM_CODESIGN_IDENTITY (and optionally
    # LOCALCOMM_CODESIGN_KEYCHAIN) to sign with a stable self-signed
    # certificate, so macOS keeps the Local Network permission across builds.
    # Without it, an ad-hoc signature is used.
    if [ -n "${LOCALCOMM_CODESIGN_IDENTITY:-}" ]; then
        KEYCHAIN_ARG=""
        if [ -n "${LOCALCOMM_CODESIGN_KEYCHAIN:-}" ]; then
            KEYCHAIN_ARG="--keychain ${LOCALCOMM_CODESIGN_KEYCHAIN}"
        fi
        codesign --force --deep --sign "${LOCALCOMM_CODESIGN_IDENTITY}" $KEYCHAIN_ARG "$APP" >/dev/null 2>&1 || true
    else
        codesign --force --deep --sign - "$APP" >/dev/null 2>&1 || true
    fi
    pack "$DIST/localcomm-desktop-$VERSION-macos-arm64.zip" "Localcomm.app"
    sha "$DIST/localcomm-desktop-$VERSION-macos-arm64.zip"

    # DMG with the usual drag-to-Applications layout.
    STAGE="$DIST/dmg"
    rm -rf "$STAGE"; mkdir -p "$STAGE"
    cp -R "$APP" "$STAGE/"
    ln -s /Applications "$STAGE/Applications"
    rm -f "$DIST/localcomm-desktop-$VERSION-macos-arm64.dmg"
    hdiutil create -volname "Localcomm" -srcfolder "$STAGE" -ov -format UDZO \
        "$DIST/localcomm-desktop-$VERSION-macos-arm64.dmg" >/dev/null
    rm -rf "$STAGE"
    sha "$DIST/localcomm-desktop-$VERSION-macos-arm64.dmg"
    echo "    $DIST/localcomm-desktop-$VERSION-macos-arm64.dmg"
    echo "    $DIST/localcomm-desktop-$VERSION-macos-arm64.zip"
else
    echo "==> macOS saltato (serve un host macOS per la tray cgo)"
fi

echo
echo "Fatto. Distribuisci i pacchetti in $DIST/"
