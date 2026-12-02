package api

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"lescienze/internal/config"
	"lescienze/internal/db"
	"lescienze/internal/media"
)

// newPDFServer builds a server with a one-file directory pack and a minimal
// database that maps article ids to file names.
func newPDFServer(t *testing.T) (*Server, []byte) {
	t.Helper()
	dir := t.TempDir()
	payload := make([]byte, 1000)
	for i := range payload {
		payload[i] = byte('a' + i%26)
	}
	copy(payload, "%PDF-1.4")
	if err := os.WriteFile(filepath.Join(dir, "2002_411_7.pdf"), payload, 0o644); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(dir, "test.db")
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`CREATE TABLE articles (id INTEGER PRIMARY KEY, file TEXT NOT NULL, iso INTEGER NOT NULL DEFAULT 0)`,
		`INSERT INTO articles VALUES
			(1, '2002_411_7.pdf', 1),
			(2, 'manca.pdf', 1),
			(3, '', 1)`,
	}
	for _, q := range stmts {
		if _, err := raw.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	raw.Close()

	store, err := db.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	provider, err := media.OpenDirectory(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{PDFEnabled: true, ISOPath: "finto.iso", MediaDir: dir}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(cfg, log, "test", store, provider), payload
}

func TestPDFServing(t *testing.T) {
	srv, payload := newPDFServer(t)
	h := srv.Handler()

	rec := get(t, h, http.MethodGet, "/pdf/1")
	if rec.Code != http.StatusOK {
		t.Fatalf("atteso 200, ottenuto %d: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/pdf" {
		t.Errorf("content type = %q", ct)
	}
	if cl := rec.Header().Get("Content-Length"); cl != strconv.Itoa(len(payload)) {
		t.Errorf("content length = %q, atteso %d", cl, len(payload))
	}
	if ar := rec.Header().Get("Accept-Ranges"); ar != "bytes" {
		t.Errorf("accept-ranges = %q", ar)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, "inline;") ||
		!strings.Contains(cd, "2002_411_7.pdf") {
		t.Errorf("content disposition = %q", cd)
	}
	if !bytes.Equal(rec.Body.Bytes(), payload) {
		t.Errorf("corpo PDF diverso (%d byte)", rec.Body.Len())
	}

	rec = get(t, h, http.MethodGet, "/pdf/1?download=1")
	if cd := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment;") {
		t.Errorf("download: content disposition = %q", cd)
	}
}

func TestPDFHead(t *testing.T) {
	srv, payload := newPDFServer(t)
	rec := get(t, srv.Handler(), http.MethodHead, "/pdf/1")
	if rec.Code != http.StatusOK {
		t.Fatalf("atteso 200, ottenuto %d", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("HEAD ha restituito %d byte di corpo", rec.Body.Len())
	}
	if cl := rec.Header().Get("Content-Length"); cl != strconv.Itoa(len(payload)) {
		t.Errorf("content length = %q, atteso %d", cl, len(payload))
	}
}

func TestPDFRange(t *testing.T) {
	srv, payload := newPDFServer(t)
	h := srv.Handler()

	cases := []struct {
		header string
		start  int
		end    int
	}{
		{"bytes=10-19", 10, 19},
		{"bytes=990-", 990, 999},
		{"bytes=-10", 990, 999},
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodGet, "/pdf/1", nil)
		req.Header.Set("Range", c.header)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusPartialContent {
			t.Errorf("%s: atteso 206, ottenuto %d", c.header, rec.Code)
			continue
		}
		wantCR := "bytes " + strconv.Itoa(c.start) + "-" + strconv.Itoa(c.end) +
			"/" + strconv.Itoa(len(payload))
		if cr := rec.Header().Get("Content-Range"); cr != wantCR {
			t.Errorf("%s: content-range = %q, atteso %q", c.header, cr, wantCR)
		}
		if !bytes.Equal(rec.Body.Bytes(), payload[c.start:c.end+1]) {
			t.Errorf("%s: byte range errato (%d byte)", c.header, rec.Body.Len())
		}
		if cl := rec.Header().Get("Content-Length"); cl != strconv.Itoa(c.end-c.start+1) {
			t.Errorf("%s: content length = %q", c.header, cl)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/pdf/1", nil)
	req.Header.Set("Range", "bytes=2000-")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestedRangeNotSatisfiable {
		t.Errorf("range oltre la fine: atteso 416, ottenuto %d", rec.Code)
	}
	if cr := rec.Header().Get("Content-Range"); cr != "bytes */1000" {
		t.Errorf("416: content-range = %q", cr)
	}
}

func TestPDFErrors(t *testing.T) {
	srv, _ := newPDFServer(t)
	h := srv.Handler()

	for target, want := range map[string]string{
		"/pdf/2":   "non trovato",
		"/pdf/3":   "non disponibile",
		"/pdf/999": "non trovato",
		"/pdf/abc": "non trovat",
		"/pdf/1/x": "non trovato",
	} {
		rec := get(t, h, http.MethodGet, target)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: atteso 404, ottenuto %d", target, rec.Code)
			continue
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Errorf("%s: JSON non valido: %v", target, err)
			continue
		}
		msg, _ := body["error"].(string)
		if !strings.Contains(msg, want) {
			t.Errorf("%s: errore %q, atteso contenente %q", target, msg, want)
		}
	}
}

func TestPDFDisabled(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := New(&config.Config{PDFEnabled: false}, log, "test", nil, media.None{})
	rec := get(t, srv.Handler(), http.MethodGet, "/pdf/1")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("atteso 404, ottenuto %d", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if msg, _ := body["error"].(string); !strings.Contains(msg, "non disponibili") {
		t.Errorf("errore inatteso: %q", msg)
	}
}

func TestPDFFromISO(t *testing.T) {
	isoPath := os.Getenv("LESCIENZE_ISO")
	dbPath := os.Getenv("LESCIENZE_DB")
	if isoPath == "" || dbPath == "" {
		t.Skip("LESCIENZE_ISO o LESCIENZE_DB non impostati")
	}
	provider, err := media.New(isoPath, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { provider.Close() })
	store, err := db.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	cfg := &config.Config{PDFEnabled: true, ISOPath: isoPath}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := New(cfg, log, "test", store, provider).Handler()

	rec := get(t, h, http.MethodGet, "/pdf/1")
	if rec.Code != http.StatusOK {
		t.Fatalf("atteso 200, ottenuto %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.HasPrefix(rec.Body.String(), "%PDF-") {
		t.Error("il corpo non inizia con la firma PDF")
	}
	if rec.Body.Len() < 1024 {
		t.Errorf("PDF troppo corto: %d byte", rec.Body.Len())
	}

	req := httptest.NewRequest(http.MethodGet, "/pdf/1", nil)
	req.Header.Set("Range", "bytes=0-4")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusPartialContent || rr.Body.String() != "%PDF-" {
		t.Errorf("range ISO: status %d, corpo %q", rr.Code, rr.Body.String())
	}
}
