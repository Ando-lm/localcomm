# Sicurezza

Localcomm sincronizza il contenuto degli appunti tra dispositivi sulla rete
locale. Anche se la connessione è cifrata, trattalo come un canale che può
contenere dati sensibili.

## Segnalare una vulnerabilità

Non aprire una issue pubblica. Usa **GitHub Security Advisories** (tab
*Security* del repository → *Report a vulnerability*) oppure contatta il
maintainer indicato nel repository.

Includi:

- versione di Localcomm (commit o release)
- sistema operativo e desktop (es. KDE Plasma 6.4, Wayland)
- dispositivo Android e versione
- passi per riprodurre e impatto

## Modello di minaccia

- **Rete**: la connessione è TLS 1.3 con certificato self-signed e fingerprint
  pinnato dopo il pairing. Il codice di accoppiamento non viaggia mai in
  chiaro: proof HMAC e segreto cifrato AES-GCM con chiave PBKDF2.
- **Pairing**: finestra di 2 minuti, massimo 5 tentativi, codice monouso a 9
  caratteri. Un MITM attivo che rilancia l'handshake non apprende il segreto,
  ma per protezione completa confronta una volta il fingerprint mostrato da
  `localcommd status` con quello memorizzato dall'app.
- **Dispositivi**: un dispositivo accoppiato può inviare e ricevere clip
  finché il pairing non viene rimosso (`localcommd forget <id>` o pannello →
  Dimentica). Lo stesso vale per i peer PC (`localcommd peer-remove <id>`).
- **Peer PC**: il pairing tra due daemon usa lo stesso codice monouso e lo
  stesso handshake HMAC; il link è TLS 1.3 con fingerprint pinnato.
- **Bluetooth**: il demone registra un agent BlueZ che accetta
  automaticamente l'associazione di sistema; l'autorizzazione vera resta
  l'handshake HMAC con il segreto Localcomm. Il link è cifrato dal sistema
  quando i dispositivi sono associati. Rimuovi l'associazione Bluetooth di
  sistema per revocare anche l'accesso a livello di link.
- **Android**: la lettura del clipboard in background è limitata dal sistema.
  La modalità Shizuku usa l'uid shell: valutane l'impatto prima di attivarla.
- **Locale**: la configurazione e il segreto condiviso stanno in
  `~/.config/localcomm` con permessi `0600`.

## Buone pratiche

- Non accoppiare dispositivi su reti non fidate.
- Rimuovi i dispositivi che non usi più.
- Usa `localcommd pause` quando non vuoi sincronizzare nulla.
- Tieni aggiornati Go, Gradle/AGP e le dipendenze.
