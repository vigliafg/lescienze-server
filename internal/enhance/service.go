package enhance

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"lescienze/internal/db"
	"lescienze/internal/llm"
)

// SourceStore is the database surface needed by the service.
type SourceStore interface {
	Source(ctx context.Context, id int64) (*db.Source, error)
}

// Config configures the enrichment service.
type Config struct {
	CacheDir        string
	TextModel       string
	EditorModel     string
	ImageModel      string
	MaxFigures      int
	PDF             PDFProvider
	PDFImages       string
	OriginalFigures bool
	Images          bool
	Concurrency     int
}

// Options selects the paid parts of the pipeline. Cleaning the OCR text is
// always included; the update and the figures are opt-in so the price shown
// in the estimate matches what actually runs.
type Options struct {
	Web    bool `json:"web"`
	Images bool `json:"images"`
}

// Covers reports whether result options satisfy a request.
func (o Options) Covers(req Options) bool {
	return (!req.Web || o.Web) && (!req.Images || o.Images)
}

// Figure is one generated illustration, stored as base64 in the cache.
type Figure struct {
	Caption        string `json:"caption"`
	MIME           string `json:"mime"`
	Data           string `json:"data"`
	AfterParagraph int    `json:"after_paragraph"`
	Kind           string `json:"kind,omitempty"` // original | generated
}

// Enhanced is the cached result for one article.
type Enhanced struct {
	Version     int       `json:"version"`
	Key         string    `json:"key"`
	ArticleID   int64     `json:"article_id"`
	Title       string    `json:"title"`
	Year        int       `json:"year"`
	Number      int       `json:"number"`
	Month       string    `json:"month"`
	Authors     string    `json:"authors"`
	Model       string    `json:"model"`
	EditorModel string    `json:"editor_model,omitempty"`
	ImageModel  string    `json:"image_model"`
	Created     time.Time `json:"created"`
	Options     Options   `json:"options"`
	// Original marks a view built from the OCR text only: no AI disclaimers.
	Original   bool     `json:"original,omitempty"`
	Paragraphs []string `json:"paragraphs"`
	Update     string   `json:"update"`
	Sources    []string `json:"sources,omitempty"`
	Notes      []Note   `json:"notes,omitempty"`
	Figures    []Figure `json:"figures"`
	// Usage is the provider accounting for this result (tokens and exact cost
	// when OpenRouter reports it).
	Usage llm.Usage `json:"usage,omitempty"`
}

// Snapshot is the JSON-friendly state of a job.
type Snapshot struct {
	Status string `json:"status"`
	Step   string `json:"step"`
	Done   int    `json:"done"`
	Total  int    `json:"total"`
	Error  string `json:"error,omitempty"`
}

// Job tracks one article through the pipeline.
type Job struct {
	id     int64
	src    *db.Source
	key    string
	opts   Options
	mu     sync.Mutex
	status string
	step   string
	done   int
	total  int
	err    string
	result *Enhanced
}

// Snapshot returns the current job state for the HTTP layer.
func (j *Job) Snapshot() Snapshot { return j.snapshot() }

// Result returns the ready enhanced article, or nil.
func (j *Job) Result() *Enhanced { return j.resultCopy() }

func (j *Job) snapshot() Snapshot {
	j.mu.Lock()
	defer j.mu.Unlock()
	return Snapshot{Status: j.status, Step: j.step, Done: j.done, Total: j.total, Error: j.err}
}

func (j *Job) progress(status, step string, done, total int) {
	j.mu.Lock()
	j.status, j.step, j.done, j.total = status, step, done, total
	j.mu.Unlock()
}

func (j *Job) fail(err error) {
	j.mu.Lock()
	j.status, j.err = "error", err.Error()
	j.mu.Unlock()
}

func (j *Job) ready(e *Enhanced) {
	j.mu.Lock()
	j.status, j.step, j.result, j.err = "ready", "pronto", e, ""
	j.mu.Unlock()
}

func (j *Job) resultCopy() *Enhanced {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.result
}

// Service runs the text-cleaning, update and illustration pipeline.
type Service struct {
	store SourceStore
	prov  Provider
	cfg   Config
	log   *slog.Logger
	pdf   PDFProvider

	ctx    context.Context
	cancel context.CancelFunc

	mu    sync.Mutex
	jobs  map[int64]*Job
	queue chan *Job

	historyMu sync.RWMutex
	history   []HistoryEntry
}

// ErrNoText means the article has no OCR text to enhance.
var ErrNoText = errors.New("testo non disponibile")

// New creates the service and starts its single worker.
func New(cfg Config, store SourceStore, prov Provider, log *slog.Logger) (*Service, error) {
	if cfg.CacheDir == "" {
		return nil, errors.New("cache dir vuota")
	}
	if cfg.Images {
		if cfg.MaxFigures <= 0 {
			cfg.MaxFigures = 3
		}
	} else {
		cfg.MaxFigures = 0
	}
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = 3
	}
	if err := os.MkdirAll(filepath.Join(cfg.CacheDir, "enhance"), 0o755); err != nil {
		return nil, fmt.Errorf("cache LLM: %w", err)
	}
	if log == nil {
		log = slog.Default()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{
		store:  store,
		prov:   prov,
		cfg:    cfg,
		log:    log,
		pdf:    cfg.PDF,
		ctx:    ctx,
		cancel: cancel,
		jobs:   make(map[int64]*Job),
		queue:  make(chan *Job, 64),
	}
	s.loadHistory()
	go s.worker()
	return s, nil
}

// Close stops the worker.
func (s *Service) Close() {
	if s != nil {
		s.cancel()
	}
}

// Configured reports whether models and a provider are set (even without a
// key: the onboarding page can still save one).
func (s *Service) Configured() bool { return s != nil && s.prov != nil }

// Enabled reports whether the AI features can run right now.
func (s *Service) Enabled() bool { return s != nil && s.prov != nil && s.prov.KeyPresent() }

// Images reports whether the server can generate figures at all.
func (s *Service) Images() bool { return s != nil && s.cfg.Images }

// MaxFigures returns the configured limit of illustrations per article.
func (s *Service) MaxFigures() int {
	if s == nil {
		return 0
	}
	return s.cfg.MaxFigures
}

// DefaultOptions are the cheap defaults suggested by the server; the HTTP
// layer decides about the web search because it is a configuration flag.
func (s *Service) DefaultOptions() Options {
	if s == nil {
		return Options{}
	}
	return Options{Images: s.cfg.Images}
}

// Ensure returns the job for id, starting it if necessary. A cached result
// covering the requested options is reused for free.
func (s *Service) Ensure(ctx context.Context, id int64, opts Options) (*Job, error) {
	s.mu.Lock()
	if j, ok := s.jobs[id]; ok {
		// Un lavoro in corso o già pronto copre la richiesta: non ne avvio un
		// secondo. Se è pronto ma non copre le nuove opzioni, lo sostituisco.
		if j.snapshot().Status != "ready" || j.opts.Covers(opts) {
			s.mu.Unlock()
			return j, nil
		}
	}

	src, err := s.store.Source(ctx, id)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if src == nil {
		s.mu.Unlock()
		return nil, os.ErrNotExist
	}
	if strings.TrimSpace(src.Body) == "" {
		s.mu.Unlock()
		return nil, ErrNoText
	}

	key := s.cacheKey(src)
	if e, ok := s.loadCache(id, key); ok && e.Options.Covers(opts) {
		j := &Job{id: id, src: src, key: key, opts: e.Options, status: "ready", step: "pronto", result: e}
		s.jobs[id] = j
		s.mu.Unlock()
		return j, nil
	}

	j := &Job{id: id, src: src, key: key, opts: opts, status: "queued", step: "in coda"}
	s.jobs[id] = j
	s.mu.Unlock()

	select {
	case s.queue <- j:
	default:
		go func() { s.queue <- j }()
	}
	return j, nil
}

// Job returns the job already known for id, without starting one.
func (s *Service) Job(id int64) *Job {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.jobs[id]
}

// Cached returns the enhanced article only if it is already in the cache.
func (s *Service) Cached(ctx context.Context, id int64) (*Enhanced, error) {
	src, err := s.store.Source(ctx, id)
	if err != nil {
		return nil, err
	}
	if src == nil {
		return nil, os.ErrNotExist
	}
	key := s.cacheKey(src)
	if e, ok := s.loadCache(id, key); ok {
		return e, nil
	}
	return nil, os.ErrNotExist
}

func (s *Service) cacheKey(src *db.Source) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00%d\x00%s\x00%s",
		PromptVersion, s.cfg.TextModel, s.cfg.EditorModel, s.cfg.ImageModel,
		src.Year, src.Title, src.Body)
	return hex.EncodeToString(h.Sum(nil))
}

func (s *Service) cachePath(id int64) string {
	return filepath.Join(s.cfg.CacheDir, "enhance", fmt.Sprintf("%d.json", id))
}

// cacheVersion 2 records the options used to build the result; version 1
// entries are migrated by inferring them from their own content.
const cacheVersion = 2

func (s *Service) loadCache(id int64, key string) (*Enhanced, bool) {
	raw, err := os.ReadFile(s.cachePath(id))
	if err != nil {
		return nil, false
	}
	var e Enhanced
	if err := json.Unmarshal(raw, &e); err != nil {
		return nil, false
	}
	if e.Version == 1 && e.Key == key && len(e.Paragraphs) > 0 {
		e.Options = Options{Web: strings.TrimSpace(e.Update) != "", Images: len(e.Figures) > 0}
		e.Version = cacheVersion
	}
	if e.Version != cacheVersion || e.Key != key || len(e.Paragraphs) == 0 {
		return nil, false
	}
	if !s.cfg.Images && len(e.Figures) > 0 {
		return nil, false
	}
	return &e, true
}

func (s *Service) saveCache(e *Enhanced) error {
	raw, err := json.Marshal(e)
	if err != nil {
		return err
	}
	path := s.cachePath(e.ArticleID)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *Service) worker() {
	for {
		select {
		case <-s.ctx.Done():
			return
		case j := <-s.queue:
			s.process(j)
		}
	}
}

func (s *Service) process(j *Job) {
	ctx, cancel := context.WithTimeout(s.ctx, 45*time.Minute)
	defer cancel()
	usage := &llm.UsageCounter{}
	ctx = llm.WithUsage(ctx, usage)
	started := time.Now()

	src := j.src
	chunks := splitChunks(src.Body, 6000)
	if len(chunks) == 0 {
		j.fail(errors.New("testo vuoto"))
		return
	}

	wantImages := s.cfg.Images && j.opts.Images && s.cfg.MaxFigures > 0

	type figResult struct {
		figs []Figure
		err  error
	}
	figCh := make(chan figResult, 1)
	if wantImages && s.cfg.OriginalFigures {
		// Le figure partono subito: la vision e la generazione non dipendono
		// dal testo pulito e possono girare mentre l'LLM corregge l'OCR.
		go func() {
			figs, err := s.makeFigures(ctx, j, src, "", nil)
			figCh <- figResult{figs, err}
		}()
	}

	// L'aggiornamento non dipende dalla pulizia: parte subito sull'estratto
	// OCR e corre in parallelo a pulizia e figure.
	type updResult struct {
		update  string
		notes   []Note
		sources []string
		err     error
	}
	rawExcerpt := truncateRunes(src.Body, 12000)
	updCh := make(chan updResult, 1)
	if j.opts.Web {
		go func() {
			u, n, srcs, e := s.prov.Update(ctx, src, rawExcerpt, true)
			updCh <- updResult{u, n, srcs, e}
		}()
	} else {
		updCh <- updResult{}
	}

	paras, err := s.cleanAll(ctx, j, chunks)
	if err != nil {
		j.fail(err)
		return
	}
	cleanDone := time.Since(started)

	cleaned := strings.Join(paras, "\n\n")
	if wantImages && !s.cfg.OriginalFigures {
		figCh = make(chan figResult, 1)
		go func() {
			figs, err := s.makeFigures(ctx, j, src, cleaned, paras)
			figCh <- figResult{figs, err}
		}()
	}

	upd := <-updCh
	updDone := time.Since(started)
	if upd.err != nil {
		// L'aggiornamento è un extra: se fallisce il testo pulito resta valido.
		s.log.Warn("aggiornamento non disponibile", "article", src.ID, "err", upd.err)
		upd = updResult{}
	} else {
		upd.sources = filterAuthoritativeURLs(upd.sources)
		if len(upd.notes) > 0 {
			// Una nota resta solo se la sua fonte parla davvero di ciò che dice.
			upd.notes = s.verifyNotes(ctx, src.ID, src.Year, upd.notes)
		}
	}

	var figures []Figure
	if wantImages {
		fr := <-figCh
		if fr.err != nil {
			s.log.Warn("figure non disponibili", "article", src.ID, "err", fr.err)
		} else {
			figures = fr.figs
		}
	}
	figDone := time.Since(started)
	assignFigurePositions(figures, len(paras))
	rawParas := len(splitParagraphs(rawExcerpt))
	for i := range upd.notes {
		if rawParas > 0 && len(paras) > 0 {
			p := upd.notes[i].AfterParagraph
			upd.notes[i].AfterParagraph = (p*len(paras) + rawParas/2) / rawParas
		}
		upd.notes[i].AfterParagraph = clamp(upd.notes[i].AfterParagraph, 1, len(paras))
	}

	j.progress("composing", "composizione", 0, 1)
	e := &Enhanced{
		Version:     cacheVersion,
		Key:         j.key,
		ArticleID:   src.ID,
		Title:       src.Title,
		Year:        src.Year,
		Number:      src.Number,
		Month:       src.Month,
		Authors:     src.Authors,
		Model:       s.cfg.TextModel,
		EditorModel: s.cfg.EditorModel,
		ImageModel:  s.cfg.ImageModel,
		Created:     time.Now(),
		Options:     j.opts,
		Paragraphs:  paras,
		Update:      upd.update,
		Sources:     upd.sources,
		Notes:       upd.notes,
		Figures:     figures,
		Usage:       usage.Snapshot(),
	}
	if err := s.saveCache(e); err != nil {
		s.log.Warn("cache LLM non salvata", "article", src.ID, "err", err)
	} else {
		s.recordHistory(e)
	}
	j.ready(e)
	s.log.Info("articolo arricchito", "article", src.ID, "figure", len(figures),
		"paragrafi", len(paras), "secondi", int(time.Since(started).Seconds()),
		"clean_s", int(cleanDone.Seconds()), "update_s", int(updDone.Seconds()),
		"fig_s", int(figDone.Seconds()), "costo_usd", e.Usage.CostUSD)
}

// cleanAll cleans chunks in parallel (max 3) and returns the paragraphs in
// the original order.
func (s *Service) cleanAll(ctx context.Context, j *Job, chunks []string) ([]string, error) {
	results := make([][]string, len(chunks))
	sem := make(chan struct{}, s.cfg.Concurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	completed := 0

	for i, chunk := range chunks {
		wg.Add(1)
		go func(i int, chunk string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			out, err := s.prov.Clean(ctx, chunk)
			if err == nil {
				err = validateClean(chunk, out)
			}
			if err != nil {
				s.log.Warn("pulizia LLM, nuovo tentativo", "article", j.id, "chunk", i+1, "err", err)
				out, err = s.prov.Clean(ctx, chunk)
				if err == nil {
					err = validateClean(chunk, out)
				}
			}
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = fmt.Errorf("pulizia blocco %d: %w", i+1, err)
				}
				mu.Unlock()
				return
			}
			paras := splitParagraphs(out)
			for k := range paras {
				paras[k] = repairSplitWords(chunk, paras[k])
			}
			results[i] = paras
			mu.Lock()
			completed++
			done := completed
			mu.Unlock()
			j.progress("cleaning", fmt.Sprintf("pulizia OCR %d/%d", done, len(chunks)), done, len(chunks))
		}(i, chunk)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}

	var paras []string
	for _, part := range results {
		for _, p := range part {
			if p != "" {
				paras = append(paras, p)
			}
		}
	}
	if len(paras) == 0 {
		return nil, errors.New("pulizia senza testo")
	}
	return paras, nil
}

// assignFigurePositions distributes figures that have no explicit position.
func assignFigurePositions(figs []Figure, n int) {
	if n < 1 {
		return
	}
	for i := range figs {
		if figs[i].AfterParagraph <= 0 || figs[i].AfterParagraph > n {
			figs[i].AfterParagraph = clamp((i+1)*n/(len(figs)+1), 1, n)
		}
	}
}

// makeFigures prefers figures found in the original PDF, regenerated from
// their low-resolution scans; any missing figure is generated from the text.
func (s *Service) makeFigures(ctx context.Context, j *Job, src *db.Source, cleaned string, paras []string) ([]Figure, error) {
	if !s.cfg.Images || s.cfg.MaxFigures <= 0 {
		return nil, nil
	}
	// Modalità reference-only: le immagini esistono solo se rigenerate da
	// una figura originale del PDF. Niente illustrazioni inventate.
	if s.cfg.OriginalFigures {
		figs := s.originalFigures(ctx, j, src)
		if len(figs) > s.cfg.MaxFigures {
			figs = figs[:s.cfg.MaxFigures]
		}
		return figs, nil
	}

	out := []Figure{}
	need := s.cfg.MaxFigures
	j.progress("figures", "scelta delle figure", 0, 1)
	plans, err := s.prov.Figures(ctx, src, truncateRunes(cleaned, 12000))
	if err != nil || len(plans) == 0 {
		s.log.Warn("piano figure non disponibile, uso descrizioni generiche", "article", src.ID, "err", err)
		plans = fallbackPlans(src, need)
	} else if len(plans) > need {
		plans = plans[:need]
	}
	if len(plans) < need {
		plans = append(plans, fallbackPlans(src, need-len(plans))...)
	}

	for i, plan := range plans {
		j.progress("figures", fmt.Sprintf("illustrazione %d/%d", i+1, len(plans)), i, len(plans))
		mime, data, err := s.prov.Image(ctx, imagePrompt(plan))
		if err != nil {
			mime, data, err = s.prov.Image(ctx, imagePrompt(plan))
		}
		if err != nil {
			return nil, fmt.Errorf("illustrazione %d: %w", i+1, err)
		}
		mime, data = normalizeImage(mime, data)
		if len(data) > 8<<20 {
			return nil, fmt.Errorf("illustrazione %d troppo grande", i+1)
		}
		after := plan.AfterParagraph
		if after <= 0 {
			after = (i + 1) * len(paras) / (len(plans) + 1)
		}
		out = append(out, Figure{
			Caption:        plan.Caption,
			MIME:           mime,
			Data:           base64.StdEncoding.EncodeToString(data),
			AfterParagraph: clamp(after, 1, len(paras)),
			Kind:           "generated",
		})
	}
	return out, nil
}

// fallbackPlans builds generic, article-specific illustration prompts when
// the text model does not return a usable figure plan.
func fallbackPlans(src *db.Source, n int) []FigurePlan {
	base := src.Title
	if a := strings.TrimSpace(src.Abstract); a != "" {
		base += ". " + truncateRunes(a, 300)
	}
	captions := []string{
		"Il concetto centrale dell'articolo",
		"Un meccanismo scientifico descritto nel testo",
		"Applicazioni e prospettive future",
	}
	prompts := []string{
		"Editorial scientific illustration explaining the central concept of: " + base,
		"Detailed scientific diagram of a key mechanism described in: " + base,
		"Modern editorial illustration of applications and future perspectives of: " + base,
	}
	out := make([]FigurePlan, 0, n)
	for i := 0; i < n && i < 3; i++ {
		out = append(out, FigurePlan{Caption: captions[i], Prompt: prompts[i]})
	}
	return out
}

// originalFigures extracts page images, asks the vision model where the
// figures are, crops them and regenerates each one from its scan.
func (s *Service) originalFigures(ctx context.Context, j *Job, src *db.Source) []Figure {
	j.progress("figures", "figure originali", 0, 1)
	if s.pdf == nil || s.cfg.PDFImages == "" {
		s.log.Warn("figure originali non disponibili: manca il PDF o pdfimages", "article", src.ID)
		return nil
	}
	pdf, _, err := s.pdf.PDF(ctx, src.ID)
	if err != nil {
		s.log.Warn("PDF non leggibile per le figure originali", "article", src.ID, "err", err)
		return nil
	}
	dir, err := os.MkdirTemp(s.cfg.CacheDir, "pdf-")
	if err != nil {
		s.log.Warn("cartella temporanea per il PDF", "err", err)
		return nil
	}
	defer os.RemoveAll(dir)

	pages, err := extractPages(ctx, s.cfg.PDFImages, pdf, dir, 8)
	if err != nil {
		s.log.Warn("estrazione pagine non riuscita", "article", src.ID, "err", err)
		return nil
	}
	refs, err := s.prov.DetectFigures(ctx, src, pages)
	if err != nil {
		s.log.Warn("figure originali non riconosciute", "article", src.ID, "err", err)
		return nil
	}
	if len(refs) > s.cfg.MaxFigures {
		refs = refs[:s.cfg.MaxFigures]
	}

	type result struct {
		index int
		fig   Figure
		ok    bool
	}
	ch := make(chan result, len(refs))
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	for i, ref := range refs {
		wg.Add(1)
		go func(i int, ref FigureRef) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			if ref.Page < 1 || ref.Page > len(pages) {
				return
			}
			j.progress("figures", fmt.Sprintf("figura originale %d/%d", i+1, len(refs)), i, len(refs))
			mime, data, w, h, err := cropPage(pages[ref.Page-1], ref.BBox)
			if err != nil {
				s.log.Warn("ritaglio figura non riuscito", "article", src.ID, "page", ref.Page, "err", err)
				return
			}
			outMime, outData, err := s.prov.ImageFromReference(ctx, mime, data, ref.Caption, aspectFor(w, h))
			if err != nil {
				s.log.Warn("rigenerazione figura non riuscita", "article", src.ID, "page", ref.Page, "err", err)
				return
			}
			outMime, outData = normalizeImage(outMime, outData)
			if len(outData) > 8<<20 {
				return
			}
			ch <- result{
				index: i,
				fig: Figure{
					Caption: ref.Caption,
					MIME:    outMime,
					Data:    base64.StdEncoding.EncodeToString(outData),
					Kind:    "original",
				},
				ok: true,
			}
		}(i, ref)
	}
	wg.Wait()
	close(ch)

	byIndex := make(map[int]Figure, len(refs))
	for r := range ch {
		if r.ok {
			byIndex[r.index] = r.fig
		}
	}
	out := make([]Figure, 0, len(byIndex))
	for i := 0; i < len(refs); i++ {
		if f, ok := byIndex[i]; ok {
			out = append(out, f)
		}
	}
	return out
}

func splitChunks(body string, max int) []string {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	paras := splitParagraphs(body)
	var chunks []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			chunks = append(chunks, strings.TrimSpace(cur.String()))
			cur.Reset()
		}
	}
	for _, p := range paras {
		for len([]rune(p)) > max {
			head, tail := splitAtRune(p, max)
			if cur.Len() > 0 {
				flush()
			}
			chunks = append(chunks, head)
			p = tail
		}
		if p == "" {
			continue
		}
		if cur.Len() > 0 && cur.Len()+2+len(p) > max {
			flush()
		}
		if cur.Len() > 0 {
			cur.WriteString("\n\n")
		}
		cur.WriteString(p)
	}
	flush()
	return chunks
}

func splitAtRune(s string, max int) (string, string) {
	r := []rune(s)
	if len(r) <= max {
		return s, ""
	}
	cut := max
	for i := cut; i > max/2; i-- {
		if r[i-1] == '.' || r[i-1] == '!' || r[i-1] == '?' || r[i-1] == ' ' {
			cut = i
			break
		}
	}
	return strings.TrimSpace(string(r[:cut])), strings.TrimSpace(string(r[cut:]))
}

func splitParagraphs(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	parts := strings.Split(s, "\n\n")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// minCleanParagraphRunes is the average output paragraph length below which a
// response with many more paragraphs than the original looks fragmented.
const minCleanParagraphRunes = 120

func validateClean(in, out string) error {
	out = strings.TrimSpace(out)
	if out == "" {
		return errors.New("risposta vuota")
	}
	ri := utf8.RuneCountInString(in)
	ro := utf8.RuneCountInString(out)
	if ri == 0 {
		return nil
	}
	ratio := float64(ro) / float64(ri)
	if ratio < 0.80 || ratio > 1.25 {
		return fmt.Errorf("lunghezza fuori scala (%.2f)", ratio)
	}
	pin := len(splitParagraphs(in))
	pout := len(splitParagraphs(out))
	if pin > 1 {
		if pout < pin/2 {
			return fmt.Errorf("paragrafi incoerenti (%d → %d)", pin, pout)
		}
		// L'OCR può consegnare blocchi con pochi paragrafi molto lunghi: la
		// pulizia può ricostruire gli a capo mancanti e produrne di più.
		// Rifiutiamo solo la frammentazione in righe brevi, tipica di un
		// elenco o di una riscrittura.
		if pout > pin*2 && ro/pout < minCleanParagraphRunes {
			return fmt.Errorf("paragrafi incoerenti (%d → %d)", pin, pout)
		}
	}
	return nil
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func clamp(v, min, max int) int {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}
