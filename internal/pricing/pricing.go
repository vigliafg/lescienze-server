// Package pricing reads OpenRouter model prices and turns them into the cost
// estimates shown before an article is sent to the LLM.
//
// The catalog is cached on disk for a day. When the network or the provider is
// unavailable the last cached copy is used; a small static table covers the
// default models so the estimate never disappears completely.
package pricing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Model is the subset of provider prices we need, in USD.
type Model struct {
	ID            string  `json:"id"`
	Prompt        float64 `json:"prompt"`          // per input token
	Completion    float64 `json:"completion"`      // per output token
	WebSearch     float64 `json:"web_search"`      // per search request
	ImageOutput   float64 `json:"image_output"`    // per image output token
	ImagePerImage float64 `json:"image_per_image"` // per generated image, when priced that way
	// Reasoning marks models that spend output tokens on internal reasoning:
	// the estimate must leave room for them.
	Reasoning bool `json:"reasoning,omitempty"`
}

// DefaultWebSearch is the fee OpenRouter applies to a web search when the
// model entry does not publish its own price (observed on gpt-oss-120b).
const DefaultWebSearch = 0.007

// DefaultImagePrice is used when the image model is not present in the
// provider catalog (FLUX is billed per image).
const DefaultImagePrice = 0.008

// imageTokensPerImage approximates the output tokens of a 1K image for models
// that price images per token (for example Gemini image models).
const imageTokensPerImage = 1290

const cacheTTL = 24 * time.Hour

// Catalog fetches and caches the provider model list.
type Catalog struct {
	URL       string // base URL, for example https://openrouter.ai/api/v1
	CachePath string // JSON file with the last successful fetch
	HTTP      *http.Client

	mu      sync.Mutex
	loaded  bool
	fetched time.Time
	lastTry time.Time
	models  map[string]Model
	source  string // openrouter | cache | fallback
	err     error
}

// retryEvery throttles failed attempts so an offline server does not wait for
// the HTTP timeout on every estimate request.
const retryEvery = 10 * time.Minute

const cacheVersion = 2

type cacheFile struct {
	Version int              `json:"version"`
	Fetched time.Time        `json:"fetched"`
	Models  map[string]Model `json:"models"`
}

// NewCatalog builds a catalog for the given provider base URL. cacheDir may be
// empty: in that case nothing is written to disk.
func NewCatalog(baseURL, cacheDir string) *Catalog {
	c := &Catalog{
		URL:  strings.TrimRight(baseURL, "/"),
		HTTP: &http.Client{Timeout: 8 * time.Second},
	}
	if cacheDir != "" {
		c.CachePath = filepath.Join(cacheDir, "pricing", "models.json")
	}
	return c
}

// Get returns the prices for one model and the source of the data.
func (c *Catalog) Get(ctx context.Context, id string) (Model, string) {
	if c == nil {
		return fallbackFor(id), "fallback"
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensure(ctx, false)
	if m, ok := c.models[id]; ok {
		return m, c.source
	}
	if m, ok := fallback[id]; ok {
		return m, "fallback"
	}
	return Model{ID: id}, "unknown"
}

// Refresh forces a fetch even if the cache is still fresh. It is used by the
// settings page ("aggiorna prezzi").
func (c *Catalog) Refresh(ctx context.Context) error {
	if c == nil {
		return errors.New("catalogo prezzi non configurato")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensure(ctx, true)
	return c.err
}

func (c *Catalog) ensure(ctx context.Context, force bool) {
	now := time.Now()
	if c.loaded {
		if !force && now.Sub(c.lastTry) < retryEvery {
			return
		}
		if !force && now.Sub(c.fetched) < cacheTTL {
			c.lastTry = now
			return
		}
	}
	if !c.loaded {
		c.loadDisk()
		if c.loaded && !force && now.Sub(c.fetched) < cacheTTL {
			c.lastTry = now
			return
		}
	}
	c.lastTry = now
	if err := c.fetch(ctx); err != nil {
		c.err = err
		if c.models == nil {
			c.models = make(map[string]Model, len(fallback))
			for k, v := range fallback {
				c.models[k] = v
			}
			c.source = "fallback"
		} else if c.source == "" {
			c.source = "cache"
		}
		c.loaded = true
		return
	}
	c.err = nil
	c.source = "openrouter"
	c.loaded = true
}

func (c *Catalog) loadDisk() {
	if c.CachePath == "" {
		return
	}
	raw, err := os.ReadFile(c.CachePath)
	if err != nil {
		return
	}
	var cf cacheFile
	if err := json.Unmarshal(raw, &cf); err != nil || cf.Version != cacheVersion || len(cf.Models) == 0 {
		return
	}
	c.models = cf.Models
	c.fetched = cf.Fetched
	c.source = "cache"
	c.loaded = true
}

func (c *Catalog) fetch(ctx context.Context) error {
	if c.URL == "" {
		return errors.New("URL del provider non configurato")
	}
	endpoint := c.URL + "/models"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("catalogo modelli HTTP %d", resp.StatusCode)
	}
	models, err := parseModels(body)
	if err != nil {
		return err
	}
	if len(models) == 0 {
		return errors.New("catalogo modelli vuoto")
	}
	c.models = models
	c.fetched = time.Now()
	c.saveDisk()
	return nil
}

func (c *Catalog) saveDisk() {
	if c.CachePath == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(c.CachePath), 0o755); err != nil {
		return
	}
	raw, err := json.Marshal(cacheFile{Version: cacheVersion, Fetched: c.fetched, Models: c.models})
	if err != nil {
		return
	}
	tmp := c.CachePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return
	}
	_ = os.Rename(tmp, c.CachePath)
}

func parseModels(body []byte) (map[string]Model, error) {
	var payload struct {
		Data []struct {
			ID      string          `json:"id"`
			Pricing json.RawMessage `json:"pricing"`
			Params  []string        `json:"supported_parameters"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("catalogo modelli non valido: %w", err)
	}
	out := make(map[string]Model, len(payload.Data))
	for _, m := range payload.Data {
		if m.ID == "" {
			continue
		}
		values := parsePricing(m.Pricing)
		out[m.ID] = Model{
			ID:          m.ID,
			Prompt:      values["prompt"],
			Completion:  values["completion"],
			WebSearch:   values["web_search"],
			ImageOutput: values["image_output"],
			Reasoning:   hasParam(m.Params, "reasoning"),
		}
	}
	return out, nil
}

// parsePricing accepts both {"prompt":"0.0"} and {"prompt":0.0}. A provider
// entry with an unexpected shape (some catalogs return an array) is skipped
// instead of breaking the whole catalog.
func parsePricing(raw json.RawMessage) map[string]float64 {
	if len(raw) == 0 {
		return nil
	}
	var asString map[string]string
	if err := json.Unmarshal(raw, &asString); err == nil {
		out := make(map[string]float64, len(asString))
		for k, v := range asString {
			out[k] = num(v)
		}
		return out
	}
	var asNumber map[string]float64
	if err := json.Unmarshal(raw, &asNumber); err == nil {
		return asNumber
	}
	return nil
}

func num(s string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}

// WebSearchCost returns the fee for one web search request. Some models do
// not publish it in the catalog but the provider still charges it.
func WebSearchCost(m Model) float64 {
	if m.WebSearch > 0 {
		return m.WebSearch
	}
	return DefaultWebSearch
}

func hasParam(params []string, name string) bool {
	for _, p := range params {
		if p == name {
			return true
		}
	}
	return false
}

// ImageCost returns the expected price of one generated image. Models priced
// per token are converted with a fixed 1K approximation; otherwise the
// configured per-image price is used.
func ImageCost(m Model, configured float64) float64 {
	switch {
	case m.ImagePerImage > 0:
		return m.ImagePerImage
	case m.ImageOutput > 0:
		return m.ImageOutput * imageTokensPerImage
	case configured > 0:
		return configured
	default:
		return DefaultImagePrice
	}
}

var fallback = map[string]Model{
	"meta/muse-spark-1.3-contributor":      {ID: "meta/muse-spark-1.3-contributor", Prompt: 0.0000001, Completion: 0.0000002, WebSearch: 0.0025},
	"meta/muse-spark-1.3":                  {ID: "meta/muse-spark-1.3", Prompt: 0.00000125, Completion: 0.00000425, WebSearch: 0.0025},
	"meta/muse-spark-open":                 {ID: "meta/muse-spark-open", Prompt: 0.00000125, Completion: 0.00000425},
	"openai/gpt-6-luna":                    {ID: "openai/gpt-6-luna", Prompt: 0.0000001, Completion: 0.0000005, WebSearch: 0.01},
	"black-forest-labs/flux-3-image-klein": {ID: "black-forest-labs/flux-3-image-klein", ImagePerImage: DefaultImagePrice},
}

func fallbackFor(id string) Model {
	if m, ok := fallback[id]; ok {
		return m
	}
	return Model{ID: id}
}
