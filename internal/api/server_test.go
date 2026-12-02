package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"lescienze/internal/config"
	"lescienze/internal/media"
)

func newTestServer(t *testing.T, cfg *config.Config, providers ...media.Provider) *Server {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	provider := media.Provider(media.None{})
	if len(providers) > 0 {
		provider = providers[0]
	}
	return New(cfg, log, "test", nil, provider)
}

// fakeProvider reports a media kind without opening a real pack.
type fakeProvider struct{ kind media.Kind }

func (f fakeProvider) Kind() media.Kind { return f.kind }
func (fakeProvider) Open(string) (io.ReadSeekCloser, int64, error) {
	return nil, 0, media.ErrUnavailable
}
func (fakeProvider) Close() error { return nil }

func get(t *testing.T, h http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestHealth(t *testing.T) {
	srv := newTestServer(t, &config.Config{Host: "127.0.0.1", Port: 8765})
	rec := get(t, srv.Handler(), http.MethodGet, "/api/health")
	if rec.Code != http.StatusOK {
		t.Fatalf("atteso 200, ottenuto %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("content type inatteso: %q", ct)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("JSON non valido: %v", err)
	}
	if body["ok"] != true {
		t.Errorf("atteso ok=true, ottenuto %v", body["ok"])
	}
	if body["version"] != "test" {
		t.Errorf("attesa versione test, ottenuta %v", body["version"])
	}
}

func TestHealthHead(t *testing.T) {
	srv := newTestServer(t, &config.Config{})
	rec := get(t, srv.Handler(), http.MethodHead, "/api/health")
	if rec.Code != http.StatusOK {
		t.Fatalf("atteso 200 su HEAD, ottenuto %d", rec.Code)
	}
}

func TestUIAndSPAFallback(t *testing.T) {
	srv := newTestServer(t, &config.Config{})
	h := srv.Handler()

	rec := get(t, h, http.MethodGet, "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("home: atteso 200, ottenuto %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Le Scienze") {
		t.Error("home senza il titolo atteso")
	}

	rec = get(t, h, http.MethodGet, "/style.css")
	if rec.Code != http.StatusOK {
		t.Fatalf("style.css: atteso 200, ottenuto %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/css") {
		t.Errorf("style.css: content type %q", ct)
	}

	rec = get(t, h, http.MethodGet, "/app.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("app.js: atteso 200, ottenuto %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Errorf("app.js: content type %q", ct)
	}

	rec = get(t, h, http.MethodGet, "/cerca")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<main") {
		t.Errorf("fallback SPA non attivo (status %d)", rec.Code)
	}

	rec = get(t, h, http.MethodGet, "/../../etc/passwd")
	if strings.Contains(rec.Body.String(), "root:") {
		t.Errorf("path traversal non neutralizzato (status %d)", rec.Code)
	}
	if rec.Code == http.StatusOK && !strings.Contains(rec.Body.String(), "<main") {
		t.Errorf("path traversal ha servito un file inatteso (status %d)", rec.Code)
	}
}

func TestPWAAssets(t *testing.T) {
	srv := newTestServer(t, &config.Config{})
	h := srv.Handler()

	cases := map[string]string{
		"/manifest.webmanifest":       "application/manifest+json",
		"/sw.js":                      "javascript",
		"/icons/icon-192.png":         "image/png",
		"/icons/icon-512.png":         "image/png",
		"/icons/icon.svg":             "image/svg+xml",
		"/icons/apple-touch-icon.png": "image/png",
	}
	for path, want := range cases {
		rec := get(t, h, http.MethodGet, path)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: atteso 200, ottenuto %d", path, rec.Code)
			continue
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, want) {
			t.Errorf("%s: content type %q, atteso %q", path, ct, want)
		}
	}

	rec := get(t, h, http.MethodGet, "/")
	body := rec.Body.String()
	for _, want := range []string{`rel="manifest"`, `apple-touch-icon`, `/app.js`} {
		if !strings.Contains(body, want) {
			t.Errorf("index.html senza %q", want)
		}
	}
}

func TestPDFJSAssets(t *testing.T) {
	srv := newTestServer(t, &config.Config{})
	h := srv.Handler()
	for _, name := range []string{"pdf.min.mjs", "pdf.worker.min.mjs"} {
		rec := get(t, h, http.MethodGet, "/pdfjs/"+name)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: atteso 200, ottenuto %d", name, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
			t.Errorf("%s: content type %q", name, ct)
		}
		if rec.Body.Len() < 1000 {
			t.Errorf("%s: corpo sospettosamente piccolo (%d byte)", name, rec.Body.Len())
		}
	}

	rec := get(t, h, http.MethodGet, "/app.js")
	if !strings.Contains(rec.Body.String(), "/pdfjs/pdf.min.mjs") {
		t.Error("app.js non carica pdf.js")
	}
}

// TestUIEndpointsAreRegistered prevents the interface from calling API paths
// that the backend does not expose, the most likely regression when the UI is
// updated independently from the Go handlers.
func TestUIEndpointsAreRegistered(t *testing.T) {
	srv := newTestServer(t, &config.Config{})
	h := srv.Handler()
	rec := get(t, h, http.MethodGet, "/app.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("app.js: atteso 200, ottenuto %d", rec.Code)
	}

	// Detail routes carry the id in the query string or in the path; probe
	// them with a sample id so they reach the handler instead of the mux 404.
	sample := map[string]string{
		"/api/article":  "/api/article/1",
		"/api/issue":    "/api/issue/1",
		"/api/author":   "/api/author/1",
		"/api/category": "/api/category/1",
		"/api/ai":       "/api/ai/status",
	}

	seen := map[string]bool{}
	for _, ep := range regexp.MustCompile(`/api/[a-z]+`).FindAllString(rec.Body.String(), -1) {
		seen[ep] = true
	}
	if len(seen) == 0 {
		t.Fatal("app.js non contiene endpoint /api/")
	}
	for ep := range seen {
		target := ep
		if probe, ok := sample[ep]; ok {
			target = probe
		}
		probe := get(t, h, http.MethodGet, target)
		// Without a store every data handler answers 503, so only 404 proves
		// that the route is missing.
		if probe.Code == http.StatusNotFound {
			t.Errorf("%s è usato dalla UI ma non è registrato nel server", target)
		}
	}
}

func TestUnknownAPIReturnsJSON(t *testing.T) {
	srv := newTestServer(t, &config.Config{})
	rec := get(t, srv.Handler(), http.MethodGet, "/api/nope")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("atteso 404, ottenuto %d", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("JSON non valido: %v", err)
	}
	if body["error"] == nil || body["error"] == "" {
		t.Error("campo error mancante")
	}
	if body["status"] != float64(http.StatusNotFound) {
		t.Errorf("status inatteso: %v", body["status"])
	}
}

func TestCoverServing(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "000.jpg"), []byte("finta-jpeg"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := newTestServer(t, &config.Config{CoversDir: dir})
	h := srv.Handler()

	rec := get(t, h, http.MethodGet, "/covers/000.jpg")
	if rec.Code != http.StatusOK {
		t.Fatalf("atteso 200, ottenuto %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Errorf("content type inatteso: %q", ct)
	}

	for _, target := range []string{"/covers/manca.jpg", "/covers/..%2fpasswd"} {
		rec = get(t, h, http.MethodGet, target)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: atteso 404, ottenuto %d", target, rec.Code)
		}
	}
}

func TestCoverDisabledWithoutDirectory(t *testing.T) {
	srv := newTestServer(t, &config.Config{})
	rec := get(t, srv.Handler(), http.MethodGet, "/covers/000.jpg")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("atteso 404, ottenuto %d", rec.Code)
	}
}

func TestSafeName(t *testing.T) {
	valid := []string{"000.jpg", "a-b_c.png"}
	invalid := []string{"", ".", "..", "../x", "x/y", `x\y`}
	for _, name := range valid {
		if !safeName(name) {
			t.Errorf("%q dovrebbe essere valido", name)
		}
	}
	for _, name := range invalid {
		if safeName(name) {
			t.Errorf("%q dovrebbe essere rifiutato", name)
		}
	}
}

func TestCapabilities(t *testing.T) {
	srv := newTestServer(t,
		&config.Config{PDFEnabled: true, ISOPath: "/tmp/archivio.iso", User: "famiglia"},
		fakeProvider{media.KindISO})
	rec := get(t, srv.Handler(), http.MethodGet, "/api/capabilities")
	if rec.Code != http.StatusOK {
		t.Fatalf("atteso 200, ottenuto %d", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("JSON non valido: %v", err)
	}
	if body["pdf"] != true || body["media"] != "iso" || body["auth"] != true {
		t.Errorf("capacità inattese: %v", body)
	}
	if body["max_per_page"] != float64(500) {
		t.Errorf("max_per_page inatteso: %v", body["max_per_page"])
	}
}

func TestCapabilitiesTextOnly(t *testing.T) {
	srv := newTestServer(t, &config.Config{})
	rec := get(t, srv.Handler(), http.MethodGet, "/api/capabilities")
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["pdf"] != false || body["media"] != "none" || body["auth"] != false {
		t.Errorf("modalità solo testo errata: %v", body)
	}
}

func TestDataEndpointsWithoutStore(t *testing.T) {
	srv := newTestServer(t, &config.Config{})
	h := srv.Handler()
	for _, target := range []string{
		"/api/stats", "/api/volumes", "/api/issues?year=1968", "/api/authors",
		"/api/categories", "/api/rubriche", "/api/search?q=robot",
		"/api/article/1", "/api/issue/1", "/api/author/1", "/api/category/1",
	} {
		rec := get(t, h, http.MethodGet, target)
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: atteso 503, ottenuto %d", target, rec.Code)
		}
	}
}

func TestParamParsing(t *testing.T) {
	if got := intParams("1, 2,0,-3,abc,4"); len(got) != 3 || got[0] != 1 || got[1] != 2 || got[2] != 4 {
		t.Errorf("intParams = %v", got)
	}
	if got := intParams(""); len(got) != 0 || got == nil {
		t.Errorf("intParams vuoto = %v", got)
	}
	for raw, want := range map[string]bool{
		"1": true, "true": true, "on": true, "TRUE": true,
		"0": false, "false": false, "off": false, "": false,
	} {
		if got := boolParam(raw, false); got != want {
			t.Errorf("boolParam(%q) = %v", raw, got)
		}
	}
	if !boolParam("", true) {
		t.Error("boolParam vuoto deve usare il default")
	}
}
