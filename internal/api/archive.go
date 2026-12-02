package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"lescienze/internal/db"
)

// handleStats returns the archive totals.
func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	sm, err := s.store.Summary(ctx, s.pdf)
	if err != nil {
		s.fail(w, "statistiche", err)
		return
	}
	writeJSON(w, http.StatusOK, sm)
}

// handleCapabilities tells the clients what this server can do.
func (s *Server) handleCapabilities(w http.ResponseWriter, r *http.Request) {
	configured, ready, images := false, false, false
	if s.enhancer != nil {
		configured = s.enhancer.Configured()
		ready = s.enhancer.Enabled()
		images = s.enhancer.Images()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version":        s.version,
		"pdf":            s.pdf,
		"media":          s.mediaKind,
		"auth":           s.cfg.User != "",
		"max_per_page":   db.MaxPerPage,
		"llm":            ready,
		"llm_ready":      ready,
		"llm_configured": configured,
		"llm_images":     images,
		"llm_web":        s.cfg.LLMWeb,
		"enhance_auto":   s.cfg.EnhanceAuto,
		"llm_text":       s.cfg.LLMModel,
		"llm_image":      s.cfg.ImageModel,
		"image_price":    s.cfg.ImagePrice,
	})
}

// handleVolumes returns the yearly index.
func (s *Server) handleVolumes(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	vols, err := s.store.Volumes(ctx)
	if err != nil {
		s.fail(w, "volumi", err)
		return
	}
	writeJSON(w, http.StatusOK, vols)
}

// handleIssues returns the issues of a year.
func (s *Server) handleIssues(w http.ResponseWriter, r *http.Request) {
	year, err := strconv.Atoi(r.URL.Query().Get("year"))
	if err != nil {
		writeJSON(w, http.StatusOK, []db.IssueSummary{})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	issues, err := s.store.IssuesByYear(ctx, year)
	if err != nil {
		s.fail(w, "numeri", err)
		return
	}
	writeJSON(w, http.StatusOK, issues)
}

// handleAuthors returns the author index.
func (s *Server) handleAuthors(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	authors, err := s.store.Authors(ctx)
	if err != nil {
		s.fail(w, "autori", err)
		return
	}
	writeJSON(w, http.StatusOK, authors)
}

// handleCategories returns the category index.
func (s *Server) handleCategories(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	cats, err := s.store.Categories(ctx)
	if err != nil {
		s.fail(w, "categorie", err)
		return
	}
	writeJSON(w, http.StatusOK, cats)
}

// handleRubriche returns the column index.
func (s *Server) handleRubriche(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	rubs, err := s.store.Rubriche(ctx)
	if err != nil {
		s.fail(w, "rubriche", err)
		return
	}
	writeJSON(w, http.StatusOK, rubs)
}

// handleSearch parses the query string and runs a full-text search.
func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	vals := r.URL.Query()
	q := db.SearchQuery{
		Q:        vals.Get("q"),
		Mode:     vals.Get("mode"),
		Prefix:   boolParam(vals.Get("prefix"), false),
		Fulltext: boolParam(vals.Get("fulltext"), true),
		Sort:     vals.Get("sort"),
		Page:     intParam(vals.Get("page"), 1),
		Per:      intParam(vals.Get("per"), 20),
		Years:    intParams(vals.Get("years")),
		Cats:     intParams(vals.Get("cats")),
		Authors:  intParams(vals.Get("authors")),
		Rubriche: intParams(vals.Get("rubriche")),
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	res, err := s.store.Search(ctx, q)
	if err != nil {
		s.fail(w, "ricerca", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleArticle returns a single article, optionally highlighting the search
// terms that led to it.
func (s *Server) handleArticle(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	vals := r.URL.Query()
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	a, err := s.store.Article(ctx, id, vals.Get("q"), vals.Get("mode"), boolParam(vals.Get("prefix"), false))
	if err != nil {
		s.fail(w, "articolo", err)
		return
	}
	if a == nil {
		writeError(w, http.StatusNotFound, "articolo non trovato")
		return
	}
	writeJSON(w, http.StatusOK, a)
}

// handleIssue returns an issue with its table of contents.
func (s *Server) handleIssue(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	iss, err := s.store.Issue(ctx, id)
	if err != nil {
		s.fail(w, "numero", err)
		return
	}
	if iss == nil {
		writeError(w, http.StatusNotFound, "numero non trovato")
		return
	}
	writeJSON(w, http.StatusOK, iss)
}

// handleAuthor returns one author and their articles.
func (s *Server) handleAuthor(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	a, err := s.store.AuthorDetail(ctx, id)
	if err != nil {
		s.fail(w, "autore", err)
		return
	}
	if a == nil {
		writeError(w, http.StatusNotFound, "autore non trovato")
		return
	}
	writeJSON(w, http.StatusOK, a)
}

// handleCategory returns one category and its articles.
func (s *Server) handleCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	c, err := s.store.CategoryDetail(ctx, id)
	if err != nil {
		s.fail(w, "categoria", err)
		return
	}
	if c == nil {
		writeError(w, http.StatusNotFound, "categoria non trovata")
		return
	}
	writeJSON(w, http.StatusOK, c)
}

// pathID extracts and validates the numeric id of the current route.
func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "risorsa non trovata")
		return 0, false
	}
	return id, true
}

func intParam(raw string, def int) int {
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return n
}

func boolParam(raw string, def bool) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "on", "yes":
		return true
	case "0", "false", "off", "no":
		return false
	}
	return def
}

// intParams parses the comma separated integer lists used by the filters.
func intParams(raw string) []int {
	out := []int{}
	for _, chunk := range strings.Split(raw, ",") {
		chunk = strings.TrimSpace(chunk)
		if chunk == "" {
			continue
		}
		n, err := strconv.Atoi(chunk)
		if err != nil || n <= 0 {
			continue
		}
		out = append(out, n)
	}
	return out
}

// fail logs an internal error and returns a generic JSON response.
func (s *Server) fail(w http.ResponseWriter, what string, err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	s.log.Error("errore "+what, "err", err)
	writeError(w, http.StatusInternalServerError, "errore interno")
}
