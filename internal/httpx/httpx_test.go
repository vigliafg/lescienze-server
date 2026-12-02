package httpx

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func captureLog() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})), &buf
}

func TestLoggingLevelsAndPrivacy(t *testing.T) {
	log, buf := captureLog()
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/missing":
			w.WriteHeader(http.StatusNotFound)
		case "/broken":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			_, _ = w.Write([]byte("ok"))
		}
	})
	h := Logging(log, next)

	for _, target := range []string{"/ok?q=segreto", "/missing", "/broken"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	}

	out := buf.String()
	for _, want := range []string{"status=200", "status=404", "status=500", "level=ERROR", "level=WARN"} {
		if !strings.Contains(out, want) {
			t.Errorf("log privo di %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "segreto") {
		t.Error("il query string non deve finire nei log")
	}
	if !strings.Contains(out, "path=/ok") {
		t.Errorf("path mancante nei log:\n%s", out)
	}
}

func TestRecovery(t *testing.T) {
	log, buf := captureLog()
	h := Recovery(log, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("esplosione di prova")
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/search", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("atteso 500, ottenuto %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("content type = %q", ct)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("JSON non valido: %v", err)
	}
	if body["status"] != float64(500) {
		t.Errorf("status = %v", body["status"])
	}
	out := buf.String()
	if !strings.Contains(out, "panic durante la richiesta") || !strings.Contains(out, "esplosione di prova") {
		t.Errorf("panic non registrato:\n%s", out)
	}
}

func TestRecoveryAfterHeadersDoesNotCorrupt(t *testing.T) {
	log, _ := captureLog()
	h := Recovery(log, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("parziale"))
		panic("dopo l'inizio")
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/pdf/1", nil))
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("lo status già inviato non deve cambiare, ottenuto %d", rec.Code)
	}
	if rec.Body.String() != "parziale" {
		t.Errorf("corpo = %q", rec.Body.String())
	}
}

func TestRecorderDefaults(t *testing.T) {
	rec := httptest.NewRecorder()
	r := &Recorder{ResponseWriter: rec}
	_, _ = r.Write([]byte("ciao"))
	if r.Status() != http.StatusOK || r.Bytes() != 4 {
		t.Errorf("status=%d bytes=%d", r.Status(), r.Bytes())
	}

	// WriteHeader wins only when nothing has been written yet.
	rec = httptest.NewRecorder()
	r = &Recorder{ResponseWriter: rec}
	r.WriteHeader(http.StatusTeapot)
	if r.Status() != http.StatusTeapot {
		t.Errorf("status = %d", r.Status())
	}
}
