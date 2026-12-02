# Rilettura AI (opzionale, a pagamento)

Il server può ricostruire un articolo con un LLM: pulizia degli artefatti
OCR, aggiornamento scientifico con fonti recenti e — solo nell'edizione
completa — rigenerazione delle figure originali del PDF.

La funzione è **opt-in e spenta finché non la avvii tu**. Aprire un
articolo, leggere, esportare e consultare il PDF non attiva nulla e non
costa nulla. Il testo lascia la LAN solo quando parte una rilettura.

## Due percorsi, dopo la selezione dell'articolo

| Percorso | Cosa fa | Costo |
|---|---|---|
| **1. Archivio (default)** | testo OCR normalizzato, PDF originale, export HTML/Markdown/TXT/PDF | zero |
| **2. Rilettura AI** | pulizia OCR, aggiornamento con fonti web, figure rigenerate dal PDF (max 3) | a richiesta, con stima e conferma |

Il percorso 2 si avvia dal banner sopra il testo. Se la chiave non c'è,
l'onboarding la chiede prima di mostrare la stima.

## Cronologia: altri articoli già tradotti

Ogni rilettura completata resta sul server e compare nella sezione
**«Altri articoli già tradotti»** della pagina **AI**. La voce mostra
anno, numero, data, figure e costo effettivo; un click riapre l'articolo
già nella versione AI, senza rilanciare la pipeline e senza costi.

Il testo completo resta dove è sempre stato:

```
cache/<edizione>/enhance/<id>.json
```

Accanto c'è solo un indice leggero, senza paragrafi né immagini:

```
cache/<edizione>/enhance/history.json
```

L'indice viene aggiornato a ogni nuovo risultato e ricostruito
automaticamente al primo avvio se manca, leggendo i file già in cache:
anche gli articoli riletti prima di questa funzione compaiono nella
lista. Le due edizioni hanno cronologie separate (`complete` e `testo`),
perché i risultati con figure non sono validi sul server solo testo.

API: `GET /api/ai/history?limit=30&offset=0` restituisce `items`,
`total`, `limit` e `offset`. Non richiede chiave e non chiama il
provider.

## Attivazione della chiave (onboarding)

1. Crea una chiave su <https://openrouter.ai/keys>.
2. Nell'interfaccia apri **AI** (menu in alto) oppure il banner
   «Rilettura AI» di un articolo, incolla la chiave e premi
   **Verifica e salva**.
3. Il server chiama `GET /api/v1/key` per verificarla, mostra credito e
   limite se disponibili, poi la salva in `llm.key` con permessi `0600`.
4. La chiave vale subito, senza riavvio, per tutti i dispositivi e per
   entrambe le porte (4557 completo, 4558 solo testo).

La chiave non viene mai restituita dall'API, mai scritta nei log e mai
inclusa negli export. Dalla stessa pagina si può sostituire o rimuovere.

### Alternativa manuale

```bash
printf '%s' 'LA-TUA-CHIAVE' > /percorso/llm.key
chmod 600 /percorso/llm.key
```

e indica il percorso con `LESCIENZE_LLM_KEY_FILE`. Se imposti
`LESCIENZE_LLM_KEY` o `OPENROUTER_API_KEY`, quella chiave ha la precedenza
e la pagina web la mostra come «gestita dall'amministratore» (non
modificabile).

Nel servizio systemd la cartella della chiave deve essere scrivibile:

```
ReadWritePaths=/opt/lescienze/llm.key
```

## Stima prima, costo effettivo dopo

Prima di ogni elaborazione compare una scheda con:

- **modelli impiegati**: testo (pulizia, aggiornamento, vision),
  immagini (figure 1K), ricerca web;
- **tariffe correnti** lette da `GET /api/v1/models` (cache 24 ore; se il
  provider non è raggiungibile si usano prezzi di riferimento dichiarati);
- **dettaglio per voce**: pulizia OCR, aggiornamento, riconoscimento
  figure, illustrazioni, con intervallo minimo–massimo;
- **totale stimato** in centesimi di dollaro.

L'utente può escludere l'aggiornamento web e la rigenerazione delle figure
per ridurre la spesa. La conferma esplicita avvia il job.

A fine lavorazione il pulsante **Costo effettivo** mostra il consumo reale
restituito da OpenRouter: costo in dollari, token in ingresso e uscita,
numero di chiamate. Il server chiede a OpenRouter
`usage.include = true` e somma i valori riportati. Se il provider non
riporta il costo per tutte le chiamate, la UI scrive «non riportato» o
«parziale»: non lo stima e non lo inventa.

I risultati sono salvati in cache (`LESCIENZE_CACHE_DIR`): riaprire o
esportare una versione già prodotta è gratuito. Avviare una rilettura con
opzioni più ampie (per esempio aggiungendo le figure) genera una nuova
versione a pagamento; chiederne meno riusa quella esistente.

## Modelli predefiniti

| Ruolo | Modello OpenRouter |
|---|---|
| Pulizia OCR e riconoscimento figure (vision) | `meta/muse-spark-1.3-contributor` |
| Aggiornamento e note (editoriale) | `openai/gpt-oss-120b` |
| Immagini 1K | `black-forest-labs/flux-3-image-klein` |

Sono due modelli distinti: quello veloce corregge l'OCR e guarda le pagine
del PDF; quello editoriale scrive l'aggiornamento e le note.

La ricerca è separata dalla scrittura: prima una chiamata breve cerca
fonti successive alla pubblicazione su domini autorevoli (NASA, JPL, ESA,
Nature, Science), poi il modello editoriale scrive usando solo quegli
URL. I link vengono controllati (i 404 vengono scartati) e le note
restano solo se la pagina citata contiene davvero i termini e i numeri
della nota. Se un numero grande del riepilogo non compare in nessuna
fonte, la frase viene rimossa. La pulizia OCR ripara anche le parole
spezzate dal modello (per esempio «fenomeni ci» → «fenomenici»).

## Edizione completa e solo testo

| Edizione | `LESCIENZE_ENHANCE_IMAGES` | Comportamento |
|---|---|---|
| Completa | `true` | rigenera **solo figure originali del PDF** (max 3) |
| Solo testo | `false` | testo pulito e aggiornato, **nessuna immagine** |

Nell'edizione completa le figure vengono individuate nelle pagine del PDF
dal modello vision, escluse pubblicità e promo, ritagliate e passate a
FLUX come riferimento. Se l'articolo non ha figure originali, non ne
vengono inventate.

Richiede `pdfimages` (pacchetto `poppler-utils` su Debian/Ubuntu):

```bash
sudo apt install poppler-utils
```

Su Windows `pdfimages` non è disponibile: l'edizione completa funziona
per testo e aggiornamento, ma non rigenera figure.

## Privacy

- Il testo dell'articolo e le pagine del PDF necessarie alle figure
  vengono inviati a **OpenRouter** e al provider del modello.
- Si invia solo l'articolo richiesto: niente cronologia di lettura,
  niente ricerche, niente altri articoli.
- La chiave resta sul server; imposta comunque un limite di spesa
  sull'account OpenRouter.
- La cache locale resta sul server e non è esposta dal web.

## Costi indicativi

Articolo mediano (≈35.000 caratteri, 6 blocchi):

| Voce | Stima |
|---|---|
| Pulizia OCR | 0,2–0,4 ¢ |
| Aggiornamento + ricerca web | 0,3–0,4 ¢ |
| Riconoscimento figure (8 pagine) | 0,1–0,2 ¢ |
| 3 illustrazioni 1K | ~2,4 ¢ (0,008 $/figura) |

Totale indicativo: **~0,8 ¢** senza figure, **~3,2 ¢** con tre figure.
Le cifre esatte dipendono dal modello scelto e dal listino OpenRouter del
momento; la UI mostra sempre la stima calcolata sui prezzi correnti.

## Opzioni utili

| Variabile | Default | Significato |
|---|---|---|
| `LESCIENZE_LLM_URL` | OpenRouter | endpoint OpenAI-compatibile |
| `LESCIENZE_LLM_MODEL` | Muse 1.3 Contributor | modello veloce per pulizia OCR e vision |
| `LESCIENZE_LLM_EDITOR_MODEL` | `openai/gpt-oss-120b` | modello editoriale per aggiornamento e note |
| `LESCIENZE_IMAGE_MODEL` | FLUX 3 Klein | modello immagini |
| `LESCIENZE_IMAGE_PRICE` | `0.008` | prezzo per figura se il provider non lo pubblica |
| `LESCIENZE_LLM_KEY_FILE` | `llm.key` | file della chiave, scrivibile dall'onboarding |
| `LESCIENZE_LLM_WEB` | `true` | propone la ricerca web per l'aggiornamento |
| `LESCIENZE_ENHANCE_AUTO` | `false` | avvio automatico alla prima apertura (sconsigliato: è a pagamento) |
| `LESCIENZE_IMAGE_PRICE` | `0.008` | prezzo per figura se il provider non lo pubblica |
| `LESCIENZE_LLM_CONCURRENCY` | `8` | blocchi di testo in parallelo |
| `LESCIENZE_ENHANCE_IMAGES` | `true` | figure attive/disattive |
| `LESCIENZE_ORIGINAL_FIGURES` | `true` | solo figure originali |
| `LESCIENZE_CACHE_DIR` | `cache` | cache dei risultati e dei prezzi |

## Servizio systemd

Aggiungi le stesse variabili al file di ambiente del servizio, ad esempio
`/etc/lescienze-completo.env`, e assicurati che la cache e il file della
chiave siano scrivibili:

```
LESCIENZE_LLM_KEY_FILE=/opt/lescienze/llm.key
LESCIENZE_CACHE_DIR=/opt/lescienze/cache/complete
LESCIENZE_ENHANCE_IMAGES=true
```

```
ReadWritePaths=/opt/lescienze/cache/complete /opt/lescienze/llm.key
```

## Se qualcosa non funziona

- **Nessun banner AI**: manca un modello (`LESCIENZE_LLM_MODEL`) o la
  cache non è scrivibile. Controlla i log del server.
- **Banner «chiave non configurata»**: apri **AI** e inserisci la chiave;
  verifica che il servizio possa scrivere in `llm.key`.
- **Solo testo, nessuna figura**: `LESCIENZE_ENHANCE_IMAGES=false`,
  `pdfimages` assente o nessuna figura pertinente nel PDF.
- **Errori 429/401**: chiave non valida, revocata o limite OpenRouter
  raggiunto.
- **Costo effettivo «non riportato»**: il provider non ha restituito il
  campo `usage.cost`; i token restano visibili.
- **Download bloccati da Chrome**: sono export HTTP; il client usa blob
  locali, ma una policy restrittiva può richiedere HTTPS.
