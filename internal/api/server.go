// Package api implements the HTTP interface of the archive: JSON endpoints,
// the static user interface, the cover images and the PDF stream.
package api

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"lescienze/internal/aikey"
	"lescienze/internal/config"
	"lescienze/internal/db"
	"lescienze/internal/enhance"
	"lescienze/internal/media"
	"lescienze/internal/pricing"
	"lescienze/web"
)

// Server holds the dependencies shared by the HTTP handlers.
type Server struct {
	cfg       *config.Config
	log       *slog.Logger
	store     *db.Store
	media     media.Provider
	ui        fs.FS
	version   string
	mediaKind string
	pdf       bool
	enhancer  *enhance.Service
	keys      *aikey.Store
	prices    *pricing.Catalog
	verifyURL string // override for tests: endpoint used to check the key
	started   time.Time

	// Lazily computed by handleCoreManifest.
	coreOnce sync.Once
	coreSHA  string
	coreSize int64
	coreErr  error
}

// New builds a Server. cfg must be non-nil and already resolved by
// config.Load.
func New(cfg *config.Config, log *slog.Logger, version string, store *db.Store, provider media.Provider) *Server {
	kind := "none"
	if provider != nil {
		kind = string(provider.Kind())
	}
	return &Server{
		cfg:       cfg,
		log:       log,
		store:     store,
		media:     provider,
		ui:        web.FS,
		version:   version,
		mediaKind: kind,
		pdf:       kind != string(media.KindNone),
		started:   time.Now(),
	}
}

// SetEnhancer wires the optional LLM enrichment service.
func (s *Server) SetEnhancer(e *enhance.Service) { s.enhancer = e }

// SetAI wires the key store and the price catalog used by the onboarding page
// and by the per-article estimate.
func (s *Server) SetAI(keys *aikey.Store, prices *pricing.Catalog) {
	s.keys = keys
	s.prices = prices
}

// Handler returns the root HTTP handler with all routes registered.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/capabilities", s.handleCapabilities)
	mux.HandleFunc("GET /api/stats", s.withStore(s.handleStats))
	mux.HandleFunc("GET /api/volumes", s.withStore(s.handleVolumes))
	mux.HandleFunc("GET /api/issues", s.withStore(s.handleIssues))
	mux.HandleFunc("GET /api/authors", s.withStore(s.handleAuthors))
	mux.HandleFunc("GET /api/categories", s.withStore(s.handleCategories))
	mux.HandleFunc("GET /api/rubriche", s.withStore(s.handleRubriche))
	mux.HandleFunc("GET /api/search", s.withStore(s.handleSearch))
	mux.HandleFunc("GET /api/ai/status", s.handleAIStatus)
	mux.HandleFunc("GET /api/ai/history", s.handleAIHistory)
	mux.HandleFunc("POST /api/ai/key", s.handleAISetKey)
	mux.HandleFunc("DELETE /api/ai/key", s.handleAIDeleteKey)
	mux.HandleFunc("GET /api/article/{id}/enhanced", s.withStore(s.handleEnhanced))
	mux.HandleFunc("POST /api/article/{id}/enhance", s.withStore(s.handleEnhanceStart))
	mux.HandleFunc("GET /api/article/{id}/estimate", s.withStore(s.handleEstimate))
	mux.HandleFunc("GET /api/article/{id}/export", s.withStore(s.handleExport))
	mux.HandleFunc("GET /api/article/{id}/enhanced.html", s.withStore(s.handleEnhancedHTML))
	mux.HandleFunc("GET /api/article/{id}/enhanced.md", s.withStore(s.handleEnhancedMD))
	mux.HandleFunc("GET /api/article/{id}/print", s.withStore(s.handlePrint))
	mux.HandleFunc("GET /api/article/{id}", s.withStore(s.handleArticle))
	mux.HandleFunc("GET /api/issue/{id}", s.withStore(s.handleIssue))
	mux.HandleFunc("GET /api/author/{id}", s.withStore(s.handleAuthor))
	mux.HandleFunc("GET /api/category/{id}", s.withStore(s.handleCategory))
	mux.HandleFunc("GET /api/", s.handleUnknownAPI)
	mux.HandleFunc("GET /app/core.json", s.handleCoreManifest)
	mux.HandleFunc("GET /app/core.db", s.handleCoreDB)
	mux.HandleFunc("GET /app/", s.handleUnknownAPI)
	mux.HandleFunc("GET /pdf/{id}", s.handlePDF)
	mux.HandleFunc("GET /pdf/", s.handleUnknownPDF)
	mux.HandleFunc("GET /covers/{name}", s.handleCover)
	mux.HandleFunc("GET /", s.handleStatic)
	return s.withHeaders(mux)
}

// withStore rejects data endpoints when the archive database is not open,
// so a misconfigured server still answers with JSON instead of panicking.
func (s *Server) withStore(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.store == nil {
			writeError(w, http.StatusServiceUnavailable, "database non disponibile")
			return
		}
		next(w, r)
	}
}

func (s *Server) withHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"version":        s.version,
		"uptime_seconds": int(time.Since(s.started).Seconds()),
	})
}

func (s *Server) handleUnknownAPI(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotFound, "endpoint sconosciuto")
}

func (s *Server) handleCover(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if s.cfg.CoversDir == "" || !safeName(name) {
		writeError(w, http.StatusNotFound, "copertina non trovata")
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=604800")
	http.ServeFile(w, r, filepath.Join(s.cfg.CoversDir, name))
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	if !fs.ValidPath(name) {
		writeError(w, http.StatusNotFound, "risorsa non trovata")
		return
	}
	if _, err := fs.Stat(s.ui, name); err != nil {
		// Single page application: unknown paths fall back to index.html.
		name = "index.html"
	}
	if strings.HasSuffix(name, ".mjs") {
		// X-Content-Type-Options: nosniff makes the exact MIME type matter for
		// module scripts and module workers.
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	}
	if strings.HasSuffix(name, ".webmanifest") {
		w.Header().Set("Content-Type", "application/manifest+json")
	}
	f, err := s.ui.Open(name)
	if err != nil {
		writeError(w, http.StatusNotFound, "risorsa non trovata")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "errore interno")
		return
	}
	rs, ok := f.(io.ReadSeeker)
	if !ok {
		writeError(w, http.StatusInternalServerError, "errore interno")
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, st.Name(), st.ModTime(), rs)
}

// safeName accepts a plain file name without path separators or traversal.
func safeName(name string) bool {
	return name != "" &&
		name != "." && name != ".." &&
		!strings.ContainsAny(name, `/\`) &&
		path.Base(name) == name
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		// The status line is already sent; nothing else can be done here.
		_ = err
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg, "status": status})
}

// String describes the server for logs.
func (s *Server) String() string {
	return fmt.Sprintf("lescienze %s (db=%s, covers=%s, pdf=%v)",
		s.version, s.cfg.DBPath, s.cfg.CoversDir, s.cfg.PDFEnabled)
}
