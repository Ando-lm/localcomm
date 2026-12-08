#!/usr/bin/env bash
# Installer for the prebuilt release tarball (no Go required).
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ASSUME_YES=0
[ "${1:-}" = "--yes" ] || [ "${1:-}" = "-y" ] && ASSUME_YES=1
BIN_DIR="${HOME}/.local/bin"
UNIT_DIR="${HOME}/.config/systemd/user"

if [ ! -x "$HERE/bin/localcommd" ] || [ ! -x "$HERE/bin/localcomm-tray" ]; then
    echo "errore: esegui questo script dalla cartella estratta del tarball" >&2
    exit 1
fi

echo "==> installo i binari in $BIN_DIR"
mkdir -p "$BIN_DIR" "$UNIT_DIR"
install -m 0755 "$HERE/bin/localcommd" "$BIN_DIR/localcommd"
install -m 0755 "$HERE/bin/localcomm-tray" "$BIN_DIR/localcomm-tray"

echo "==> installo i servizi utente"
install -m 0644 "$HERE/contrib/localcomm.service" "$UNIT_DIR/localcomm.service"
install -m 0644 "$HERE/contrib/localcomm-tray.service" "$UNIT_DIR/localcomm-tray.service"

# Clipboard toolchain check (not fatal: the daemon can still run).
if ! command -v wl-paste >/dev/null 2>&1 && ! command -v xclip >/dev/null 2>&1; then
    echo "ATTENZIONE: installa wl-clipboard (Wayland) oppure xclip (X11)." >&2
fi
if ! command -v notify-send >/dev/null 2>&1; then
    echo "nota: notify-send assente, le notifiche del tray saranno silenziose." >&2
fi
if ! command -v xdg-open >/dev/null 2>&1; then
    echo "nota: xdg-open assente, il clic sull'icona non aprirà il pannello." >&2
fi

if command -v systemctl >/dev/null 2>&1 && systemctl --user show-environment >/dev/null 2>&1; then
    systemctl --user import-environment WAYLAND_DISPLAY DISPLAY XDG_CURRENT_DESKTOP DBUS_SESSION_BUS_ADDRESS 2>/dev/null || true
    systemctl --user daemon-reload
    systemctl --user enable --now localcomm.service localcomm-tray.service
    echo
    echo "Servizi attivi. Comandi utili:"
    echo "  systemctl --user status localcomm localcomm-tray"
    echo "  journalctl --user -u localcomm -u localcomm-tray -f"
else
    echo "systemd utente non disponibile: avvia manualmente:"
    echo "  $BIN_DIR/localcommd run"
    echo "  $BIN_DIR/localcomm-tray"
fi

# shellcheck source=common.sh
source "$HERE/common.sh"
open_firewall
open_panel_prompt

echo
echo "Accoppiamento:  clicca sull'icona di Localcomm nel tray → Accoppia dispositivo"
echo "                (oppure: localcommd pair)"
echo "Firewall:      porta ${PORT}/tcp"
echo "GNOME:         serve gnome-shell-extension-appindicator per l'icona nel tray."
echo "KDE:           se l'icona è nascosta, trascinala fuori dal vassoio."
