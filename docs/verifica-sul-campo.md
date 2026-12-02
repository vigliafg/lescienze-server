# Verifica sul campo

Checklist per le tre prove che richiedono hardware reale. Il codice è
già verificato in emulazione; qui si controlla l'installazione vera.

Registra i risultati in una copia di questo file o nel diario, con data
e versione. Un controllo fallito va annotato con il messaggio esatto.

## Strumento comune: acceptance.py

Il server (Pi o desktop) può auto-verificarsi:

```bash
# dal repository, sul server o da un altro computer della LAN
python3 scripts/acceptance.py http://127.0.0.1:8765
python3 scripts/acceptance.py https://lescienze.local --auth famiglia:LA-PASSWORD
python3 scripts/acceptance.py http://127.0.0.1:8765 --full-core
```

Controlla 26 cose: salute, conteggi dell'archivio, indici, ricerche
note, lettura, Range PDF, PDF inesistente, manifest e download del core.
`--full-core` scarica tutti i 256.655.360 byte e confronta lo SHA-256
(richiede qualche minuto su rete lenta).

Esito atteso:

```
26 controlli superati, 0 falliti
```

Se `--auth` è impostato, verifica anche che il server risponda con le
credenziali; per controllare il rifiuto senza credenziali:

```bash
curl -s -o /dev/null -w '%{http_code}\n' http://IP:8765/api/stats   # 401
```

## 1. Raspberry Pi

Preparazione: Raspberry Pi OS Lite 64 bit, SSD/USB montato in fstab,
database e ISO presenti (vedi [`raspberry-pi.md`](raspberry-pi.md)).

| # | Controllo | Comando / azione | Atteso |
|---|---|---|---|
| 1 | Servizio attivo al boot | `sudo reboot`, poi `systemctl is-active lescienze` | `active` |
| 2 | Accettazione completa | `python3 scripts/acceptance.py http://127.0.0.1:8765 --full-core` | 26/26 |
| 3 | Benchmark | `scripts/bench.sh http://127.0.0.1:8765` | numeri registrati |
| 4 | PDF da SSD | apri un articolo con PDF dal telefono | pagina 1 entro ~1 s |
| 5 | HTTPS | apri `https://lescienze.local` | certificato valido |
| 6 | PWA installabile | Chrome Android > Installa app | icona LS sulla Home |
| 7 | Riavvio a freddo | `systemctl restart lescienze`, cerca subito | primo risultato < 2 s |
| 8 | Memoria | `systemctl show lescienze -p MemoryCurrent` | < 150 MB |

Annota: modello Pi, RAM, tipo di disco, versione, tempi di `bench.sh`,
`MemoryCurrent` e temperatura (`vcgencmd measure_temp`).

## 2. Android fisico (arm64)

Serve un APK firmato con la keystore di famiglia:

```bash
cd go/android/android
./gradlew assembleRelease
adb install -r app/build/outputs/apk/release/app-release.apk
```

| # | Controllo | Azione | Atteso |
|---|---|---|---|
| 1 | Installazione | apri l'APK | nessun avviso di pacchetto danneggiato |
| 2 | Primo avvio | inserisci `http://IP:8765` (+ credenziali) | download 256.655.360 byte |
| 3 | Ripresa | interrompi il Wi-Fi a metà, riattivalo, «Riprova» | riparte dal punto raggiunto |
| 4 | Ricerca offline | modalità aereo, cerca «energia» | 2.367 risultati |
| 5 | Lettura offline | apri un articolo con testo | paragrafi e copertine visibili |
| 6 | PDF online | togli modalità aereo, scheda PDF | pagina 1/N |
| 7 | PDF offline | modalità aereo, scheda PDF | messaggio chiaro, testo intatto |
| 8 | Tasto indietro | da articolo, indietro | torna alla pagina precedente |
| 9 | Preferenze | A+, chiudi e riapri | dimensione conservata |
| 10 | Memoria | Impostazioni > App > Memoria | nessun crash, uso stabile |

Annota: modello, Android, tempo di download, tempo della prima ricerca,
eventuali differenze di resa del testo.

## 3. iPhone / iPad

Serve HTTPS valido (Caddy con CA installata o Tailscale).

| # | Controllo | Azione | Atteso |
|---|---|---|---|
| 1 | Apertura | Safari > `https://lescienze.local` | nessun avviso certificato |
| 2 | Installazione | Condividi > Aggiungi alla schermata Home | icona LS |
| 3 | Avvio standalone | apri dall'icona | nessuna barra Safari, safe area corretta |
| 4 | Ricerca online | cerca «energia» | 2.367 risultati |
| 5 | PDF online | apri un articolo, scheda PDF | pagina 1/N, zoom e pagine |
| 6 | Offline | modalità aereo, ricarica e cerca | messaggio «Su iPhone e iPad…» |
| 7 | Rotazione | ruota il dispositivo | nessun overflow orizzontale |

Annota: modello, versione iOS, se il certificato è stato installato e
reso attendibile, comportamento della status bar.

## Criterio di chiusura

Le tre sezioni sono complete quando tutti i controlli sono `ok` oppure
ogni scostamento è annotato come limite noto in
[`limiti.md`](limiti.md). A quel punto la release privata può essere
pubblicata e il diario chiuso.
