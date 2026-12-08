#!/usr/bin/env bash
# Build and install localcommd as a systemd user service.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
BIN_DIR="${HOME}/.local/bin"
UNIT_DIR="${HOME}/.config/systemd/user"
DOC_DIR="${HOME}/.local/share/localcomm"

mkdir -p "$BIN_DIR" "$UNIT_DIR" "$DOC_DIR"

echo "==> build localcommd"
(cd "$ROOT/linux" && go build -o "$BIN_DIR/localcommd" ./cmd/localcommd)

echo "==> install systemd user unit"
cp "$ROOT/linux/contrib/localcomm.service" "$UNIT_DIR/localcomm.service"
cp "$ROOT/README.md" "$DOC_DIR/README.md"

# Make sure the user manager knows the graphical session variables.
systemctl --user import-environment WAYLAND_DISPLAY DISPLAY XDG_CURRENT_DESKTOP DBUS_SESSION_BUS_ADDRESS 2>/dev/null || true

systemctl --user daemon-reload
systemctl --user enable --now localcomm.service

echo
echo "Installato. Comandi utili:"
echo "  systemctl --user status localcomm"
echo "  journalctl --user -u localcomm -f"
echo "  localcommd pair"
echo
echo "Se usi un firewall, apri la porta 45870/tcp (es. sudo ufw allow 45870/tcp)."
echo "Su GNOME/KDE l'avvio automatico del servizio richiede che le variabili"
echo "WAYLAND_DISPLAY/DISPLAY siano importate nel systemd utente (vedi sopra)."
