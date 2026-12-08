---
name: Bug report
about: Qualcosa non funziona
title: "[bug] "
labels: bug
---

## Cosa succede

<!-- descrizione breve -->

## Passi per riprodurre

1.
2.
3.

## Ambiente

- Localcomm: <!-- commit o versione -->
- Linux: <!-- distro, versione -->
- Desktop/compositor: <!-- es. KDE Plasma 6.4, Wayland / GNOME 47 Wayland -->
- Backend clipboard: <!-- output di `localcommd status` -->
- Android: <!-- modello, versione, ROM (es. HONOR MagicOS 10 = Android 16) -->

## Log

```
localcommd status
journalctl --user -u localcomm -n 50 --no-pager
```

Per l'app: `adb logcat -s Localcomm`.
