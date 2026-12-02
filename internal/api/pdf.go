package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"lescienze/internal/media"
)

// handlePDF streams an article PDF directly from the media pack. Range
// requests, HEAD, Content-Length and Content-Range are handled by
// http.ServeContent on the seeking reader returned by the provider.
func (s *Server) handlePDF(w http.ResponseWriter, r *http.Request) {
	if !s.pdf || s.media == nil || s.media.Kind() == media.KindNone {
		writeError(w, http.StatusNotFound, "PDF non disponibili in questa versione")
		return
	}
	if s.store == nil {
		writeError(w, http.StatusServiceUnavailable, "database non disponibile")
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	name, _, found, err := s.store.FileForArticle(ctx, id)
	if err != nil {
		s.fail(w, "pdf", err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "articolo non trovato")
		return
	}
	if name == "" {
		writeError(w, http.StatusNotFound, "PDF non disponibile per questo articolo")
		return
	}

	reader, _, err := s.media.Open(name)
	if err != nil {
		s.log.Warn("PDF assente dal supporto", "id", id, "file", name, "err", err)
		writeError(w, http.StatusNotFound, "PDF non trovato: "+name)
		return
	}
	defer reader.Close()

	disposition := "inline"
	if boolParam(r.URL.Query().Get("download"), false) {
		disposition = "attachment"
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf("%s; filename=%q", disposition, sanitizeFilename(name)))
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("Accept-Ranges", "bytes")
	http.ServeContent(w, r, name, time.Time{}, reader)
}

func (s *Server) handleUnknownPDF(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotFound, "pdf non trovato")
}

// sanitizeFilename strips characters that would break the quoted filename
// parameter; archive names are plain ASCII, so this is only defensive.
func sanitizeFilename(name string) string {
	return strings.NewReplacer(`"`, "", `\`, "", "\r", "", "\n", "").Replace(name)
}
