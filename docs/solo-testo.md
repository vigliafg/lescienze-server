# Server solo testo

La stessa applicazione del server completo, ma **senza ISO e senza
PDF**: ricerca full-text, articoli, numeri, autori, categorie, rubriche
e copertine. I comandi PDF spariscono dall'interfaccia.

È la modalità adatta a un server leggero, a un disco piccolo o a una
distribuzione in cui i PDF restano su un altro supporto.

## Cosa serve

```
lescienze                 binario (dalla release)
data/library.db           database dell'archivio (~245 MB)
copertine/                facoltative (501 immagini, ~8 MB)
```

Il database non è nel repository GitHub: va copiato dal pacchetto media
(vedi [`distribuzione.md`](distribuzione.md)). Senza database il server
parte ma risponde `503` agli endpoint dati.

## Avvio rapido

```bash
mkdir -p /opt/lescienze/data
sudo install -m 0755 lescienze /opt/lescienze/lescienze
sudo cp library.db /opt/lescienze/data/library.db

# prova manuale
/opt/lescienze/lescienze --db /opt/lescienze/data/library.db \
  --host 127.0.0.1 --port 4558

# accesso dalla LAN
/opt/lescienze/lescienze --db /opt/lescienze/data/library.db \
  --covers /opt/lescienze/copertine \
  --host 0.0.0.0 --port 4558
```

Apri `http://IP-del-server:4558`.

Non indicare `--iso` né `--pdf-dir`: è proprio questo che attiva la
modalità solo testo.

## Come servizio systemd

Unità pronta in
[`../deploy/systemd/lescienze-solo-testo.service`](../deploy/systemd/lescienze-solo-testo.service).

```bash
sudo useradd --system --home /opt/lescienze --shell /usr/sbin/nologin lescienze
sudo install -d -o root -g lescienze -m 0750 /opt/lescienze/data
sudo install -o root -g lescienze -m 0640 library.db /opt/lescienze/data/library.db

sudo tee /etc/lescienze-solo-testo.env >/dev/null <<'EOF'
LESCIENZE_DB=/opt/lescienze/data/library.db
LESCIENZE_COVERS=/opt/lescienze/copertine
LESCIENZE_HOST=0.0.0.0
LESCIENZE_PORT=4558
EOF
sudo chmod 0640 /etc/lescienze-solo-testo.env

sudo cp deploy/systemd/lescienze-solo-testo.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now lescienze-solo-testo
```

Firewall (esempio UFW):

```bash
sudo ufw allow 4558/tcp comment 'Le Scienze solo testo'
```

## Verifica

```bash
curl http://127.0.0.1:4558/api/health
curl http://127.0.0.1:4558/api/stats
python3 scripts/acceptance.py http://127.0.0.1:4558
```

Atteso:

- `/api/stats` con `"pdf_available": false`;
- `/pdf/1` risponde `404`;
- `acceptance.py` supera i controlli (il PDF è verificato solo nella
  modalità completa; sulla sola testo lo script controlla i dati).

## Due server sullo stesso database

Database e copertine sono in sola lettura: si possono servire più
istanze contemporaneamente. Esempio reale:

| Istanza | Porta | ISO |
|---|---|---|
| completo | 4557 | sì |
| solo testo | 4558 | no |

Entrambe usano lo stesso `library.db`; il completo aggiunge `--iso`.
Con systemd bastano due unità e due `EnvironmentFile`.

## Backup

```bash
cp /opt/lescienze/data/library.db backup/library-$(date +%F).db
cp /etc/lescienze-solo-testo.env backup/lescienze-$(date +%F).env
```

Il database non viene mai modificato dal server: la copia è coerente
anche a servizio attivo.

## Note

- Su HTTP in LAN il sito funziona nel browser ma non si installa come
  PWA: per l'installazione serve HTTPS.
- Senza autenticazione l'archivio è accessibile a chiunque raggiunga la
  porta: usa il firewall e, fuori dalla LAN, HTTPS + Basic Auth
  (`LESCIENZE_USER` / `LESCIENZE_PASS`).
- Per limitare i download di massa: `--rate-limit 10`.
