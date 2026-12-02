// Package llm is a small client for OpenAI-compatible chat and image
// endpoints. It is used with OpenRouter, but works with any compatible
// provider (Ollama, LM Studio, llama.cpp server, ...).
package llm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Client talks to an OpenAI-compatible endpoint.
type Client struct {
	BaseURL string
	APIKey  string
	// KeyFunc, when set, is called for every request. It lets the server pick
	// up a key saved from the onboarding page without restarting.
	KeyFunc func() string
	HTTP    *http.Client
}

// New builds a client. baseURL usually ends with /v1.
func New(baseURL, apiKey string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		APIKey:  apiKey,
		HTTP:    &http.Client{Timeout: 0}, // il timeout è nel context
	}
}

// NewDynamic builds a client that resolves the API key at every request.
func NewDynamic(baseURL string, keyFunc func() string) *Client {
	c := New(baseURL, "")
	c.KeyFunc = keyFunc
	return c
}

// HasKey reports whether a key is available right now.
func (c *Client) HasKey() bool {
	if c == nil {
		return false
	}
	if c.KeyFunc != nil {
		return strings.TrimSpace(c.KeyFunc()) != ""
	}
	return strings.TrimSpace(c.APIKey) != ""
}

func (c *Client) key() string {
	if c.KeyFunc != nil {
		return strings.TrimSpace(c.KeyFunc())
	}
	return strings.TrimSpace(c.APIKey)
}

func (c *Client) openRouter() bool {
	return strings.Contains(strings.ToLower(c.BaseURL), "openrouter.ai")
}

// ImageInput is an image attached to a chat message.
type ImageInput struct {
	MIME string
	Data []byte
}

// ChatOptions configures one chat completion.
type ChatOptions struct {
	Model       string
	System      string
	User        string
	Images      []ImageInput
	Temperature float64
	MaxTokens   int
	Web         bool
}

// ImageOptions configures one image generation. Reference is optional: when
// present the model regenerates a modern version of that figure.
type ImageOptions struct {
	Model         string
	Prompt        string
	AspectRatio   string
	ReferenceMIME string
	Reference     []byte
	ImagesAPI     bool // OpenRouter /images (es. FLUX), invece di chat/completions
}

type message struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type chatRequest struct {
	Model       string         `json:"model"`
	Messages    []message      `json:"messages"`
	Temperature float64        `json:"temperature,omitempty"`
	MaxTokens   int            `json:"max_tokens,omitempty"`
	Plugins     []webPlugin    `json:"plugins,omitempty"`
	Modalities  []string       `json:"modalities,omitempty"`
	ImageConfig map[string]any `json:"image_config,omitempty"`
	Usage       map[string]any `json:"usage,omitempty"`
}

type webPlugin struct {
	ID string `json:"id"`
}

// Usage is the token and cost accounting of one or more calls. CostUSD is
// filled only when the provider reports the exact credit cost (OpenRouter does
// when asked); it is never estimated here.
type Usage struct {
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	TotalTokens      int     `json:"total_tokens"`
	CostUSD          float64 `json:"cost_usd"`
	Requests         int     `json:"requests"`
	CostedRequests   int     `json:"costed_requests"`
}

type usageJSON struct {
	PromptTokens     int      `json:"prompt_tokens"`
	CompletionTokens int      `json:"completion_tokens"`
	TotalTokens      int      `json:"total_tokens"`
	Cost             *float64 `json:"cost"`
}

type usageInfo struct {
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
	Cost             float64
	CostKnown        bool
}

type usageKey struct{}

type citationKey struct{}

// Citation is one source returned by the provider web plugin.
type Citation struct {
	URL     string
	Title   string
	Content string
}

// CitationCollector gathers the sources the provider attached to a response
// (OpenRouter web plugin annotations), so callers can use real sources.
type CitationCollector struct {
	mu    sync.Mutex
	items []Citation
	seen  map[string]bool
}

// WithCitations attaches a collector to the context.
func WithCitations(ctx context.Context, c *CitationCollector) context.Context {
	if c == nil {
		return ctx
	}
	if c.seen == nil {
		c.seen = make(map[string]bool)
	}
	return context.WithValue(ctx, citationKey{}, c)
}

func addCitations(ctx context.Context, cites []Citation) {
	c, _ := ctx.Value(citationKey{}).(*CitationCollector)
	if c == nil || len(cites) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.seen == nil {
		c.seen = make(map[string]bool)
	}
	for _, cite := range cites {
		if cite.URL == "" || c.seen[cite.URL] {
			continue
		}
		c.seen[cite.URL] = true
		c.items = append(c.items, cite)
	}
}

// Items returns the collected citations in order.
func (c *CitationCollector) Items() []Citation {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]Citation(nil), c.items...)
}

// URLs returns the collected URLs in order.
func (c *CitationCollector) URLs() []string {
	items := c.Items()
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.URL)
	}
	return out
}

// parseCitations extracts web-search annotations from a chat response.
func parseCitations(body []byte) []Citation {
	var r struct {
		Choices []struct {
			Message struct {
				Annotations []struct {
					URLCitation struct {
						URL     string `json:"url"`
						Title   string `json:"title"`
						Content string `json:"content"`
					} `json:"url_citation"`
				} `json:"annotations"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &r); err != nil || len(r.Choices) == 0 {
		return nil
	}
	out := make([]Citation, 0, 4)
	for _, a := range r.Choices[0].Message.Annotations {
		if a.URLCitation.URL == "" {
			continue
		}
		out = append(out, Citation{
			URL:     a.URLCitation.URL,
			Title:   a.URLCitation.Title,
			Content: a.URLCitation.Content,
		})
	}
	return out
}

// UsageCounter accumulates usage across the parallel calls of one job.
type UsageCounter struct {
	mu   sync.Mutex
	used Usage
}

// WithUsage attaches a counter to the context. The LLM client adds to it.
func WithUsage(ctx context.Context, u *UsageCounter) context.Context {
	if u == nil {
		return ctx
	}
	return context.WithValue(ctx, usageKey{}, u)
}

func addUsage(ctx context.Context, u usageInfo) {
	if u.PromptTokens == 0 && u.CompletionTokens == 0 && u.Cost == 0 && u.TotalTokens == 0 {
		return
	}
	counter, _ := ctx.Value(usageKey{}).(*UsageCounter)
	if counter == nil {
		return
	}
	counter.mu.Lock()
	counter.used.PromptTokens += u.PromptTokens
	counter.used.CompletionTokens += u.CompletionTokens
	counter.used.TotalTokens += u.TotalTokens
	if u.CostKnown {
		counter.used.CostUSD += u.Cost
		counter.used.CostedRequests++
	}
	counter.mu.Unlock()
}

// countRequest records one successful provider call even when the response
// carries no usage block, so a missing cost is reported as such.
func countRequest(ctx context.Context) {
	counter, _ := ctx.Value(usageKey{}).(*UsageCounter)
	if counter == nil {
		return
	}
	counter.mu.Lock()
	counter.used.Requests++
	counter.mu.Unlock()
}

func usageOf(u *usageJSON) usageInfo {
	if u == nil {
		return usageInfo{}
	}
	out := usageInfo{
		PromptTokens:     u.PromptTokens,
		CompletionTokens: u.CompletionTokens,
		TotalTokens:      u.TotalTokens,
	}
	if u.Cost != nil {
		out.Cost = *u.Cost
		out.CostKnown = true
	}
	return out
}

// Snapshot returns a copy of the accumulated usage.
func (u *UsageCounter) Snapshot() Usage {
	if u == nil {
		return Usage{}
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.used
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content json.RawMessage `json:"content"`
			Images  []struct {
				Type     string `json:"type"`
				ImageURL struct {
					URL string `json:"url"`
				} `json:"image_url"`
			} `json:"images"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
	Usage *usageJSON `json:"usage"`
}

// Chat sends a system+user request and returns the assistant text.
func (c *Client) Chat(ctx context.Context, opt ChatOptions) (string, error) {
	if opt.Model == "" {
		return "", errors.New("modello di testo non configurato")
	}
	msgs := make([]message, 0, 2)
	if opt.System != "" {
		msgs = append(msgs, message{Role: "system", Content: opt.System})
	}
	msgs = append(msgs, message{Role: "user", Content: userContent(opt.User, opt.Images)})
	req := chatRequest{
		Model:       opt.Model,
		Messages:    msgs,
		Temperature: opt.Temperature,
		MaxTokens:   opt.MaxTokens,
	}
	if opt.Web {
		req.Plugins = []webPlugin{{ID: "web"}}
	}
	if c.openRouter() {
		// Ask OpenRouter for tokens and the exact credit cost of each call.
		req.Usage = map[string]any{"include": true}
	}

	var last error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(time.Duration(attempt*2) * time.Second):
			}
		}
		body, status, err := c.post(ctx, req)
		if err != nil {
			last = err
			continue
		}
		if status == http.StatusOK {
			text, _, u, err := parseChat(body)
			if err != nil {
				return "", err
			}
			countRequest(ctx)
			addUsage(ctx, u)
			addCitations(ctx, parseCitations(body))
			return text, nil
		}
		last = httpError(status, body)
		if status != http.StatusTooManyRequests && status < 500 {
			break
		}
	}
	return "", last
}

// Image generates one image and returns its MIME type and raw bytes.
func (c *Client) Image(ctx context.Context, opt ImageOptions) (string, []byte, error) {
	if opt.Model == "" {
		return "", nil, errors.New("modello immagini non configurato")
	}
	if opt.ImagesAPI {
		return c.images(ctx, opt)
	}
	content := any(opt.Prompt)
	if len(opt.Reference) > 0 {
		content = userContent(opt.Prompt, []ImageInput{{MIME: opt.ReferenceMIME, Data: opt.Reference}})
	}
	base := chatRequest{
		Model:       opt.Model,
		Messages:    []message{{Role: "user", Content: content}},
		Modalities:  []string{"image", "text"},
		ImageConfig: map[string]any{"image_size": "1K"},
	}
	if opt.AspectRatio != "" {
		base.ImageConfig["aspect_ratio"] = opt.AspectRatio
	}

	var last error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return "", nil, ctx.Err()
			case <-time.After(time.Duration(attempt*2) * time.Second):
			}
		}
		req := base
		body, status, err := c.post(ctx, req)
		if err != nil {
			last = err
			continue
		}
		if status == http.StatusOK {
			_, images, u, err := parseChat(body)
			if err != nil {
				return "", nil, err
			}
			countRequest(ctx)
			addUsage(ctx, u)
			if len(images) == 0 {
				return "", nil, errors.New("il provider non ha restituito immagini")
			}
			mime, data, err := decodeDataURI(images[0])
			if err != nil {
				return "", nil, err
			}
			return mime, data, nil
		}
		if status == http.StatusBadRequest && req.ImageConfig != nil {
			req.ImageConfig = nil
			base.ImageConfig = nil
			last = httpError(status, body)
			continue
		}
		last = httpError(status, body)
		if status != http.StatusTooManyRequests && status < 500 {
			break
		}
	}
	return "", nil, last
}

// images calls the OpenRouter Images API, used by models such as FLUX that
// are not served through chat completions.
func (c *Client) images(ctx context.Context, opt ImageOptions) (string, []byte, error) {
	payload := map[string]any{
		"model":           opt.Model,
		"prompt":          opt.Prompt,
		"resolution":      "1K",
		"response_format": "b64_json",
		"output_format":   "jpeg",
	}
	if opt.AspectRatio != "" {
		payload["aspect_ratio"] = opt.AspectRatio
	}
	hasRef := len(opt.Reference) > 0
	if hasRef {
		payload["input_references"] = []any{map[string]any{
			"type":      "image_url",
			"image_url": map[string]string{"url": dataURI(opt.ReferenceMIME, opt.Reference)},
		}}
	}

	var last error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return "", nil, ctx.Err()
			case <-time.After(time.Duration(attempt*2) * time.Second):
			}
		}
		body, status, err := c.postTo(ctx, c.BaseURL+"/images", payload)
		if err != nil {
			last = err
			continue
		}
		if status == http.StatusOK {
			mime, data, u, err := parseImages(body)
			if err != nil {
				return "", nil, err
			}
			countRequest(ctx)
			addUsage(ctx, u)
			return mime, data, nil
		}
		if status == http.StatusBadRequest && hasRef {
			// Alcuni endpoint non accettano riferimenti: riprovo text-to-image.
			delete(payload, "input_references")
			hasRef = false
			last = httpError(status, body)
			continue
		}
		last = httpError(status, body)
		if status != http.StatusTooManyRequests && status < 500 {
			break
		}
	}
	return "", nil, last
}

func parseImages(body []byte) (string, []byte, usageInfo, error) {
	var r struct {
		Data []struct {
			B64       string `json:"b64_json"`
			URL       string `json:"url"`
			MediaType string `json:"media_type"`
		} `json:"data"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		Usage *usageJSON `json:"usage"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return "", nil, usageInfo{}, fmt.Errorf("risposta immagini non valida: %w", err)
	}
	if r.Error != nil && r.Error.Message != "" {
		return "", nil, usageInfo{}, errors.New(r.Error.Message)
	}
	if len(r.Data) == 0 {
		return "", nil, usageInfo{}, errors.New("nessuna immagine nella risposta")
	}
	used := usageOf(r.Usage)
	item := r.Data[0]
	mime := item.MediaType
	if mime == "" {
		mime = "image/jpeg"
	}
	if item.B64 != "" {
		data, err := base64.StdEncoding.DecodeString(item.B64)
		if err != nil {
			return "", nil, used, fmt.Errorf("base64 immagine non valido: %w", err)
		}
		return mime, data, used, nil
	}
	if item.URL != "" {
		req, err := http.NewRequest(http.MethodGet, item.URL, nil)
		if err != nil {
			return "", nil, used, err
		}
		resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
		if err != nil {
			return "", nil, used, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return "", nil, used, fmt.Errorf("download immagine HTTP %d", resp.StatusCode)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		if err != nil {
			return "", nil, used, err
		}
		if ct := resp.Header.Get("Content-Type"); strings.HasPrefix(ct, "image/") {
			mime = ct
		}
		return mime, data, used, nil
	}
	return "", nil, used, errors.New("immagine senza b64_json né url")
}

func userContent(text string, images []ImageInput) any {
	if len(images) == 0 {
		return text
	}
	parts := make([]any, 0, len(images)*2+1)
	if text != "" {
		parts = append(parts, map[string]any{"type": "text", "text": text})
	}
	for i, img := range images {
		label := "Immagine"
		if len(images) > 1 {
			label = fmt.Sprintf("Immagine %d", i+1)
		}
		parts = append(parts, map[string]any{"type": "text", "text": label + ":"})
		parts = append(parts, map[string]any{
			"type":      "image_url",
			"image_url": map[string]string{"url": dataURI(img.MIME, img.Data)},
		})
	}
	return parts
}

func dataURI(mime string, data []byte) string {
	if mime == "" {
		mime = "image/jpeg"
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}

func (c *Client) post(ctx context.Context, payload any) ([]byte, int, error) {
	return c.postTo(ctx, c.BaseURL+"/chat/completions", payload)
}

func (c *Client) postTo(ctx context.Context, endpoint string, payload any) ([]byte, int, error) {
	buf, err := json.Marshal(payload)
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(buf))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if k := c.key(); k != "" {
		req.Header.Set("Authorization", "Bearer "+k)
	}
	req.Header.Set("HTTP-Referer", "https://github.com/vigliafg/lescienze")
	req.Header.Set("X-Title", "Le Scienze Archive")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return body, resp.StatusCode, nil
}

func parseChat(body []byte) (string, []string, usageInfo, error) {
	var r chatResponse
	if err := json.Unmarshal(body, &r); err != nil {
		return "", nil, usageInfo{}, fmt.Errorf("risposta LLM non valida: %w", err)
	}
	if r.Error != nil && r.Error.Message != "" {
		return "", nil, usageInfo{}, errors.New(r.Error.Message)
	}
	if len(r.Choices) == 0 {
		return "", nil, usageInfo{}, errors.New("risposta LLM vuota")
	}
	msg := r.Choices[0].Message
	used := usageOf(r.Usage)

	images := make([]string, 0, len(msg.Images))
	for _, im := range msg.Images {
		if im.ImageURL.URL != "" {
			images = append(images, im.ImageURL.URL)
		}
	}

	var textParts []string
	var raw string
	if err := json.Unmarshal(msg.Content, &raw); err == nil {
		textParts = append(textParts, raw)
	} else {
		var parts []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			URL      string `json:"url"`
			ImageURL struct {
				URL string `json:"url"`
			} `json:"image_url"`
		}
		if err := json.Unmarshal(msg.Content, &parts); err == nil {
			for _, p := range parts {
				if p.Text != "" {
					textParts = append(textParts, p.Text)
				}
				u := p.URL
				if u == "" {
					u = p.ImageURL.URL
				}
				if u != "" {
					images = append(images, u)
				}
			}
		}
	}

	return strings.TrimSpace(strings.Join(textParts, "\n")), images, used, nil
}

func decodeDataURI(uri string) (string, []byte, error) {
	if !strings.HasPrefix(uri, "data:") {
		return "", nil, fmt.Errorf("immagine non in base64 (formato %q)", truncate(uri, 40))
	}
	comma := strings.IndexByte(uri, ',')
	if comma < 0 {
		return "", nil, errors.New("data URI immagine non valido")
	}
	meta := uri[5:comma]
	if !strings.Contains(meta, ";base64") {
		return "", nil, errors.New("immagine non codificata in base64")
	}
	mime := strings.TrimSuffix(meta, ";base64")
	switch mime {
	case "image/png", "image/jpeg", "image/webp":
	default:
		return "", nil, fmt.Errorf("tipo immagine non supportato: %q", mime)
	}
	raw := uri[comma+1:]
	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return "", nil, fmt.Errorf("base64 immagine non valido: %w", err)
	}
	if len(data) == 0 {
		return "", nil, errors.New("immagine vuota")
	}
	return mime, data, nil
}

func httpError(status int, body []byte) error {
	msg := strings.TrimSpace(string(body))
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return fmt.Errorf("provider HTTP %d: %s", status, msg)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
