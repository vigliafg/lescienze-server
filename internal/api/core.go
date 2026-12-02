package api

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"time"
)

// coreManifest describes the database that the Android app downloads on
// first run. The hash is content-addressed: the app can resume a download,
// verify it and keep the old copy if the new one is corrupt.
type coreManifest struct {
	File    string `json:"file"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
	Version string `json:"version"`
	URL     string `json:"url"`
}

// coreHash hashes the database once per process. The archive database is
// immutable at runtime, so caching avoids re-reading 256 MB on every
// manifest request.
func (s *Server) coreHash() (string, int64, error) {
	s.coreOnce.Do(func() {
		f, err := os.Open(s.cfg.DBPath)
		if err != nil {
			s.coreErr = err
			return
		}
		defer f.Close()

		st, err := f.Stat()
		if err != nil {
			s.coreErr = err
			return
		}
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			s.coreErr = err
			return
		}
		s.coreSHA = hex.EncodeToString(h.Sum(nil))
		s.coreSize = st.Size()
	})
	return s.coreSHA, s.coreSize, s.coreErr
}

// handleCoreManifest returns size and checksum of the downloadable database.
func (s *Server) handleCoreManifest(w http.ResponseWriter, r *http.Request) {
	hash, size, err := s.coreHash()
	if err != nil {
		writeError(w, http.StatusNotFound, "database non disponibile")
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("ETag", `"`+hash+`"`)
	writeJSON(w, http.StatusOK, coreManifest{
		File:    "library.db",
		Size:    size,
		SHA256:  hash,
		Version: hash[:12],
		URL:     "/app/core.db",
	})
}

// handleCoreDB streams the database itself. ServeContent handles Range,
// HEAD and conditional requests, so the Android downloader can resume an
// interrupted transfer.
func (s *Server) handleCoreDB(w http.ResponseWriter, r *http.Request) {
	f, err := os.Open(s.cfg.DBPath)
	if err != nil {
		writeError(w, http.StatusNotFound, "database non disponibile")
		return
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database non leggibile")
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="library.db"`)
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "library.db", st.ModTime().UTC().Truncate(time.Second), f)
}
