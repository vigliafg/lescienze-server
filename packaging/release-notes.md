# Le Scienze __VERSION__

Archivio 1968–2010: server Go, interfaccia web/PWA, lettura dei PDF
originali.

## Novità in questa versione

- **Nuovo modello di testo predefinito**: la pulizia OCR e il
  riconoscimento delle figure usano `openai/gpt-6-luna`; il precedente
  `meta/muse-spark-1.3-contributor` è stato ritirato da OpenRouter e
  restituiva 404. Il modello editoriale resta `openai/gpt-oss-120b`, le
  figure usano `black-forest-labs/flux-3-image-klein`.
- **Tariffe aggiornate**: il fallback offline include i prezzi di
  `gpt-6-luna` ($0.10/$0.50 per milione di token, ricerca web $0.01 per
  chiamata), quindi la stima dei costi resta corretta anche senza rete.
- **Stima dei costi per articolo** con i due modelli, le tariffe correnti,
  la ricerca web e il totale; **costo effettivo** riportato dal provider a
  fine lavorazione.
- **Ricerca e fonti separate dalla scrittura**: il modello editoriale
  cerca prima su domini autorevoli (NASA, JPL, ESA, Nature, Science), poi
  scrive usando solo quegli URL. I link morti vengono scartati, le note
  senza riscontro vengono rimosse e le frasi con numeri non supportati
  vengono eliminate.
- **Pulizia OCR più pulita**: riparazione automatica delle parole
  spezzate («fenomeni ci» → «fenomenici»).
- **HTTPS integrato** (`--tls-port`, `--tls-cert`, `--tls-key`): gli
  export e i PDF si scaricano senza la conferma «Mantieni» di Chrome.
- **Cronologia «Altri articoli già tradotti»**: i risultati AI restano sul
  server e si riaprono dalla pagina AI senza rilanciare la pipeline.
- **HTTPS automatico nei pacchetti**: `genera-certificato.sh` crea CA e
  certificato; il launcher lo rileva e attiva HTTP + HTTPS da solo.
- Export originali e AI in HTML, Markdown e TXT, più stampa PDF.

## Download

| Piattaforma | File |
|---|---|
| Linux x86_64 | `lescienze-__VERSION__-linux-amd64.tar.gz` |
| Linux ARM64 | `lescienze-__VERSION__-linux-arm64.tar.gz` |
| macOS Intel | `lescienze-__VERSION__-darwin-amd64.tar.gz` |
| macOS Apple Silicon | `lescienze-__VERSION__-darwin-arm64.tar.gz` |
| Windows | `lescienze-__VERSION__-windows-amd64.zip` |
| Raspberry Pi / server | `lescienze-server-__VERSION__-linux-arm64.tar.gz` |
| Android | `lescienze-__VERSION__-android.apk` |

Verifica sempre i file con `SHA256SUMS` prima dell'uso:

```bash
sha256sum -c SHA256SUMS
```

## Installazione

```bash
tar -xzf lescienze-__VERSION__-linux-amd64.tar.gz
cd lescienze-__VERSION__-linux-amd64
mkdir -p data && cp /percorso/library.db data/
./lescienze --db data/library.db
```

Poi apri <http://127.0.0.1:8765>. Con i PDF aggiungi
`--iso /percorso/LESCIENZE_COMPLETO.iso`; senza ISO parte in modalità
solo testo.

Guida completa: `docs/installazione.md` e `docs/raspberry-pi.md`.

## Contenuti

Questa release contiene **solo il programma**. Database, copertine e ISO
dei PDF sono distribuiti separatamente e restano privati.

## Licenza

Codice MIT. I contenuti dell'archivio non sono coperti dalla licenza.
