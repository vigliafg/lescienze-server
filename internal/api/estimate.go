package api

import (
	"context"
	"net/http"
	"time"

	"lescienze/internal/enhance"
	"lescienze/internal/pricing"
)

// handleEstimate shows the expected cost of one AI re-reading before the user
// confirms it. It never starts a job.
func (s *Server) handleEstimate(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if s.enhancer == nil || !s.enhancer.Configured() {
		writeError(w, http.StatusBadRequest, "funzioni AI non configurate sul server")
		return
	}

	web := boolParam(r.URL.Query().Get("web"), s.cfg.LLMWeb)
	images := boolParam(r.URL.Query().Get("images"), s.enhancer.Images() && s.pdf)
	images = images && s.enhancer.Images() && s.pdf

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	if e, err := s.enhancer.Cached(ctx, id); err == nil {
		if e.Options.Covers(enhance.Options{Web: web, Images: images}) {
			writeJSON(w, http.StatusOK, map[string]any{
				"cached":      true,
				"key_ready":   s.enhancer.Enabled(),
				"web":         e.Options.Web,
				"images":      e.Options.Images,
				"figures":     len(e.Figures),
				"created":     e.Created,
				"usage":       e.Usage,
				"total_min":   0.0,
				"total_max":   0.0,
				"currency":    "USD",
				"text_model":  e.Model,
				"image_model": e.ImageModel,
			})
			return
		}
	}

	src, err := s.store.Source(ctx, id)
	if err != nil {
		s.fail(w, "stima dei costi", err)
		return
	}
	if src == nil {
		writeError(w, http.StatusNotFound, "articolo non trovato")
		return
	}
	if len(src.Body) == 0 {
		writeError(w, http.StatusConflict, "articolo senza testo OCR")
		return
	}

	text, textSource := s.prices.Get(ctx, s.cfg.LLMModel)
	editor, editorSource := text, textSource
	if s.cfg.EditorModel != "" && s.cfg.EditorModel != s.cfg.LLMModel {
		editor, editorSource = s.prices.Get(ctx, s.cfg.EditorModel)
	}
	image, imgSource := pricing.Model{}, textSource
	if images && s.cfg.ImageModel != "" {
		image, imgSource = s.prices.Get(ctx, s.cfg.ImageModel)
	}

	est := enhance.EstimateArticle(enhance.EstimateInput{
		Body:       src.Body,
		Web:        web,
		Images:     images,
		MaxFigures: s.enhancer.MaxFigures(),
		Pages:      8,
		HasPDF:     s.pdf,
	}, text, editor, image, s.cfg.ImagePrice)

	writeJSON(w, http.StatusOK, map[string]any{
		"cached":           false,
		"key_ready":        s.enhancer.Enabled(),
		"web":              web,
		"web_available":    s.cfg.LLMWeb,
		"images":           images,
		"images_available": s.enhancer.Images() && s.pdf,
		"text_model":       s.cfg.LLMModel,
		"editor_model":     s.cfg.EditorModel,
		"image_model":      s.cfg.ImageModel,
		"pricing_source":   textSource,
		"editor_source":    editorSource,
		"image_source":     imgSource,
		"text_prices": map[string]any{
			"prompt_per_million":     text.Prompt * 1e6,
			"completion_per_million": text.Completion * 1e6,
			"web_search":             text.WebSearch,
		},
		"editor_prices": map[string]any{
			"prompt_per_million":     editor.Prompt * 1e6,
			"completion_per_million": editor.Completion * 1e6,
			"web_search":             pricing.WebSearchCost(editor),
		},
		"image_unit_price": est.ImagePrice,
		"chars":            est.Chars,
		"chunks":           est.Chunks,
		"pages":            est.Pages,
		"figures":          est.Figures,
		"lines":            est.Lines,
		"total_min":        est.TotalMin,
		"total_max":        est.TotalMax,
		"currency":         est.Currency,
	})
}
