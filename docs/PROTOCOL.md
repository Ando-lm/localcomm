# Localcomm wire protocol v1

Localcomm is peer-to-peer inside the local network. The desktop acts as a hub:
every Android device connects to it and clips are fanned out to the others.

## Transport

### LAN (default)

- **TCP + TLS 1.3**, default port `45870`.
- The daemon generates a self-signed **ECDSA P-256** certificate on first run
  (`~/.config/localcomm/identity/`). ECDSA is used instead of Ed25519 because
  Android's BoringSSL rejects Ed25519 server certificates in the TLS handshake.
- The client **pins the SHA-256 fingerprint** of the certificate:
  - learned at pairing, from the TLS session itself;
  - verified on every later connection.

### Bluetooth

- **RFCOMM/SPP**, standard UUID `00001101-0000-1000-8000-00805F9B34FB`.
- The same 4-byte length prefixed JSON frames are used; the application level
  handshake (`hello` with HMAC-SHA256) is identical.
- The daemon registers the SPP profile with BlueZ and exposes the adapter for
  pairing on demand (`localcommd bt-pair`); a built-in BlueZ agent accepts the
  OS pairing. Clip access still requires the Localcomm shared secret.
- The RFCOMM link itself is encrypted by the OS when the two devices are
  bonded.
- The client learns the desktop Bluetooth address from the `paired`/`welcome`
  messages (`bt_addr`) and falls back to it when the LAN is unavailable.
- Frames are **4-byte big-endian length + UTF-8 JSON**, maximum 32 MiB.

## Pairing

The user runs `localcommd pair` on the desktop, which opens a 2 minute window
and prints a 9 character code (alphabet without `0/O/1/I/L/U`).
The code **never travels on the wire**.

```
C -> S  {"t":"pair","proto":1,"device_id":...,"name":...,"nonce":b64,
         "proof":b64,"secret_enc":b64}

        proof      = HMAC-SHA256(code, "client" || 0x00 || device_id || 0x00 || nonce)
        key        = PBKDF2-HMAC-SHA256(code, salt = nonce, 100000, 32)
        secret_enc = AES-256-GCM(key, secret[32], aad = nonce)   // iv || ciphertext

S -> C  {"t":"paired","ok":true,"server_id":...,"server_name":...,
         "fingerprint":hex,"nonce":b64,"proof":b64}

        proof = HMAC-SHA256(code, "server" || 0x00 || device_id || 0x00 || nonce)
```

The client verifies the server proof (so a wrong code fails on both sides),
then stores `secret`, `server_id` and the fingerprint observed on the TLS
session. Pairing is rejected after 5 attempts or when the window expires.

### Why this shape

The code never leaves the device, the shared secret is encrypted with a key
derived from the code, and both sides prove knowledge of the code. A passive
observer learns nothing. An active man-in-the-middle that relays the handshake
does not learn the secret, but for full protection against an attacker able to
spoof mDNS *during* pairing, compare the fingerprint shown by `localcommd
status` with the one stored by the app once. After pairing, the pinned
fingerprint makes later connections immune.

## Session

```
C -> S  {"t":"hello","proto":1,"device_id":...,"nonce":b64,"proof":b64}
        proof = HMAC-SHA256(secret, "hello" || 0x00 || device_id || 0x00 || nonce)

S -> C  {"t":"welcome","server_id":...,"server_name":...,"nonce":b64,"proof":b64}
        proof = HMAC-SHA256(secret, "welcome" || 0x00 || device_id || 0x00 || nonce)
```

Both sides verify the other's proof. Nonces are 32 random bytes, base64.

## Clips

```json
{"t":"clip","id":"<random hex>","origin":"lc_...","kind":"text","text":"..."}
{"t":"clip","id":"<random hex>","origin":"lc_...","kind":"image",
 "mime":"image/png","size":123456,"data":"<base64>"}
{"t":"ack","id":"<random hex>"}
{"t":"ping"}
{"t":"pong"}
{"t":"error","error":"..."}
```

Rules:

- `origin` is the device id of the device that copied the content.
- A receiver **never re-broadcasts** a clip it received.
- The hub forwards each clip to every connected peer except the sender and the
  origin.
- Duplicate `id`s are dropped (bounded set of 1024 ids), which makes relayed
  clips and reconnections harmless.
- The last clip seen by the hub is replayed to a device when it connects, so
  copying on the desktop and then opening the tablet works immediately.
- Limits: **text 1 MiB**, **image 16 MiB**, frame 32 MiB.
- Images are sent as base64 inside JSON for simplicity; the wire is TLS, so no
  extra confidentiality layer is needed.

## Keepalive and reconnection

The client sends `ping` when no data arrived for 20 s and reconnects with
exponential backoff (2 s → 30 s) if nothing is received for 60 s.
