package pricing

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

const modelsJSON = `{"data":[
 {"id":"meta/muse-spark-1.3-contributor","pricing":{"prompt":"0.0000001","completion":"0.0000002","web_search":"0.0025"},"supported_parameters":["reasoning"]},
 {"id":"acme/image","pricing":{"prompt":"0.0000005","completion":"0.000003","image_output":"0.00006"},"supported_parameters":["reasoning","max_tokens"]},
 {"id":"acme/web","pricing":{"prompt":"0.00000005","completion":"0.00000025"}},
 {"id":"acme/rotta","pricing":{"prompt":"non-un-numero","completion":"-1"}},
 {"id":"acme/array","pricing":[]}
]}`

func TestCatalogFetchAndCache(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			t.Errorf("percorso inatteso: %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(modelsJSON))
	}))
	defer srv.Close()

	dir := t.TempDir()
	c := NewCatalog(srv.URL, dir)

	m, src := c.Get(context.Background(), "meta/muse-spark-1.3-contributor")
	if src != "openrouter" {
		t.Fatalf("fonte %q, attesa openrouter", src)
	}
	if m.Prompt != 0.0000001 || m.Completion != 0.0000002 || m.WebSearch != 0.0025 {
		t.Fatalf("prezzi inattesi: %+v", m)
	}

	if !m.Reasoning {
		t.Fatalf("modello con reasoning non riconosciuto: %+v", m)
	}
	web, _ := c.Get(context.Background(), "acme/web")
	if got := WebSearchCost(web); got != DefaultWebSearch {
		t.Fatalf("web search %v, atteso %v", got, DefaultWebSearch)
	}

	// Il file di cache esiste e viene riusato senza rete.
	path := filepath.Join(dir, "pricing", "models.json")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("cache non scritta: %v", err)
	}
	offline := NewCatalog("http://127.0.0.1:1", dir)
	m2, src2 := offline.Get(context.Background(), "meta/muse-spark-1.3-contributor")
	if src2 != "cache" {
		t.Fatalf("fonte %q, attesa cache", src2)
	}
	if m2.Prompt != m.Prompt {
		t.Fatalf("prezzo dalla cache diverso: %+v", m2)
	}
}

func TestCatalogFallbackWhenOffline(t *testing.T) {
	c := NewCatalog("http://127.0.0.1:1", t.TempDir())
	m, src := c.Get(context.Background(), "meta/muse-spark-1.3-contributor")
	if src != "fallback" {
		t.Fatalf("fonte %q, attesa fallback", src)
	}
	if m.Prompt == 0 || m.Completion == 0 {
		t.Fatalf("fallback senza prezzi: %+v", m)
	}

	unknown, src := c.Get(context.Background(), "nessuno/modello")
	if src != "unknown" || unknown.ID != "nessuno/modello" {
		t.Fatalf("modello sconosciuto: %+v %q", unknown, src)
	}
}

func TestImageCost(t *testing.T) {
	if got := ImageCost(Model{ImagePerImage: 0.01}, 0.05); got != 0.01 {
		t.Fatalf("prezzo per immagine: %v", got)
	}
	if got := ImageCost(Model{ImageOutput: 0.00006}, 0.05); got != 0.00006*imageTokensPerImage {
		t.Fatalf("prezzo per token immagine: %v", got)
	}
	if got := ImageCost(Model{}, 0.03); got != 0.03 {
		t.Fatalf("prezzo configurato: %v", got)
	}
	if got := ImageCost(Model{}, 0); got != DefaultImagePrice {
		t.Fatalf("prezzo predefinito: %v", got)
	}
}
