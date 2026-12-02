# Roadmap — Blocco G: LLM ed export

Stato: **implementato** (step 19–21, versione 0.2.0). Questa pagina resta
come registro di progetto e criteri; per l'uso vedi `docs/llm.md`.

## Obiettivo

Una «seconda lettura» dell'articolo, attivata a richiesta: un LLM
ripulisce gli errori OCR, ricostruisce accenti, spazi e paragrafi e
formatta il testo. Il risultato è confrontabile con l'originale,
memorizzato in cache e esportabile in più formati.

In più, un **secondo modello image economico (1K)** rigenera le figure
originali del PDF (bassa risoluzione) in una versione moderna e leggibile.
Le immagini senza un riferimento originale non vengono inventate: se
l'articolo non ha figure, l'articolo arricchito non ne ha.

L'originale non viene mai sovrascritto: `library.db` resta in sola
lettura e il testo migliorato vive in una cache separata.

## Esperienza utente

- Pulsante **«Migliora testo (LLM)»** nell'articolo.
- Avviso: il testo viene inviato al provider configurato.
- Stati: in coda, in elaborazione (blocco i/N), pronto, errore.
- Confronto **Originale / Migliorato** con numero di modifiche.
- Pannello **«Illustrazioni (AI)»**: proponi, approva, rigenera o
  elimina; didascalia ed etichetta «generata con AI».
- Menu **Esporta**: Markdown, HTML, TXT, EPUB, PDF con o senza
  illustrazioni.
- Se il provider non risponde, la lettura normale continua.

## Configurazione

| Opzione | Significato |
|---|---|
| `--llm-url` | endpoint OpenAI-compatibile (default OpenRouter) |
| `--llm-model` | ID del modello OpenRouter (obbligatorio) |
| `--llm-key` | chiave OpenRouter, o `OPENROUTER_API_KEY` |
| `--llm-timeout` | timeout per blocco |
| `--llm-max-chars` | limite di input per richiesta |
| `--llm-concurrency` | blocchi di testo in parallelo (default 8) |
| `--enhance-images` | figure attive/disattive (solo testo: false) |
| `--image-url` | endpoint immagini (default OpenRouter) |
| `--image-model` | modello image 1K (default `black-forest-labs/flux-3-image-klein`) |
| `--image-size` | `1024x1024` |
| `--image-max` | massimo illustrazioni per articolo (default 3) |
| `--image-key` | chiave immagini (o `OPENROUTER_API_KEY`) |

Equivalenti `LESCIENZE_LLM_URL`, `LESCIENZE_LLM_MODEL`, ecc.

Il provider previsto è **OpenRouter** (`https://openrouter.ai/api/v1`),
con modello di testo `meta/muse-spark-1.3-contributor` e modello immagini
**FLUX 3 Image Klein** (`black-forest-labs/flux-3-image-klein`, Images API, 1K). Il testo
lascia la LAN: la funzione è spenta senza chiave e la UI lo dichiara. Un
endpoint locale resta supportato cambiando `--llm-url`.

## Architettura

- Client OpenAI-compatibile (`POST /v1/chat/completions`) con
  `Authorization: Bearer` e header OpenRouter opzionali (`HTTP-Referer`,
  `X-Title`).
- Pipeline: testo → piano illustrazioni → N immagini → anteprima →
  export; ogni fase è un job separato e annullabile.
- Job manager in-process: coda singola, un worker.
  - `POST /api/articles/{id}/enhance` → `{job_id}`
  - `GET /api/jobs/{id}` → stato e avanzamento
  - `DELETE /api/jobs/{id}` → annulla se in coda
- Cache su disco: `cache/llm/{article}-{hash}-{model}.md` + metadati
  (modello, versione prompt, token, durata). Chiave = hash del corpo +
  modello + versione prompt.
- Nessuna scrittura sul database dell'archivio.

## Pulizia e formattazione

- Correggere solo OCR, ortografia, punteggiatura, accenti e spaziatura.
- Non aggiungere fatti, non riassumere, non cambiare nomi, numeri, date
  e citazioni.
- Chunk da circa 6.000 caratteri ai confini di paragrafo; fino a 8
  blocchi elaborati in parallelo e ricomposti nell'ordine originale.
- Aggiornamento, figure e pulizia partono in parallelo: il tempo totale
  è il più lento dei rami, non la loro somma.
- Validazione: rapporto lunghezza 0,85–1,15, stessi numeri e date,
  nessun blocco vuoto; altrimenti il job fallisce e resta l'originale.

## Immagini (secondo modello, 1K economico)

- Il modello vision individua le figure **pertinenti all'articolo** nelle
  pagine del PDF, escludendo pubblicità, promo, loghi e copertine.
- Ogni figura viene ritagliata e passata a FLUX 3 Image Klein come
  **riferimento**: la nuova immagine mantiene soggetto, composizione e
  colori, eliminando testo illeggibile e artefatti di scansione.
- Niente illustrazioni inventate: se non c'è una figura originale, non
  viene aggiunta alcuna immagine.
- Output **1K** (FLUX 3 Image Klein, ~0,008 $/immagine); cache in
  `cache/llm/{article}/images/` con prompt, modello e data.
- Massimo 3 figure per articolo, cache e limite di spesa OpenRouter.
- Sul server **solo testo** (`--enhance-images=false`) le immagini non
  vengono generate: restano testo, note e aggiornamento.

## Export

| Formato | Implementazione |
|---|---|
| Markdown | diretto dal testo migliorato |
| HTML | standalone, CSS incluso |
| TXT | testo semplice |
| EPUB 3 | zip con `mimetype`, `container.xml`, `content.opf`, XHTML, CSS |
| PDF | stampa browser con testo, didascalie e immagini approvate |

Endpoint:
`GET /api/articles/{id}/export?format=md|html|txt|epub&variant=original|enhanced`

## Sicurezza

- OpenRouter: il testo viene inviato a un servizio esterno; funzione
  opt-in con avviso nella UI.
- Chiave da ambiente, mai loggata; limite di spesa sull'account.
- Limite richieste/minuto e job in coda.
- Timeout, input massimo, solo il testo dell'articolo richiesto.
- Contenuto delimitato nel prompt, nessuna esecuzione di istruzioni.
- Immagini: etichetta AI, approvazione umana, nessun volto reale,
  limite di spesa separato.

## Step

1. **19 — Client LLM, job e cache**: config, client, test con server
   finto, job manager, prompt v1, chunking, UI e confronto.
2. **20 — Immagini con il modello image**: client separato, prompt e
   didascalie, guardrail, cache, approvazione, UI.
3. **21 — Export finale e hardening**: MD/HTML/TXT/EPUB/PDF con immagini,
   limiti, log, guida `llm.md`, prova con OpenRouter e benchmark.

## Criteri di accettazione

- Senza chiave OpenRouter il pulsante non compare e nessuna richiesta parte.
- Con un endpoint locale configurato la chiave è facoltativa.
- Con uno stub LLM il job completa, il secondo accesso è un cache hit e
  l'originale resta intatto.
- Con le immagini attive il job rigenera solo le figure originali trovate
  (fino a 3), le mostra con didascalia e le include nel PDF; senza figure
  originali non ne inventa.
- Con `--enhance-images=false` il job produce testo, note e aggiornamento,
  senza immagini.
- Markdown, HTML, TXT ed EPUB sono completi e apribili; il PDF si ottiene
  dalla stampa del browser senza dipendenze server.
- Test Go verdi, inclusi job, cache, chunking, immagini ed export.

## Blocco H — strumenti pubblici per i DVD originali

Stato: **implementato** (strumenti `0.1.0`, release pubblica `v0.1.0`).

Obiettivo: permettere a chi possiede i due DVD originali del numero
speciale di usare il server senza ricevere da noi database, copertine o
ISO.

- `prepara-archivio`: estrae `setup.exe` dal DVD1 con `innoextract`,
  legge `LeScienze.db` e `copertine/`, converte il database nello schema
  del server (FTS5 incluso) e verifica i conteggi.
- `unifica-iso`: legge i nomi Joliet da `/articoli` dei due DVD, unisce i
  4.576 PDF in un'ISO 9660/Joliet con `/ARTICOLI` e verifica nomi,
  dimensioni e MD5.
- `internal/isobuild`: writer ISO9660 livello 3 + Joliet.
- `internal/dbconvert`: port Go della conversione del database originale.
- `pubblico/`: documentazione e payload del repository
  [`lescienze-pubblico`](https://github.com/vigliafg/lescienze-pubblico).
- `scripts/build-pubblico.sh`: costruisce server e strumenti per cinque
  target, copia `innoextract` e genera `SHA256SUMS`.

Il repository pubblico non contiene contenuti: PDF, database e copertine
restano sui DVD dell'utente.
