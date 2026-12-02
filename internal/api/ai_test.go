package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lescienze/internal/aikey"
	"lescienze/internal/config"
	"lescienze/internal/media"
)

func postJSON(t *testing.T, h http.Handler, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAIStatusWithoutKey(t *testing.T) {
	dir := t.TempDir()
	srv := newTestServer(t, &config.Config{LLMModel: "modello/test", LLMWeb: true})
	keys := aikey.New(filepath.Join(dir, "llm.key"), "")
	srv.SetAI(keys, nil)

	rec := get(t, srv.Handler(), http.MethodGet, "/api/ai/status")
	if rec.Code != http.StatusOK {
		t.Fatalf("atteso 200, ottenuto %d", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["configured"] != false || body["source"] != "none" || body["editable"] != true {
		t.Fatalf("stato inatteso: %v", body)
	}
	if body["text_model"] != "modello/test" {
		t.Fatalf("modello inatteso: %v", body["text_model"])
	}
}

func TestAISetKeyVerifiesAndSaves(t *testing.T) {
	var seenAuth string
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/key" {
			t.Errorf("percorso inatteso: %s", r.URL.Path)
		}
		seenAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"label":"famiglia","usage":0.5,"limit":10}}`))
	}))
	defer provider.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "llm.key")
	cfg := &config.Config{LLMURL: "https://openrouter.ai/api/v1", LLMModel: "m", ImageModel: "i", LLMWeb: true}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := New(cfg, log, "test", nil, media.None{})
	srv.verifyURL = provider.URL
	keys := aikey.New(path, "")
	srv.SetAI(keys, nil)

	rec := postJSON(t, srv.Handler(), "/api/ai/key", `{"key":"  sk-or-v1-abcdefghijkl  "}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("atteso 200, ottenuto %d: %s", rec.Code, rec.Body.String())
	}
	if seenAuth != "Bearer sk-or-v1-abcdefghijkl" {
		t.Fatalf("authorization inattesa: %q", seenAuth)
	}
	if got := keys.Get(); got != "sk-or-v1-abcdefghijkl" {
		t.Fatalf("chiave salvata: %q", got)
	}
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("permessi file: %v %v", st, err)
	}
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	credits, _ := body["credits"].(map[string]any)
	if credits["remaining"] != 9.5 {
		t.Fatalf("credito residuo inatteso: %v", credits)
	}

	rec = get(t, srv.Handler(), http.MethodGet, "/api/ai/status")
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body["configured"] != true || body["source"] != "file" || body["masked"] != "sk-or-v1…ijkl" {
		t.Fatalf("stato dopo il salvataggio: %v", body)
	}

	req := httptest.NewRequest(http.MethodDelete, "/api/ai/key", nil)
	del := httptest.NewRecorder()
	srv.Handler().ServeHTTP(del, req)
	if del.Code != http.StatusOK {
		t.Fatalf("DELETE: %d %s", del.Code, del.Body.String())
	}
	if keys.Get() != "" {
		t.Fatal("chiave ancora presente dopo DELETE")
	}
}

func TestAIRejectsBadKey(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer provider.Close()

	dir := t.TempDir()
	cfg := &config.Config{LLMURL: "https://openrouter.ai/api/v1", LLMModel: "m"}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := New(cfg, log, "test", nil, media.None{})
	srv.verifyURL = provider.URL
	srv.SetAI(aikey.New(filepath.Join(dir, "llm.key"), ""), nil)

	rec := postJSON(t, srv.Handler(), "/api/ai/key", `{"key":"sk-or-v1-chiave-sbagliata"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("atteso 400, ottenuto %d: %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "llm.key")); !os.IsNotExist(err) {
		t.Fatal("chiave rifiutata salvata su disco")
	}
}

func TestAIEnvKeyIsReadOnly(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{LLMModel: "m"}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := New(cfg, log, "test", nil, media.None{})
	srv.SetAI(aikey.New(filepath.Join(dir, "llm.key"), "env-key-abcdefgh"), nil)

	rec := postJSON(t, srv.Handler(), "/api/ai/key", `{"key":"sk-or-v1-altra-chiave-lunga"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("atteso 409, ottenuto %d: %s", rec.Code, rec.Body.String())
	}
}
