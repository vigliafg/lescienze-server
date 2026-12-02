package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"lescienze/internal/config"
)

func TestCoreManifestAndDownload(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "library.db")
	content := []byte("SQLite format 3\x00 fake archive database for the download endpoint")
	if err := os.WriteFile(dbPath, content, 0o644); err != nil {
		t.Fatal(err)
	}
	srv := newTestServer(t, &config.Config{DBPath: dbPath})
	h := srv.Handler()

	rec := get(t, h, http.MethodGet, "/app/core.json")
	if rec.Code != http.StatusOK {
		t.Fatalf("manifest: atteso 200, ottenuto %d", rec.Code)
	}
	var m coreManifest
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("manifest JSON: %v", err)
	}
	wantSum := sha256.Sum256(content)
	wantHash := hex.EncodeToString(wantSum[:])
	if m.Size != int64(len(content)) || m.SHA256 != wantHash {
		t.Errorf("manifest inatteso: %+v (atteso size=%d sha=%s)", m, len(content), wantHash)
	}
	if m.URL != "/app/core.db" || m.Version != wantHash[:12] {
		t.Errorf("url/version inattesi: %+v", m)
	}
	if et := rec.Header().Get("ETag"); et != `"`+wantHash+`"` {
		t.Errorf("ETag inatteso: %q", et)
	}

	rec = get(t, h, http.MethodGet, "/app/core.db")
	if rec.Code != http.StatusOK {
		t.Fatalf("download: atteso 200, ottenuto %d", rec.Code)
	}
	if got := rec.Body.String(); got != string(content) {
		t.Errorf("contenuto scaricato diverso")
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/octet-stream" {
		t.Errorf("content type inatteso: %q", ct)
	}

	req := httptest.NewRequest(http.MethodGet, "/app/core.db", nil)
	req.Header.Set("Range", "bytes=0-5")
	rrec := httptest.NewRecorder()
	h.ServeHTTP(rrec, req)
	if rrec.Code != http.StatusPartialContent {
		t.Fatalf("range: atteso 206, ottenuto %d", rrec.Code)
	}
	if got := rrec.Body.String(); got != "SQLite" {
		t.Errorf("range inatteso: %q", got)
	}

	head := httptest.NewRequest(http.MethodHead, "/app/core.db", nil)
	hrec := httptest.NewRecorder()
	h.ServeHTTP(hrec, head)
	if hrec.Code != http.StatusOK {
		t.Errorf("HEAD: atteso 200, ottenuto %d", hrec.Code)
	}
}

func TestCoreMissingDatabase(t *testing.T) {
	srv := newTestServer(t, &config.Config{DBPath: filepath.Join(t.TempDir(), "nope.db")})
	h := srv.Handler()
	for _, path := range []string{"/app/core.json", "/app/core.db"} {
		rec := get(t, h, http.MethodGet, path)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: atteso 404, ottenuto %d", path, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
			t.Errorf("%s: content type %q", path, ct)
		}
	}
	rec := get(t, h, http.MethodGet, "/app/sconosciuto")
	if rec.Code != http.StatusNotFound {
		t.Errorf("rotta sconosciuta: atteso 404, ottenuto %d", rec.Code)
	}
}
