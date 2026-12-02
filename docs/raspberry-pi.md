# Raspberry Pi — guida di installazione

Il pacchetto server gira su Raspberry Pi 4 o 5 con Raspberry Pi OS
Bookworm a 64 bit. Il binario è statico: non servono Go, Python, Node o
altre dipendenze.

Requisiti misurati/consigliati:

| Componente | Minimo | Consigliato |
|---|---|---|
| Modello | Pi 4 (2 GB) | Pi 4/5 (4 GB+) |
| Sistema | Raspberry Pi OS Lite 64 bit | Bookworm 64 bit |
| Disco | microSD per il sistema | SSD USB per database e PDF |
| Rete | LAN | LAN con IP fisso o nome mDNS |

Il database occupa circa 256 MB, l'ISO dei PDF 9,4 GB. Con l'ISO su una
microSD le letture PDF sono lente: meglio un SSD USB 3.

## 1. Preparazione del disco

Collega l'SSD e monta la partizione in modo stabile, così è disponibile
al boot anche per il servizio:

```bash
sudo mkdir -p /srv/lescienze
# trova UUID e filesystem
lsblk -f
sudo blkid /dev/sda1
```

Aggiungi a `/etc/fstab` (ext4 consigliato; exFAT funziona ma è più lento):

```
UUID=xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx  /srv/lescienze  ext4  defaults,nofail,x-systemd.device-timeout=10  0  2
```

Poi:

```bash
sudo systemctl daemon-reload
sudo mount -a
```

Copia database, copertine e ISO:

```
/srv/lescienze/
  library.db
  copertine/
  LESCIENZE_COMPLETO.iso
```

Se il database è nel formato dell'ISO (`data/library.db` + `copertine/`),
va bene lo stesso: l'installer copia solo il database e le copertine
restano dove sono, indicate con `--covers`.

## 2. Installazione

Dal pacchetto `lescienze-server-<versione>-linux-arm64.tar.gz`:

```bash
tar -xzf lescienze-server-0.1.1-linux-arm64.tar.gz
cd lescienze-server-0.1.1-linux-arm64
sudo ./install-pi.sh \
  --db /srv/lescienze/library.db \
  --iso /srv/lescienze/LESCIENZE_COMPLETO.iso \
  --covers /srv/lescienze/copertine \
  --host 0.0.0.0 \
  --rate-limit 10 \
  --user famiglia
```

Lo script:

- crea l'utente di sistema `lescienze` (senza login e senza sudo);
- installa il binario in `/opt/lescienze`;
- copia il database in `/opt/lescienze/data/library.db` (sola lettura);
- scrive `/etc/lescienze.env` con permessi `0600 root`;
- installa e avvia `lescienze.service`.

Chiede la password a terminale e non la passa sulla riga di comando.

Controlli:

```bash
systemctl status lescienze
journalctl -u lescienze -f
curl -u famiglia:LA-PASSWORD http://127.0.0.1:8765/api/health
```

## 3. Aggiornamento

Sostituisci il binario e riavvia; il database non viene toccato:

```bash
sudo install -m 0755 lescienze /opt/lescienze/lescienze
sudo systemctl restart lescienze
```

Per cambiare database o ISO, modifica `/etc/lescienze.env` e riavvia.
La password non compare in `ps`: arriva dall'EnvironmentFile letto da
systemd prima di ridurre i privilegi. Per limitare i download di massa
aggiungi `LESCIENZE_RATE_LIMIT=10` allo stesso file.

## 4. HTTPS e PWA

Il service worker e l'installazione come app richiedono un contesto
sicuro. Su `localhost` il browser lo concede anche in HTTP; da telefono o
da un altro computer della LAN serve HTTPS. Senza HTTPS il sito funziona
lo stesso, ma non si installa e la password Basic Auth viaggia in chiaro.

### Opzione A — Caddy con CA locale (solo LAN)

```bash
sudo apt install caddy
sudo cp deploy/https/Caddyfile /etc/caddy/Caddyfile
sudo systemctl reload caddy
```

Il file usa `lescienze.local` e `tls internal`. Aggiungi il nome in
`/etc/hosts` dei dispositivi (o usa mDNS/Avahi) e installa la CA locale
sui client:

```
/var/lib/caddy/.local/share/caddy/pki/authorities/local/root.crt
```

Su iOS va anche abilitata in *Impostazioni > Generali > Informazioni >
Impostazioni attendibilità certificati*. Su Android: *Sicurezza >
Crittografia e credenziali > Installa un certificato > CA*.

### Opzione B — Tailscale Serve (nessuna CA da installare)

Con Tailscale sul Pi e sul telefono:

```bash
sudo tailscale serve --bg 8765
```

Tailscale ottiene un certificato valido per `https://<nome>.<tailnet>.ts.net`
e lo inoltra al server. È la via più semplice per usare la PWA fuori casa
senza aprire porte sul router.

### Opzione C — dominio pubblico

Solo se serve l'accesso da Internet: reverse proxy con Let's Encrypt
(Caddy lo fa in automatico) e Basic Auth obbligatoria. Non esporre mai
il server senza autenticazione.

## 5. Benchmark

Con il servizio attivo:

```bash
./scripts/bench.sh http://127.0.0.1:8765
AUTH=famiglia:LA-PASSWORD ./scripts/bench.sh https://lescienze.local
```

Lo script misura cinque ricerche (sette ripetizioni, mediana), un Range
da 64 KB, uno da 128 KB, il PDF completo e la memoria del servizio.

Misure su Raspberry Pi 4 (Debian 13, database e ISO su SSD/USB):

```
ricerca «perche»          552 ms
ricerca «energia»         487 ms
ricerca «cancro»          171 ms
ricerca «relativita»      132 ms
frase                     282 ms
Range PDF 64 KB           15,7 ms
Range PDF 128 KB          29,1 ms
PDF completo (2,2 MB)     106 ms
```

Sono valori a caldo, con il database già in cache; il primo accesso dopo
il boot può essere più lento.

## 6. Backup

Bastano due file, e cambiano raramente:

```bash
sudo cp /opt/lescienze/data/library.db  backup/library-$(date +%F).db
sudo cp /etc/lescienze.env              backup/lescienze-$(date +%F).env
```

L'ISO non va duplicata se hai già l'originale: è identica e verificabile
con il checksum. Conserva `SHA256SUMS` della release per ricontrollare i
binari.

## 7. Problemi comuni

| Sintomo | Causa | Rimedio |
|---|---|---|
| `status=226/NAMESPACE` | hardening systemd troppo stretto per il percorso media | aggiungi il percorso a `ReadOnlyPaths=` o monta in `/srv` |
| PDF non si aprono | ISO non montata o percorso errato | controlla `LESCIENZE_ISO` e `journalctl -u lescienze` |
| «cartella copertine non trovata» | `--covers` assente | indica la cartella o ignora l'avviso |
| PWA non installabile | HTTP in LAN | configura HTTPS (sezione 4) |
| Ricerca lenta al primo colpo | cache del filesystem fredda | ripeti: i tempi a caldo sono nella tabella del diario |
