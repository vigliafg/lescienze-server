package enhance

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"lescienze/internal/db"
	"lescienze/internal/llm"
)

// PromptVersion invalidates the cache when the instructions change.
const PromptVersion = "v7"

const cleanSystem = `Sei un editor esperto di testi scientifici italiani tratti dalla rivista "Le Scienze".
Ricevi un frammento OCR e devi correggere SOLO gli artefatti di riconoscimento:
accenti mancanti o sbagliati, apostrofi, spazi doppi o mancanti, lettere unite o
spezzate, punteggiatura, maiuscole ingiustificate, errori ortografici evidenti.

Regole assolute:
- NON riscrivere, NON riassumere, NON aggiungere e NON togliere frasi.
- Mantieni identici numeri, nomi propri, date, citazioni e ordine delle informazioni.
- Mantieni la struttura in paragrafi: separa i paragrafi con una riga vuota.
- Non inserire titoli, elenchi, commenti o spiegazioni.
- Restituisci esclusivamente il frammento corretto.`

const updateSystem = `Sei un editor scientifico italiano. Lavori su un articolo già
ripulito, pubblicato nel passato. Il testo originale deve restare INTEGRALE: non
riscriverlo, non riassumerlo, non eliminare o spostare frasi e paragrafi.

Devi aggiungere informazioni più recenti rispetto alla data di pubblicazione,
validate con la ricerca web:
- un riepilogo finale di 180-260 parole su cosa è cambiato dopo la pubblicazione;
- fino a 3 note brevi (1-3 frasi) da inserire dopo paragrafi specifici, ognuna
  con le fonti.

Regole:
- Usa solo informazioni confermate da fonti recenti e attendibili; niente
  supposizioni, niente notizie non verificate.
- Se non trovi aggiornamenti affidabili, scrivilo nel riepilogo e non aggiungere
  note.
- Italiano piano; niente markdown dentro i testi.
- Usa l'apostrofo nelle elisioni e nei troncamenti (dell'undici, l'esplorazione,
  un'orbita, quest'anno); non ometterlo.
- Non inventare numeri, date, primati o percentuali: se un dato non è
  confermato dalle fonti, omettilo.
- Le note devono aggiungere un dettaglio specifico non già presente nel
  riepilogo e riguardare sviluppi successivi alla pubblicazione: non il
  lancio, la costruzione o la preparazione.
- Cerca esplicitamente sul web gli sviluppi successivi alla pubblicazione
  (arrivo, scoperte, estensioni, conclusione). Se le fonti li riportano,
  aggiorna il riepilogo; non dire che non ci sono informazioni.
- Non spiegare cosa stai facendo e non mostrare il ragionamento.
- Rispondi SOLO con JSON valido, senza testo attorno (massimo 2 note):
{"summary":"...","sources":["https://..."],"notes":[{"after_paragraph":1,"text":"...","sources":["https://..."]}]}
after_paragraph è il numero del paragrafo (1-based) dopo cui inserire la nota.`

const figuresSystem = `Sei un art director di una rivista scientifica. Devi scegliere
tre illustrazioni per un articolo divulgativo.

Rispondi SOLO con JSON valido, senza markdown e senza testo attorno:
{"figures":[{"caption":"...","prompt":"...","after_paragraph":1}, ...]}

- Esattamente 3 elementi.
- caption: italiano, massimo 18 parole, descrive il concetto illustrato.
- prompt: inglese, 40-70 parole, per un'illustrazione editoriale scientifica
  pulita e coerente; niente testo nell'immagine, niente loghi, niente volti
  realistici di persone reali, niente fotografie d'archivio.
- after_paragraph: numero del paragrafo (1-based) dopo cui inserire la figura.`

// FigurePlan is one illustration proposed by the text model.
type FigurePlan struct {
	Caption        string `json:"caption"`
	Prompt         string `json:"prompt"`
	AfterParagraph int    `json:"after_paragraph"`
}

// Provider is the part of the LLM used by the enrichment pipeline. It is an
// interface so tests can replace it with a deterministic stub.
type Provider interface {
	// KeyPresent reports whether a usable API key is configured right now.
	KeyPresent() bool
	Clean(ctx context.Context, text string) (string, error)
	Update(ctx context.Context, src *db.Source, text string, web bool) (string, []Note, []string, error)
	Figures(ctx context.Context, src *db.Source, text string) ([]FigurePlan, error)
	DetectFigures(ctx context.Context, src *db.Source, pages []PageImage) ([]FigureRef, error)
	Image(ctx context.Context, prompt string) (string, []byte, error)
	ImageFromReference(ctx context.Context, mime string, data []byte, caption, aspect string) (string, []byte, error)
}

// KeyPresent reports whether the client has an API key.
func (p *OpenRouter) KeyPresent() bool {
	return p != nil && p.Client != nil && p.Client.HasKey()
}

// OpenRouter implements Provider with an OpenAI-compatible endpoint.
type OpenRouter struct {
	Client      *llm.Client
	TextModel   string // pulizia OCR e vision
	EditorModel string // aggiornamento e note
	ImageModel  string
	Web         bool
	Timeout     time.Duration
}

func (p *OpenRouter) editorModel() string {
	if p.EditorModel != "" {
		return p.EditorModel
	}
	return p.TextModel
}

func (p *OpenRouter) callCtx(parent context.Context) (context.Context, context.CancelFunc) {
	if p.Timeout <= 0 {
		p.Timeout = 3 * time.Minute
	}
	return context.WithTimeout(parent, p.Timeout)
}

func (p *OpenRouter) Clean(ctx context.Context, text string) (string, error) {
	c, cancel := p.callCtx(ctx)
	defer cancel()
	return p.Client.Chat(c, llm.ChatOptions{
		Model:       p.TextModel,
		System:      cleanSystem,
		User:        text,
		Temperature: 0.1,
		// I modelli con reasoning spendono parte del budget prima di scrivere
		// il testo: 8192 token troncano le risposte lunghe e la pulizia
		// fallisce per lunghezza.
		MaxTokens: 16384,
	})
}

func (p *OpenRouter) Update(ctx context.Context, src *db.Source, text string, web bool) (string, []Note, []string, error) {
	base := fmt.Sprintf("Titolo: %s\nAnno: %d\nNumero: %d\nAbstract: %s\n\nTesto OCR (grezzo: ignora gli errori di scansione):\n%s\n\nAggiungi gli aggiornamenti successivi al %d, con fonti.",
		src.Title, src.Year, src.Number, src.Abstract, text, src.Year)
	searchHint := fmt.Sprintf("\n\nPrima di rispondere cerca sul web con più query, per esempio:\n- %q\n- %q\n- %q\n- %q",
		fmt.Sprintf("%s dopo %d", src.Title, src.Year),
		fmt.Sprintf("%s scoperte", src.Title),
		fmt.Sprintf("%s risultati", src.Title),
		fmt.Sprintf("%s %d", src.Title, src.Year+10))
	user := base + searchHint

	web = web && p.Web
	if web {
		if sources, rerr := p.research(ctx, src); rerr == nil && len(sources) > 0 {
			if summary, notes, srcs, eerr := p.editorial(ctx, src, text, sources); eerr == nil && !noUpdates(summary) {
				return summary, notes, srcs, nil
			}
		}
	}
	run := func(withWeb bool, userText string) (string, []string, error) {
		cites := &llm.CitationCollector{}
		c, cancel := p.callCtx(llm.WithCitations(ctx, cites))
		defer cancel()
		out, err := p.Client.Chat(c, llm.ChatOptions{
			Model:       p.editorModel(),
			System:      updateSystem,
			User:        userText,
			Temperature: 0.1,
			MaxTokens:   12000,
			Web:         withWeb,
		})
		return out, cites.URLs(), err
	}

	out, cites, err := run(web, user)
	if err != nil && web {
		// Il plugin web non è disponibile per tutti i modelli: riprovo senza.
		out, cites, err = run(false, base)
	}
	if err != nil {
		return "", nil, nil, err
	}
	summary, notes, sources, err := parseUpdate(out)
	if err != nil {
		return "", nil, nil, err
	}

	// Se il modello non ha trovato aggiornamenti, fa un secondo tentativo
	// con query più esplicite: la ricerca web a volte restituisce solo
	// pagine dell'epoca.
	if web && noUpdates(summary) {
		retry := base + fmt.Sprintf("\n\nLe ricerche precedenti hanno restituito solo pagine del %d. Cerca invece sviluppi successivi con query come:\n- %q\n- %q\n- %q\nNon scrivere che non ci sono informazioni se queste fonti li riportano.",
			src.Year,
			fmt.Sprintf("%s %d", src.Title, src.Year+1),
			fmt.Sprintf("%s scoperte %d", src.Title, src.Year+10),
			fmt.Sprintf("%s conclusione", src.Title))
		out2, cites2, err2 := run(true, retry)
		if err2 == nil {
			if s2, n2, src2, perr := parseUpdate(out2); perr == nil && !noUpdates(s2) {
				summary, notes, sources = s2, n2, src2
				cites = cites2
			}
		}
	}

	if len(sources) == 0 {
		// Solo se il modello non ha indicato fonti usiamo le annotazioni
		// della ricerca: unirle tutte aggiungerebbe pagine non citate.
		sources = cites
	}
	// Le annotazioni della ricerca sono una riserva per le note: la
	// verifica terrà solo quelle che contengono davvero i dati della nota.
	for i := range notes {
		notes[i].Sources = filterURLs(append(notes[i].Sources, cites...))
	}
	return summary, notes, sources, nil
}

// noUpdates recognises the "I found nothing" summaries that deserve a second
// search attempt.
func noUpdates(s string) bool {
	l := strings.ToLower(s)
	for _, p := range []string{
		"non sono stati trovati", "non emergono informazioni", "nessuna informazione",
		"non è possibile aggiungere", "non sono disponibili informazioni",
		"non ci sono informazioni", "non è stato possibile trovare",
	} {
		if strings.Contains(l, p) {
			return true
		}
	}
	return false
}

func (p *OpenRouter) Figures(ctx context.Context, src *db.Source, text string) ([]FigurePlan, error) {
	c, cancel := p.callCtx(ctx)
	defer cancel()
	user := fmt.Sprintf("Titolo: %s\nAnno: %d\n\nTesto:\n%s\n\nScegli 3 concetti fondamentali e restituisci il JSON richiesto.",
		src.Title, src.Year, text)
	raw, err := p.Client.Chat(c, llm.ChatOptions{
		Model:       p.editorModel(),
		System:      figuresSystem,
		User:        user,
		Temperature: 0.4,
		MaxTokens:   4096,
	})
	if err != nil {
		return nil, err
	}
	return parseFigurePlans(raw)
}

const detectSystem = `Sei un editor scientifico. Analizza le pagine di una rivista e
individua SOLO le figure che illustrano davvero l'articolo indicato: fotografie
scientifiche, diagrammi, grafici, schemi, mappe o ricostruzioni collegate al
titolo e all'abstract.

ESCLUDI in modo rigoroso:
- pubblicità, inserzioni, pagine promozionali, banner, offerte, abbonamenti;
- foto di prodotti, copertine, loghi, marchi, libri o DVD in vendita;
- ritratti di redattori o personaggi non legati al contenuto;
- immagini decorative o di altri articoli.

Se una figura è ambigua o sembra pubblicitaria, NON includerla. Meglio meno
figure pertinenti che una pubblicità.

Rispondi SOLO con JSON valido, senza markdown:
{"figures":[{"page":1,"bbox":[x0,y0,x1,y1],"caption":"...","relevance":0.9}]}

- page: numero della pagina nell'ordine delle immagini fornite (1-based).
- bbox: coordinate normalizzate 0-1 rispetto alla pagina intera.
- caption: italiano, massimo 20 parole, spiega il legame con l'articolo.
- relevance: 0-1, quanto la figura è pertinente al testo (soglia 0.6).
- Massimo 3 figure, scegliendo le più grandi e informative.`

func (p *OpenRouter) DetectFigures(ctx context.Context, src *db.Source, pages []PageImage) ([]FigureRef, error) {
	if len(pages) == 0 {
		return nil, fmt.Errorf("nessuna pagina da analizzare")
	}
	c, cancel := p.callCtx(ctx)
	defer cancel()
	imgs := make([]llm.ImageInput, 0, len(pages))
	for _, pg := range pages {
		imgs = append(imgs, llm.ImageInput{MIME: "image/jpeg", Data: shrinkJPEG(pg.Data, 1400)})
	}
	user := fmt.Sprintf("Articolo: %s\nAnno: %d\nAbstract: %s\n\nLe immagini fornite sono %d pagine consecutive dello stesso numero. Individua solo le figure pertinenti a QUESTO articolo, ignorando pubblicità e promozioni. Restituisci il JSON richiesto.",
		src.Title, src.Year, src.Abstract, len(pages))
	raw, err := p.Client.Chat(c, llm.ChatOptions{
		Model:       p.TextModel,
		System:      detectSystem,
		User:        user,
		Images:      imgs,
		Temperature: 0.1,
		MaxTokens:   4096,
	})
	if err == nil {
		if refs, perr := parseFigureRefs(raw, len(pages)); perr == nil {
			return refs, nil
		}
	}

	// Il modello a volte tronca la risposta con molte pagine: riprovo una
	// pagina alla volta e unisco i risultati.
	refs := make([]FigureRef, 0, 3)
	for _, pg := range pages {
		c1, cancel := p.callCtx(ctx)
		raw1, err1 := p.Client.Chat(c1, llm.ChatOptions{
			Model:       p.TextModel,
			System:      detectSystem,
			User:        fmt.Sprintf("Articolo: %s\nAnno: %d\nAbstract: %s\n\nQuesta è UNA pagina dell'articolo. Individua solo le figure pertinenti, ignorando pubblicità. Restituisci il JSON richiesto.", src.Title, src.Year, src.Abstract),
			Images:      []llm.ImageInput{{MIME: "image/jpeg", Data: shrinkJPEG(pg.Data, 1400)}},
			Temperature: 0.1,
			MaxTokens:   2500,
		})
		cancel()
		if err1 != nil {
			continue
		}
		part, perr := parseFigureRefs(raw1, 1)
		if perr != nil {
			continue
		}
		for _, r := range part {
			r.Page = pg.Index
			refs = append(refs, r)
			if len(refs) == 3 {
				return refs, nil
			}
		}
	}
	if len(refs) == 0 {
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("nessuna figura riconosciuta (risposta di %d byte)", len(raw))
	}
	return refs, nil
}

func (p *OpenRouter) Image(ctx context.Context, prompt string) (string, []byte, error) {
	c, cancel := p.callCtx(ctx)
	defer cancel()
	return p.Client.Image(c, llm.ImageOptions{Model: p.ImageModel, Prompt: prompt, AspectRatio: "1:1", ImagesAPI: usesImagesAPI(p.ImageModel)})
}

func (p *OpenRouter) ImageFromReference(ctx context.Context, mime string, data []byte, caption, aspect string) (string, []byte, error) {
	c, cancel := p.callCtx(ctx)
	defer cancel()
	prompt := "Rigenera questa figura come illustrazione editoriale scientifica moderna e leggibile. " +
		"Mantieni il soggetto, la composizione e i colori principali della figura originale, ma elimina " +
		"testo illeggibile, artefatti di scansione, ingiallimento e bassa risoluzione. " +
		"Se il ritaglio contiene parti pubblicitarie, loghi o testi promozionali, escludili e ricostruisci solo la figura scientifica. " +
		"Stile pulito, alta leggibilità, nessun testo, nessun logo, nessun volto fotorealistico. " +
		"La figura rappresenta: " + caption + "."
	return p.Client.Image(c, llm.ImageOptions{
		Model:         p.ImageModel,
		Prompt:        prompt,
		AspectRatio:   aspect,
		ReferenceMIME: mime,
		Reference:     data,
		ImagesAPI:     usesImagesAPI(p.ImageModel),
	})
}

func usesImagesAPI(model string) bool {
	return strings.HasPrefix(model, "black-forest-labs/")
}

func parseFigureRefs(raw string, pages int) ([]FigureRef, error) {
	raw = strings.TrimSpace(raw)
	if i := strings.Index(raw, "{"); i > 0 {
		raw = raw[i:]
	}
	if i := strings.LastIndex(raw, "}"); i >= 0 {
		raw = raw[:i+1]
	}
	var payload struct {
		Figures []FigureRef `json:"figures"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return nil, fmt.Errorf("figure non valide: %w", err)
	}
	out := make([]FigureRef, 0, 3)
	for _, f := range payload.Figures {
		if f.Page < 1 || f.Page > pages {
			continue
		}
		for i := range f.BBox {
			if f.BBox[i] < 0 {
				f.BBox[i] = 0
			}
			if f.BBox[i] > 1 {
				f.BBox[i] = 1
			}
		}
		if f.BBox[2]-f.BBox[0] < 0.03 || f.BBox[3]-f.BBox[1] < 0.03 {
			continue
		}
		if f.Relevance > 0 && f.Relevance < 0.6 {
			continue
		}
		if strings.TrimSpace(f.Caption) == "" {
			f.Caption = "Figura originale"
		}
		out = append(out, f)
		if len(out) == 3 {
			break
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("nessuna figura riconosciuta")
	}
	return out, nil
}

// Note is one inline post-publication update.
type Note struct {
	AfterParagraph int      `json:"after_paragraph"`
	Text           string   `json:"text"`
	Sources        []string `json:"sources,omitempty"`
}

func parseUpdate(raw string) (string, []Note, []string, error) {
	raw = strings.TrimSpace(raw)
	var lastErr error

	// 1. JSON diretto (eventualmente dentro un blocco ```json).
	for _, candidate := range jsonCandidates(raw) {
		var payload struct {
			Summary string   `json:"summary"`
			Sources []string `json:"sources"`
			Notes   []Note   `json:"notes"`
		}
		if err := json.Unmarshal([]byte(candidate), &payload); err != nil {
			lastErr = err
			continue
		}
		if strings.TrimSpace(payload.Summary) == "" {
			continue
		}
		notes := make([]Note, 0, len(payload.Notes))
		for _, n := range payload.Notes {
			n.Text = strings.TrimSpace(n.Text)
			if n.Text == "" {
				continue
			}
			n.Sources = filterURLs(n.Sources)
			notes = append(notes, n)
		}
		notes = cleanNotes(notes)
		return cleanText(payload.Summary), notes, filterURLs(payload.Sources), nil
	}

	// 2. JSON troncato: recupero almeno il riepilogo e le fonti.
	if summary := salvageSummary(raw); summary != "" {
		return cleanText(summary), nil, filterURLs(urlRe.FindAllString(raw, -1)), nil
	}

	// 3. Il modello non ha risposto in JSON: uso il testo, togliendo le righe
	//    di ragionamento ("Preparo...", "Ho raccolto...", ...).
	text := stripMetaLines(raw)
	if text == "" {
		if lastErr != nil {
			return "", nil, nil, lastErr
		}
		return "", nil, nil, fmt.Errorf("aggiornamento vuoto")
	}
	summary, notes, sources, err := splitSources(text)
	if err != nil {
		return "", nil, nil, err
	}
	return cleanText(summary), cleanNotes(notes), sources, nil
}

// cleanText removes the markdown that the model sometimes adds (links,
// emphasis) so the article stays plain text.
func cleanText(s string) string {
	s = mdLinkRe.ReplaceAllString(s, "$1")
	s = strings.ReplaceAll(s, "**", "")
	s = strings.ReplaceAll(s, "__", "")
	s = strings.ReplaceAll(s, "`", "")
	s = urlRe.ReplaceAllString(s, "")
	return strings.Join(strings.Fields(s), " ")
}

func cleanNotes(notes []Note) []Note {
	for i := range notes {
		notes[i].Text = cleanText(notes[i].Text)
	}
	return notes
}

var urlRe = regexp.MustCompile(`https?://[^\s"'\\<>)]+`)
var mdLinkRe = regexp.MustCompile(`\[([^\]]*)\]\((https?://[^)\s]+)\)`)
var summaryRe = regexp.MustCompile(`(?s)"summary"\s*:\s*"((?:\\.|[^"\\])*)"`)

func jsonCandidates(raw string) []string {
	out := []string{}
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "{") {
		out = append(out, trimmed)
	}
	if i := strings.Index(raw, "{"); i >= 0 {
		if j := strings.LastIndex(raw, "}"); j > i {
			out = append(out, raw[i:j+1])
		}
	}
	// JSON doppiamente codificato come stringa.
	if i := strings.Index(raw, `"`); i >= 0 {
		if j := strings.LastIndex(raw, `"`); j > i {
			var decoded string
			if err := json.Unmarshal([]byte(raw[i:j+1]), &decoded); err == nil {
				out = append(out, jsonCandidates(decoded)...)
			}
		}
	}
	return out
}

func salvageSummary(raw string) string {
	m := summaryRe.FindStringSubmatch(raw)
	if m == nil {
		return ""
	}
	var summary string
	if err := json.Unmarshal([]byte(`"`+m[1]+`"`), &summary); err != nil {
		return ""
	}
	return strings.TrimSpace(summary)
}

func stripMetaLines(raw string) string {
	lines := strings.Split(raw, "\n")
	kept := make([]string, 0, len(lines))
	metaPrefixes := []string{
		"preparo", "ho raccolto", "ora apro", "sto ", "cerco", "verifico",
		"controllo", "raccolgo", "apro ", "leggo ", "consulto ",
	}
	for _, line := range lines {
		t := strings.ToLower(strings.TrimSpace(line))
		if t == "" {
			kept = append(kept, line)
			continue
		}
		skip := false
		for _, p := range metaPrefixes {
			if strings.HasPrefix(t, p) {
				skip = true
				break
			}
		}
		if !skip {
			kept = append(kept, line)
		}
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}
func filterURLs(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, u := range in {
		u = strings.TrimRight(strings.TrimSpace(u), ".,);")
		if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			continue
		}
		if seen[u] {
			continue
		}
		seen[u] = true
		out = append(out, u)
	}
	return out
}

func splitSources(raw string) (string, []Note, []string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil, nil, fmt.Errorf("aggiornamento vuoto")
	}
	var sources []string
	if i := strings.LastIndex(raw, "Fonti:"); i >= 0 {
		line := strings.TrimSpace(raw[i+len("Fonti:"):])
		raw = strings.TrimSpace(raw[:i])
		for _, f := range strings.FieldsFunc(line, func(r rune) bool {
			return r == ',' || r == ';' || r == ' ' || r == '\n'
		}) {
			if strings.HasPrefix(f, "http://") || strings.HasPrefix(f, "https://") {
				sources = append(sources, strings.TrimRight(f, ".,);"))
			}
		}
	}
	return raw, nil, sources, nil
}

func parseFigurePlans(raw string) ([]FigurePlan, error) {
	raw = strings.TrimSpace(raw)
	if i := strings.Index(raw, "{"); i > 0 {
		raw = raw[i:]
	}
	if i := strings.LastIndex(raw, "}"); i >= 0 {
		raw = raw[:i+1]
	}
	var payload struct {
		Figures []FigurePlan `json:"figures"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return nil, fmt.Errorf("piano figure non valido: %w", err)
	}
	if len(payload.Figures) == 0 {
		return nil, fmt.Errorf("il modello non ha proposto figure")
	}
	if len(payload.Figures) > 3 {
		payload.Figures = payload.Figures[:3]
	}
	return payload.Figures, nil
}
