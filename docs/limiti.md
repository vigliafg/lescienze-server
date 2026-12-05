# Limiti noti

Stato alla versione 0.2.5 (5 dicembre 2026). Sono limiti
accettati o verifiche ancora da fare sul campo, non difetti nascosti.

## Piattaforme

| Piattaforma | Stato | Limite |
|---|---|---|
| Linux x86_64 | verificato | — |
| Linux ARM64 (Pi 4) | verificato su Raspberry Pi 4, Debian 13 | — |
| Windows | compilato, non eseguito | binario non firmato: SmartScreen può avvisare |
| macOS | compilato, non eseguito | non firmato/notarizzato: serve tasto destro > Apri |
| Android | emulatore API 35 | APK di debug; dispositivo arm64 fisico e firma release da fare |
| iOS | PWA, non testata su dispositivo | richiede HTTPS; nessun archivio offline |

## iOS

- La PWA è **online-first**: senza connessione restano disponibili la
  shell e le copertine in cache, ma ricerca e articoli richiedono il
  server. Il messaggio di errore lo dice esplicitamente.
- L'installazione richiede HTTPS con certificato valido; in LAN con CA
  locale va installato e reso attendibile il certificato.
- Non ci sono notifiche push, sincronizzazione della posizione di
  lettura o download completo dell'archivio.

## Android

- I PDF arrivano dal server: offline resta il testo OCR.
- Le immagini dell'articolo arricchito sono solo rigenerazioni di figure
  originali del PDF; se l'articolo non ne ha, non vengono inventate.
- L'edizione solo testo non genera immagini: testo, note e aggiornamento
  restano disponibili anche in HTML e PDF senza figure.
- La prima elaborazione richiede in genere 20–50 secondi (testo lungo con
  3 figure); gli accessi successivi usano la cache e sono immediati.
- Gli export passano da blob locali per evitare il blocco Chrome dei
  download HTTP; se una policy aziendale blocca anche i blob, serve HTTPS.
- Con `--llm-web=false` l'aggiornamento è più rapido ma non usa la ricerca
  web per validare le fonti.
- L'APK include SQLite bundled con FTS5 (circa 5 MB) perché l'SQLite di
  sistema non supporta FTS5.
- La firma release e il test su un telefono arm64 reale sono ancora da
  fare; l'APK attuale è firmato con la chiave di debug.
- Aggiornamento del core: il download sostituisce il database in modo
  atomico; una versione nuova non è ancora gestita da un'interfaccia
  dedicata (si riusa il primo avvio).

## Server e dati

- Una sola coppia utente/password Basic, senza account separati.
- Nessun URL firmato: i PDF sono letti con Basic Auth (vedi
  [`sicurezza.md`](sicurezza.md)).
- Il rate limit è per IP; dietro un reverse proxy diventa globale.
- La ricerca Go è circa 1,5× più lenta del riferimento Python su x86; su
  Pi il primo risultato può richiedere qualche decimo di secondo in più.
- Il testo è quello OCR dell'archivio originale: restano possibili
  errori di riconoscimento, documentati nell'interfaccia.
- Non c'è indicizzazione automatica di nuovi numeri: il database è
  costruito una volta e distribuito come pacchetto media.

## Distribuzione

- I media (ISO 9,4 GB, database, copertine) non stanno su GitHub: vanno
  distribuiti su USB/SSD o cloud privato con checksum.
- Le release del codice non includono contenuti editoriali.
