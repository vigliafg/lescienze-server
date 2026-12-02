# Le Scienze Archive

[![test](https://github.com/vigliafg/lescienze-server/actions/workflows/test.yml/badge.svg)](https://github.com/vigliafg/lescienze-server/actions/workflows/test.yml)
[![Go 1.22](https://img.shields.io/badge/Go-1.22-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

![Le Scienze Archive](docs/assets/lescienze-banner.svg)

Server self-hosted per consultare un archivio editoriale di **4.576 articoli**
e **501 numeri** (1968–2010) partendo dai due DVD originali del numero
speciale di *Le Scienze*.

Un solo binario Go serve ricerca full-text, lettura OCR, PDF originali in
streaming, interfaccia web/PWA e un'API JSON. Funziona su PC, Raspberry Pi,
tablet e telefono; i PDF possono stare in un'unica ISO.

> **I contenuti non sono in questo repository.** Il codice è pubblico, ma
> database, testi, copertine e PDF restano sui DVD dell'utente. Vedi
> [`NOTICE`](NOTICE).

## Caratteristiche

- **Ricerca full-text SQLite FTS5** con filtri per anno, numero, autore,
  categoria e rubrica, ordinamenti e snippet evidenziati.
- **Testo OCR normalizzato**: accenti, spazi, virgolette e parole incollate
  vengono ripuliti senza riscrivere il contenuto.
- **PDF originali in streaming** dall'ISO o da una cartella, con `Range`,
  `HEAD`, `206` e `416` corretti.
- **Due edizioni dallo stesso binario**: completa (testo + PDF) e solo testo.
- **PWA installabile**, shell offline e layout curato per desktop, iPhone,
  iPad e Android.
- **App Android** (Capacitor) con archivio offline, download del core e PDF
  remoti.
- **AI facoltativa e trasparente**: pulizia OCR, aggiornamento con fonti e
  rigenerazione delle figure originali, con stima del costo prima di partire,
  costo effettivo dopo e cronologia dei risultati.
- **Un solo eseguibile statico** per Linux amd64/arm64, Windows e macOS.

## Numeri

| Voce | Valore |
|---|---|
| Articoli | 4.576 |
| Numeri | 501 |
| Autori | oltre 5.000 |
| Categorie | 51 |
| PDF | 4.576, circa 9,4 GB |
| Database | circa 246 MB |
| Ricerca su Raspberry Pi 4 | 130–550 ms |
| PDF su Raspberry Pi 4 | 16–106 ms |

## Come funziona

```mermaid
flowchart LR
    D1[DVD 1] --> P[prepara-archivio]
    D2[DVD 2] --> P
    P --> DB[(library.db<br/>FTS5)]
    P --> C[copertine/]
    D1 --> U[unifica-iso]
    D2 --> U
    U --> ISO[(LESCIENZE_COMPLETO.iso)]
    DB --> S[Server Go]
    C --> S
    ISO --> S
    S --> W[Browser / PWA]
    S --> A[App Android]
    S -. opzionale .-> AI[OpenRouter]
```

Il server non scrive mai nel database dell'archivio: lo apre in sola lettura.
La rilettura AI vive in una cache separata e può essere disattivata.

## Struttura

```
cmd/lescienze/          server: flag, avvio, wiring
cmd/prepara-archivio/   estrae database e copertine dal DVD 1
cmd/unifica-iso/        unisce i PDF dei due DVD in una ISO
internal/api/           rotte HTTP, JSON, PDF, core Android
internal/db/            query SQLite/FTS5
internal/media/         ISO9660 e cartella PDF
internal/enhance/       pipeline AI, cache, cronologia
internal/llm/           client OpenAI-compatibile
internal/pricing/       listino e stime di costo
internal/auth/          Basic Auth
internal/config/        flag e variabili d'ambiente
web/                    UI, PWA, PDF.js
android/                progetto Capacitor
deploy/                 systemd, Caddy, installer
docs/                   guide
packaging/              archivi di release
scripts/                test di accettazione, benchmark, release
```

## Build e test

Requisiti: Go 1.22+.

```bash
go vet ./...
go test ./...
go test -race ./internal/api ./internal/db ./internal/media
make build          # bin/lescienze
make cross          # 5 piattaforme
make dist           # archivi + SHA256SUMS
```

Per provarlo serve un database dell'archivio. Non è incluso: chi possiede i
DVD può crearlo con gli strumenti del repository
[`lescienze-pubblico`](https://github.com/vigliafg/lescienze-pubblico) e la
[procedura guidata](https://vigliafg.github.io/lescienze-pubblico/).

```bash
./bin/lescienze --db data/library.db --covers copertine \
  --iso LESCIENZE_COMPLETO.iso --host 0.0.0.0 --port 4557
```

Senza `--iso` parte in modalità solo testo. Con `--user` e `--pass` attiva
Basic Auth; con `--tls-port`, `--tls-cert` e `--tls-key` aggiunge HTTPS.

## Repository correlati

| Repository | Contenuto |
|---|---|
| [`lescienze-server`](https://github.com/vigliafg/lescienze-server) | questo repository: codice sorgente |
| [`lescienze-pubblico`](https://github.com/vigliafg/lescienze-pubblico) | strumenti e binari per chi possiede i DVD |
| [Procedura guidata](https://vigliafg.github.io/lescienze-pubblico/) | wizard in 10 passi, Windows/macOS/Linux/Raspberry Pi |
| [Showcase](https://vibewhisper.vigliafg.workers.dev/) | scheda del progetto su VibeWhisper |

## Licenza e contenuti

Il **codice** è distribuito con licenza MIT (vedi [`LICENSE`](LICENSE)).
I **contenuti** dell'archivio non sono coperti da questa licenza e non sono
inclusi nel repository (vedi [`NOTICE`](NOTICE)).

*Le Scienze* è un marchio dei rispettivi titolari. Questo progetto non è
affiliato alla rivista ed è pensato per uso privato di chi possiede i DVD
originali.
