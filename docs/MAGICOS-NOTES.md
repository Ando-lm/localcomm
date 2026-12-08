# Note su HONOR MagicOS (verificate su HONOR HEY3-W00, Android 16)

Queste note vengono da test reali sul dispositivo, non da documentazione.

## Cosa funziona

- `com.android.shell` ha `READ_CLIPBOARD_IN_BACKGROUND: granted=true` anche su
  MagicOS: Shizuku (uid 2000) può quindi leggere il clipboard in background.
- Le immagini sul clipboard sono esposte come `content://` URI e i byte sono
  leggibili dallo shell con `content read` (testato: 279 KB da un FileProvider
  di Brave). Serve un `UserService` Shizuku per leggere i byte, perché il grant
  dell'URI finisce sull'uid shell, non sull'app.
- La scrittura del clipboard da background è sempre permessa (Android 10+).

## Cosa non funziona o va gestito

- **HONOR Photos non usa il clipboard di sistema** per copiare le foto: nei log
  `setPrimaryClip` non viene mai chiamato e il clipboard resta vuoto. Le
  immagini dalla Galleria vanno inviate con lo share sheet.
- Il clipboard viene **svuotato** dal sistema in alcune condizioni (schermo
  bloccato / riavvio): non contare sulla persistenza.
- A dispositivo bloccato `getPrimaryClip` restituisce `null` (comportamento
  standard Android): la sync automatica deve saltare i clip a schermo bloccato.
- MagicOS **inietta metadati** nel `ClipData`: una chiave `honor_phone` e uno
  stack trace del chiamante. Vanno ignorati e mai inoltrati.
- `HnClipboardService` applica una policy `mClipboardSensitiveDataCfg=1` e
  logga `would clear secure fields of clipdata`: rispettare sempre
  `ClipDescription.EXTRA_IS_SENSITIVE`.
- La transazione AIDL `hasClipboardText` (codice 9) è **rotta** su questa build
  (`BadParcelableException`): usare `getPrimaryClip` (4), `getPrimaryClipDescription`
  (5) e `hasPrimaryClip` (6).
- L'accesso al clipboard da shell produce il log localizzato
  `Shell sta accedendo agli appunti`: verificare che non diventi un avviso
  visibile all'utente; in tal caso leggere solo sugli eventi di copia.

## Batteria e avvio automatico

MagicOS chiude i servizi in background in modo aggressivo. Impostare:

- Impostazioni → Batteria → **Avvio app** → Localcomm: consenti l'avvio
  automatico.
- Impostazioni → App → Localcomm → Batteria: **Non ottimizzare**.

## Servizio in primo piano

Il servizio usa il tipo `connectedDevice`, non `dataSync`: su Android 15+
`dataSync` ha un limite di 6 ore ogni 24 e non è avviabile al boot.
`connectedDevice` non ha limiti e richiede solo `CHANGE_NETWORK_STATE`
(permesso normale, concesso automaticamente).
