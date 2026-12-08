#!/usr/bin/env bash
# Remove Localcomm user services and binaries. Configuration is kept unless
# --purge is passed.
set -euo pipefail

PURGE=0
[ "${1:-}" = "--purge" ] && PURGE=1

if command -v systemctl >/dev/null 2>&1; then
    systemctl --user disable --now localcomm-tray.service localcomm.service 2>/dev/null || true
fi

rm -f "${HOME}/.local/bin/localcommd" "${HOME}/.local/bin/localcomm-tray"
rm -f "${HOME}/.config/systemd/user/localcomm.service" "${HOME}/.config/systemd/user/localcomm-tray.service"
rm -f "${HOME}/.config/autostart/localcomm.desktop"

if command -v systemctl >/dev/null 2>&1; then
    systemctl --user daemon-reload 2>/dev/null || true
fi

if [ "$PURGE" -eq 1 ]; then
    rm -rf "${HOME}/.config/localcomm"
    echo "Rimossi binari, servizi e configurazione."
else
    echo "Rimossi binari e servizi. Configurazione mantenuta in ~/.config/localcomm."
    echo "Usa ./uninstall.sh --purge per rimuoverla."
fi
