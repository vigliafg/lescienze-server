# Sicurezza e robustezza

Il progetto è privato e pensato per la rete di casa. Questa pagina elenca
cosa è protetto, cosa resta fuori scope e come esporre il server senza
sorprese.

## Modello di minaccia

- Utenti: famiglia e pochi dispositivi fidati.
- Rete: LAN domestica; accesso da fuori solo tramite Tailscale o VPN.
- Dati: archivio editoriale privato, nessun dato personale.
- Obiettivo: impedire accessi non autenticati e download di massa, non
  resistere a un avversario con accesso fisico al server.

## Autenticazione

- HTTP Basic Auth opzionale (`--user`/`--pass` o `LESCIENZE_USER` /
  `LESCIENZE_PASS`). Su `localhost` è spenta di default.
- Se ascolti su `0.0.0.0`, il server avvisa se non c'è autenticazione.
- Le credenziali vengono confrontate in tempo costante (SHA-256 +
  `subtle.ConstantTimeCompare`).
- In systemd la password sta in `/etc/lescienze.env` (`0600 root`) e non
  compare nella riga di comando né in `ps`.
- **Fuori dalla LAN serve HTTPS**: senza TLS la password Basic viaggia in
  chiaro. Caddy con CA locale o Tailscale Serve (vedi
  [`raspberry-pi.md`](raspberry-pi.md#4-https-e-pwa)).

### HTTPS integrato (consigliato in LAN)

Chrome blocca i download avviati da pagine HTTP: il file resta in
`.crdownload` finché non si sceglie «Mantieni» nel gestore download. Per
evitarlo il binario può servire la stessa applicazione anche in HTTPS:

```bash
./lescienze --host 0.0.0.0 --port 4557 \
  --tls-port 4559 \
  --tls-cert /opt/lescienze/config/tls/server.crt \
  --tls-key  /opt/lescienze/config/tls/server.key
```

- Le **navigazioni del browser** sulla porta HTTP vengono reindirizzate a
  HTTPS (307); le chiamate API, i PDF in streaming e l'app Android
  restano in HTTP.
- Il certificato può essere emesso da una CA locale (OpenSSL o Caddy
  `tls internal`). Il nome/IP del server deve comparire nei SAN.
- Per non vedere avvisi, installa la CA sui dispositivi:
  - Linux/Chrome: `certutil -d sql:$HOME/.pki/nssdb -A -t "C,," -n "Le
    Scienze Local CA" -i config/tls/ca.crt` (pacchetto `libnss3-tools`);
  - Android: Impostazioni → Sicurezza → Crittografia → Installa
    certificato → CA;
  - iOS/iPadOS: installa il profilo e abilita l'attendibilità in
    Impostazioni → Generali → Informazioni → Impostazioni attendibilità
    certificati.
- Chi non può installare la CA può restare su HTTP con `?http=1` (viene
  impostato un cookie) e usare il link «Passa a HTTPS» quando serve
  scaricare.
- Rigenera il certificato se cambia l'indirizzo IP del server.

#### Certificato locale automatico (pacchetti)

Nei pacchetti out-of-the-box c'è `genera-certificato.sh`: crea la CA locale
(10 anni) e il certificato del server (825 giorni) in `tls/`, includendo
`localhost`, il nome host e gli indirizzi IPv4 rilevati nei SAN.

```bash
./genera-certificato.sh
# IP o nomi aggiuntivi:
EXTRA_IPS="192.168.1.50" EXTRA_NAMES="lescienze.local" ./genera-certificato.sh
# Rigenerare dopo un cambio di IP:
./genera-certificato.sh --force
```

`avvia.sh` e `avvia.bat` controllano se `tls/server.crt` e
`tls/server.key` esistono: se ci sono avviano **HTTP + HTTPS**, altrimenti
partono in HTTP e ricordano il comando da eseguire. Non serve modificare
`llm.env`. HTTP resta sempre attivo per l'app Android e le API; le
navigazioni del browser vengono reindirizzate a HTTPS.

Su Windows il launcher rileva il certificato, ma la generazione richiede
OpenSSL (Git for Windows, WSL o la procedura manuale qui sotto).

#### Certificato locale con OpenSSL (procedura manuale)

```bash
mkdir -p tls && cd tls
# CA locale (una volta sola, 10 anni)
openssl req -x509 -newkey rsa:4096 -sha256 -days 3650 -nodes \
  -keyout ca.key -out ca.crt -subj "/CN=Le Scienze Local CA/O=Le Scienze/C=IT" \
  -addext "basicConstraints=critical,CA:TRUE" \
  -addext "keyUsage=critical,keyCertSign,cRLSign"

# Certificato del server: sostituisci l'IP con quello della macchina
cat > san.cnf <<'EOF'
[req]
distinguished_name=dn
req_extensions=req_ext
prompt=no
[dn]
CN=lescienze.local
O=Le Scienze
C=IT
[req_ext]
subjectAltName=@alt
[alt]
DNS.1=lescienze.local
DNS.2=lescienze
IP.1=192.168.1.10
EOF
openssl req -newkey rsa:2048 -nodes -keyout server.key -out server.csr -config san.cnf
openssl x509 -req -in server.csr -CA ca.crt -CAkey ca.key -CAcreateserial \
  -out server.crt -days 825 -sha256 -extfile san.cnf -extensions req_ext
```

Poi avvia con `--tls-port 4559 --tls-cert tls/server.crt --tls-key
tls/server.key` e installa `tls/ca.crt` sui dispositivi.

## Rate limit

```bash
./lescienze --rate-limit 10 ...
# oppure LESCIENZE_RATE_LIMIT=10
```

Token bucket per IP (burst minimo 5, ricarica `N` token al secondo),
attivo su tutte le rotte, autenticazione compresa. Risposta `429` con
`Retry-After: 1` e JSON. `0` (default) disattiva il limite.

Limite noto: dietro un reverse proxy tutti i client arrivano dallo stesso
IP, quindi il limite diventa globale. È accettabile per un server
familiare; per un uso più ampio configura il limite nel proxy.

## URL firmati: perché non ci sono

L'app Android non apre URL PDF nel WebView: scarica il file con il plugin
nativo usando Basic Auth e lo passa a PDF.js come byte. Questo evita
mixed content e CORS e tiene le credenziali fuori dagli URL. Non serve
quindi un token a scadenza. Se in futuro servisse un link condivisibile,
va aggiunto un endpoint che genera URL HMAC con scadenza, senza riusare
la password.

## CORS

Non è abilitato: l'interfaccia è servita dalla stessa origine del server
e l'app Android legge i byte tramite il plugin nativo. Nessun header
`Access-Control-Allow-Origin`, quindi un sito esterno non può leggere le
risposte con le credenziali dell'utente.

## Path traversal e input

- Static: `fs.ValidPath` + `path.Clean`; le rotte sconosciute cadono su
  `index.html`.
- Copertine: solo nomi semplici (`safeName`), nessun separatore.
- Media/ISO: il provider valida i nomi e rifiuta percorsi assoluti o con
  `..` (test in `internal/media/directory_test.go`).
- ID: solo interi positivi; il resto è `404` JSON.
- Parametri di ricerca non validi vengono ignorati, non causano errori.
- Range non valido: `416` con `Content-Range: bytes */dimensione`.
- PDF mancante dal supporto: `404` con il nome del file, log di warning.

## Header

`X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin`,
`X-Frame-Options: SAMEORIGIN`; MIME espliciti per `.mjs` e manifest.
Nessuna CSP: l'interfaccia usa uno script inline minimo per le classi iOS
e PDF.js carica moduli. Aggiungerla richiederebbe nonce o hash e va
valutata insieme a eventuali CDN (non usate).

## Dati e backup

- Il database è aperto in sola lettura (`query_only`): il server non può
  modificarlo.
- Backup a servizio attivo: copia di `library.db` e `lescienze.env`;
  copertine e ISO sono immutabili.
- Ripristino: fermare il servizio, rimpiazzare i file, riavviare.

```bash
sudo systemctl stop lescienze
sudo cp /opt/lescienze/data/library.db /opt/lescienze/data/library.db.bak
sudo cp backup/library-2026-11-29.db /opt/lescienze/data/library.db
sudo systemctl start lescienze
```

## Checklist prima di esporre il server

- [ ] `--host 0.0.0.0` solo con `--user`/`--pass`.
- [ ] HTTPS attivo (Caddy o Tailscale), certificato valido sui client.
- [ ] `--rate-limit` impostato (es. 10).
- [ ] Porta 8765 non inoltrata direttamente dal router.
- [ ] `/etc/lescienze.env` con permessi `0600 root`.
- [ ] Backup di database e config provato almeno una volta.
- [ ] Release verificata con `SHA256SUMS`.

## Test automatici rilevanti

```bash
go test ./internal/api ./internal/auth ./internal/media ./internal/ratelimit
go test -race ./internal/api ./internal/ratelimit
```

Coprono: Basic Auth 401, path traversal, Range e 416, PDF mancanti,
database assente, rate limit e JSON di errore.
