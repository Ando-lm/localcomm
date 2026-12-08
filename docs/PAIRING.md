# Accoppiamento

Serve una sola volta per dispositivo.

## 1. Avvia il demone sul PC

```bash
localcommd run
```

(oppure `systemctl --user start localcomm` se hai installato il servizio)

## 2. Genera il codice

In un altro terminale:

```bash
localcommd pair
```

Oppure, se hai l'icona nel tray: tasto destro sull'icona → **Accoppia
dispositivo…** (il codice appare in una notifica).

Compare un codice di 9 caratteri, valido 2 minuti:

```
  Codice di accoppiamento:  K7F2QM9XT
  Valido fino alle:         18:42:10
```

## 3. Accoppia il tablet

1. Apri **Localcomm** sul tablet.
2. Tocca **Accoppia un computer**.
3. Il tablet cerca i computer sulla rete: tocca quello giusto.
   In alternativa inserisci a mano `IP:porta` (es. `192.168.1.99:45870`).
4. Inserisci il codice e tocca **Accoppia**.

Il codice contiene solo lettere maiuscole e cifre, senza caratteri ambigui
(`0/O`, `1/I/L`, `U`).

## Verifica

```bash
localcommd status
```

mostra i dispositivi accoppiati e se sono online.

## Se non funziona

- **Stessa rete**: PC e tablet devono essere sulla stessa LAN (non una rete
  ospiti con isolamento client).
- **Firewall**: apri la porta TCP 45870.
  - ufw: `sudo ufw allow 45870/tcp`
  - firewalld: `sudo firewall-cmd --add-port=45870/tcp --permanent && sudo firewall-cmd --reload`
- **mDNS bloccato**: inserisci l'indirizzo a mano (l'IP del PC si vede con
  `localcommd status` o `ip -4 addr`).
- **Codice scaduto**: rigeneralo con `localcommd pair`.
- **MagicOS / HyperOS / One UI**: disattiva l'ottimizzazione batteria per
  Localcomm e abilita l'avvio automatico, altrimenti il sistema chiude il
  servizio.
