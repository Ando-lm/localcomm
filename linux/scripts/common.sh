#!/usr/bin/env bash
# Shared helpers for the Localcomm installers.

PORT="${LOCALCOMM_PORT:-45870}"

ask_yes() {
    local prompt="$1"
    if [ "${ASSUME_YES:-0}" -eq 1 ]; then
        return 0
    fi
    if [ ! -t 0 ]; then
        return 1
    fi
    local answer
    read -r -p "$prompt [S/n] " answer
    case "$answer" in
        n|N|no|NO) return 1 ;;
        *) return 0 ;;
    esac
}

open_firewall() {
    if command -v ufw >/dev/null 2>&1; then
        if sudo ufw status 2>/dev/null | grep -qE "(^|[^0-9])${PORT}/tcp"; then
            echo "firewall: porta ${PORT}/tcp già aperta (ufw)"
            return 0
        fi
        if ask_yes "Apro la porta ${PORT}/tcp in ufw?"; then
            if sudo ufw allow "${PORT}/tcp" >/dev/null 2>&1; then
                echo "firewall: porta ${PORT}/tcp aperta (ufw)"
            else
                echo "firewall: non sono riuscito ad aprire la porta, fallo a mano:" >&2
                echo "  sudo ufw allow ${PORT}/tcp" >&2
            fi
        fi
        return 0
    fi

    if command -v firewall-cmd >/dev/null 2>&1; then
        if sudo firewall-cmd --query-port="${PORT}/tcp" >/dev/null 2>&1; then
            echo "firewall: porta ${PORT}/tcp già aperta (firewalld)"
            return 0
        fi
        if ask_yes "Apro la porta ${PORT}/tcp in firewalld?"; then
            if sudo firewall-cmd --add-port="${PORT}/tcp" --permanent >/dev/null 2>&1 &&
               sudo firewall-cmd --reload >/dev/null 2>&1; then
                echo "firewall: porta ${PORT}/tcp aperta (firewalld)"
            else
                echo "firewall: non sono riuscito ad aprire la porta, fallo a mano:" >&2
                echo "  sudo firewall-cmd --add-port=${PORT}/tcp --permanent && sudo firewall-cmd --reload" >&2
            fi
        fi
        return 0
    fi

    echo "firewall: nessun ufw/firewalld rilevato. Se serve, apri la porta ${PORT}/tcp."
}

open_panel_prompt() {
    local runtime="${XDG_RUNTIME_DIR:-/run/user/$(id -u)}"
    local file="$runtime/localcomm/panel.url"
    local i
    for i in $(seq 1 12); do
        [ -f "$file" ] && break
        sleep 0.5
    done
    if [ ! -f "$file" ]; then
        echo "pannello: non ancora disponibile; clicca sull'icona di Localcomm nel tray."
        return 0
    fi
    if command -v xdg-open >/dev/null 2>&1; then
        if ask_yes "Apro il pannello per accoppiare il tablet?"; then
            xdg-open "$(cat "$file")" >/dev/null 2>&1 &
        fi
    else
        echo "pannello: apri questo indirizzo nel browser:"
        echo "  $(cat "$file")"
    fi
}
