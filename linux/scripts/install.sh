#!/usr/bin/env bash
# Build and install localcommd + localcomm-tray as systemd user services.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
ASSUME_YES=0
[ "${1:-}" = "--yes" ] || [ "${1:-}" = "-y" ] && ASSUME_YES=1
BIN_DIR="${HOME}/.local/bin"
UNIT_DIR="${HOME}/.config/systemd/user"
DOC_DIR="${HOME}/.local/share/localcomm"
DESKTOP_DIR="${HOME}/.config/autostart"

mkdir -p "$BIN_DIR" "$UNIT_DIR" "$DOC_DIR"

echo "==> build localcommd e localcomm-tray"
(cd "$ROOT/linux" && go build -o "$BIN_DIR/localcommd" ./cmd/localcommd)
(cd "$ROOT/linux" && go build -o "$BIN_DIR/localcomm-tray" ./cmd/localcomm-tray)

echo "==> install systemd user units"
cp "$ROOT/linux/contrib/localcomm.service" "$UNIT_DIR/localcomm.service"
cp "$ROOT/linux/contrib/localcomm-tray.service" "$UNIT_DIR/localcomm-tray.service"
cp "$ROOT/README.md" "$DOC_DIR/README.md"

# shellcheck source=common.sh
source "$ROOT/linux/scripts/common.sh"

# Make sure the user manager knows the graphical session variables.
systemctl --user import-environment WAYLAND_DISPLAY DISPLAY XDG_CURRENT_DESKTOP DBUS_SESSION_BUS_ADDRESS 2>/dev/null || true

systemctl --user daemon-reload
systemctl --user enable --now localcomm.service
systemctl --user enable --now localcomm-tray.service

open_firewall
open_panel_prompt

# On desktops that do not pull in graphical-session.target (some GNOME
# setups), fall back to the XDG autostart directory.
if ! systemctl --user is-active --quiet localcomm.service; then
    echo "==> systemd non ha avviato il servizio, uso l'autostart XDG"
    mkdir -p "$DESKTOP_DIR"
    cp "$ROOT/linux/contrib/localcomm.desktop" "$DESKTOP_DIR/localcomm.desktop"
fi

echo
echo "Installato. Comandi utili:"
echo "  systemctl --user status localcomm localcomm-tray"
echo "  journalctl --user -u localcomm -u localcomm-tray -f"
echo "  localcommd pair"
echo
echo "Se usi un firewall, apri la porta 45870/tcp (es. sudo ufw allow 45870/tcp)."
echo "GNOME: l'icona nel tray richiede gnome-shell-extension-appindicator."
echo "KDE: se l'icona finisce nell'area nascosta, trascinala fuori o attivala"
echo "     da Configura il vassoio del sistema -> Voci -> Localcomm."
