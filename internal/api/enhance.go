package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"time"

	"lescienze/internal/enhance"
	"lescienze/internal/llm"
)

type enhanceMeta struct {
	Model       string     `json:"model"`
	EditorModel string     `json:"editor_model,omitempty"`
	ImageModel  string     `json:"image_model"`
	Created     time.Time  `json:"created"`
	Figures     int        `json:"figures"`
	Notes       int        `json:"notes"`
	Sources     int        `json:"sources"`
	Year        int        `json:"year"`
	Usage       *llm.Usage `json:"usage,omitempty"`
}

func metaOf(e *enhance.Enhanced) enhanceMeta {
	m := enhanceMeta{
		Model: e.Model, EditorModel: e.EditorModel, ImageModel: e.ImageModel, Created: e.Created,
		Figures: len(e.Figures), Notes: len(e.Notes), Sources: len(e.Sources),
		Year: e.Year,
	}
	if e.Usage.Requests > 0 {
		u := e.Usage
		m.Usage = &u
	}
	return m
}

func readyPayload(e *enhance.Enhanced) map[string]any {
	return map[string]any{
		"status":  "ready",
		"html":    enhance.BodyHTML(e),
		"meta":    metaOf(e),
		"options": e.Options,
	}
}

// handleEnhanced returns the enriched article if it is already cached or a job
// is running. It never starts a job: the AI re-reading is opt-in and paid.
func (s *Server) handleEnhanced(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if s.enhancer == nil || !s.enhancer.Configured() {
		writeJSON(w, http.StatusOK, map[string]any{"status": "disabled"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	// Una versione già in cache si può leggere sempre, anche senza chiave:
	// mostrarla non costa nulla.
	if job := s.enhancer.Job(id); job != nil {
		snap := job.Snapshot()
		if snap.Status == "ready" {
			if e := job.Result(); e != nil {
				writeJSON(w, http.StatusOK, readyPayload(e))
				return
			}
		}
		writeJSON(w, http.StatusOK, snap)
		return
	}
	if e, err := s.enhancer.Cached(ctx, id); err == nil {
		writeJSON(w, http.StatusOK, readyPayload(e))
		return
	}
	if !s.enhancer.Enabled() {
		writeJSON(w, http.StatusOK, map[string]any{
			"status": "no_key", "images": s.enhancer.Images(), "web": s.cfg.LLMWeb,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "idle", "images": s.enhancer.Images(), "web": s.cfg.LLMWeb,
	})
}

type enhanceRequest struct {
	Web    *bool `json:"web"`
	Images *bool `json:"images"`
}

// handleEnhanceStart starts the paid pipeline after an explicit request from
// the user (who has already seen the estimate).
func (s *Server) handleEnhanceStart(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if s.enhancer == nil || !s.enhancer.Configured() {
		writeError(w, http.StatusServiceUnavailable, "funzioni AI non configurate")
		return
	}
	if !s.enhancer.Enabled() {
		writeError(w, http.StatusServiceUnavailable, "chiave OpenRouter non configurata")
		return
	}

	var req enhanceRequest
	if r.Body != nil {
		dec := json.NewDecoder(io.LimitReader(r.Body, 16<<10))
		_ = dec.Decode(&req)
	}
	opts := enhance.Options{Web: s.cfg.LLMWeb, Images: s.enhancer.Images()}
	if req.Web != nil {
		opts.Web = *req.Web
	}
	if req.Images != nil {
		opts.Images = *req.Images
	}
	opts.Images = opts.Images && s.enhancer.Images() && s.pdf

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	job, err := s.enhancer.Ensure(ctx, id, opts)
	if err != nil {
		switch {
		case errors.Is(err, os.ErrNotExist):
			writeError(w, http.StatusNotFound, "articolo non trovato")
		case errors.Is(err, enhance.ErrNoText):
			writeError(w, http.StatusConflict, "articolo senza testo OCR")
		default:
			s.fail(w, "arricchimento", err)
		}
		return
	}
	writeJSON(w, http.StatusAccepted, job.Snapshot())
}

// handleExport downloads the original or the enriched article in one of the
// requested formats.
func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	format := r.URL.Query().Get("format")
	if format == "" {
		format = "md"
	}
	variant := r.URL.Query().Get("variant")
	if variant == "" {
		variant = "original"
	}
	s.serveExport(w, r, id, format, variant)
}

func (s *Server) serveExport(w http.ResponseWriter, r *http.Request, id int64, format, variant string) {
	src, err := s.store.Source(r.Context(), id)
	if err != nil || src == nil {
		writeError(w, http.StatusNotFound, "articolo non trovato")
		return
	}

	var e *enhance.Enhanced
	if variant == "enhanced" {
		if s.enhancer == nil || !s.enhancer.Configured() {
			writeError(w, http.StatusServiceUnavailable, "funzioni AI non configurate")
			return
		}
		e, err = s.enhancer.Cached(r.Context(), id)
		if err != nil {
			writeError(w, http.StatusConflict, "versione migliorata non ancora pronta")
			return
		}
	} else if variant == "original" {
		if len(src.Body) == 0 {
			writeError(w, http.StatusConflict, "articolo senza testo OCR")
			return
		}
		e = enhance.Original(src)
	} else {
		writeError(w, http.StatusBadRequest, "variante non valida")
		return
	}

	w.Header().Set("Cache-Control", "private, no-store")
	switch format {
	case "html":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+enhance.Filename(src, "html")+`"`)
		_, _ = w.Write([]byte(enhance.FullHTML(src, e, false)))
	case "md":
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+enhance.Filename(src, "md")+`"`)
		_, _ = w.Write([]byte(enhance.BodyMarkdown(e)))
	case "txt":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+enhance.Filename(src, "txt")+`"`)
		_, _ = w.Write([]byte(enhance.BodyText(e)))
	default:
		writeError(w, http.StatusBadRequest, "formato non valido")
	}
}

// handleEnhancedHTML downloads the enhanced article as a single HTML file.
func (s *Server) handleEnhancedHTML(w http.ResponseWriter, r *http.Request) {
	if !s.enhancerReady(w) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	s.serveExport(w, r, id, "html", "enhanced")
}

// handleEnhancedMD downloads the enhanced article as Markdown with data-URI images.
func (s *Server) handleEnhancedMD(w http.ResponseWriter, r *http.Request) {
	if !s.enhancerReady(w) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	s.serveExport(w, r, id, "md", "enhanced")
}

// handlePrint serves the print-ready HTML: the browser opens the print dialog.
func (s *Server) handlePrint(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	variant := r.URL.Query().Get("variant")
	if variant == "" {
		variant = "enhanced"
	}
	src, err := s.store.Source(r.Context(), id)
	if err != nil || src == nil {
		writeError(w, http.StatusNotFound, "articolo non trovato")
		return
	}
	var e *enhance.Enhanced
	if variant == "original" {
		if len(src.Body) == 0 {
			writeError(w, http.StatusConflict, "articolo senza testo OCR")
			return
		}
		e = enhance.Original(src)
	} else {
		if !s.enhancerReady(w) {
			return
		}
		e, err = s.enhancer.Cached(r.Context(), id)
		if err != nil {
			writeError(w, http.StatusConflict, "versione migliorata non ancora pronta")
			return
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(enhance.FullHTML(src, e, true)))
}

func (s *Server) enhancerReady(w http.ResponseWriter) bool {
	if s.enhancer == nil || !s.enhancer.Configured() || !s.enhancer.Enabled() {
		writeError(w, http.StatusServiceUnavailable, "funzioni AI non configurate")
		return false
	}
	return true
}
