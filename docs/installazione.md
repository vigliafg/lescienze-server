# Installazione

Le release contengono solo il programma. Database, copertine e PDF sono
distribuiti a parte (vedi [`distribuzione.md`](distribuzione.md)).

## 1. Verifica l'archivio

Ogni release pubblica `SHA256SUMS`:

```bash
sha256sum -c SHA256SUMS
# macOS: shasum -a 256 -c SHA256SUMS
```

Se un file non corrisponde, non usarlo: riscarica l'archivio.

## 2. Scegli il pacchetto

| Sistema | File |
|---|---|
| Linux x86_64 | `lescienze-<ver>-linux-amd64.tar.gz` |
| Linux ARM64 (Pi 4/5) | `lescienze-server-<ver>-linux-arm64.tar.gz` |
| macOS Intel | `lescienze-<ver>-darwin-amd64.tar.gz` |
| macOS Apple Silicon | `lescienze-<ver>-darwin-arm64.tar.gz` |
| Windows 10/11 | `lescienze-<ver>-windows-amd64.zip` |

I pacchetti `server` aggiungono installer, unità systemd e guida Pi.

## 3. Prepara i dati

Layout consigliato:

```
lescienze-0.1.1-linux-amd64/
  lescienze
  data/
    library.db
  copertine/            # oppure data/copertine/
  LESCIENZE_COMPLETO.iso
```

Le copertine vengono cercate automaticamente accanto al database
(`copertine/`, `covers/`, `data/copertine/`, ...). Se sono altrove:

```bash
./lescienze --db data/library.db --covers /percorso/copertine
```

## 4. Avvio

Desktop, solo testo (guida completa: [`solo-testo.md`](solo-testo.md)):

```bash
./lescienze --db data/library.db
```

Con i PDF (ISO):

```bash
./lescienze --db data/library.db --iso LESCIENZE_COMPLETO.iso
```

Con i PDF (cartella):

```bash
./lescienze --db data/library.db --pdf-dir /percorso/pdf
```

Il launcher `avvia-lescienze.*` fa la stessa cosa e apre il browser
(`--open`). Tutti gli argomenti possono essere passati anche al launcher.

Opzioni utili:

| Opzione | Significato |
|---|---|
| `--host 0.0.0.0` | ascolta sulla rete locale |
| `--port 8765` | porta HTTP |
| `--user` / `--pass` | Basic Auth (obbligatoria fuori da localhost) |
| `--quiet` | meno log |
| `--debug` | log delle richieste |
| `--rate-limit N` | max N richieste/secondo per IP (0 = off) |
| `--open` | apre il browser all'avvio |
| `--version` | versione e piattaforma |

Ogni opzione ha una variabile d'ambiente corrispondente
(`LESCIENZE_DB`, `LESCIENZE_ISO`, `LESCIENZE_USER`, ...): comoda per
systemd e per non mettere la password nella riga di comando.

## 5. Accesso dalla rete di casa

```bash
./lescienze --db data/library.db --iso LESCIENZE_COMPLETO.iso \
            --host 0.0.0.0 --user famiglia --pass 'una password lunga'
```

Dal telefono: `http://IP-del-computer:8765`.

Su HTTP in LAN il sito funziona, ma il browser non installa la PWA e la
password Basic Auth viaggia in chiaro. Per l'uso quotidiano da telefono
configura HTTPS: vedi [`raspberry-pi.md`](raspberry-pi.md#4-https-e-pwa).

## 6. Aggiornamento

Sostituisci solo il binario; database e media restano:

```bash
sudo install -m 0755 lescienze /opt/lescienze/lescienze
sudo systemctl restart lescienze
```

Su desktop basta rimpiazzare l'eseguibile nella cartella. Le release non
cambiano il formato del database senza una migrazione documentata.

## 7. Backup

Il database è aperto in sola lettura e non viene mai modificato dal
server: una copia è sempre coerente anche a servizio attivo.

```bash
cp /opt/lescienze/data/library.db backup/library-$(date +%F).db
cp /etc/lescienze.env         backup/lescienze-$(date +%F).env
```

Copertine e ISO sono immutabili: basta conservarne una copia (o
l'originale) e il checksum.

## 8. Disinstallazione

```bash
sudo systemctl disable --now lescienze
sudo rm -f /etc/systemd/system/lescienze.service /etc/lescienze.env
sudo rm -rf /opt/lescienze
sudo userdel lescienze
```

I dati restano dove li hai messi: rimuovili solo se lo vuoi davvero.
