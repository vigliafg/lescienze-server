package enhance

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"lescienze/internal/db"
	"lescienze/internal/llm"
)

// authoritativeSuffixes are the domains we accept as sources for the update.
// The search plugin often returns copies of the original article or generic
// bibliographies: they are real pages but cannot support a post-publication
// claim.
var authoritativeSuffixes = []string{
	"nasa.gov", "jpl.nasa.gov", "science.nasa.gov", "esa.int", "sci.esa.int",
	"nature.com", "science.org", "sciencemag.org", "agu.org", "noaa.gov",
	"usgs.gov", "springer.com", "sciencedirect.com", "wiley.com",
}

func authoritativeURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	host = strings.TrimPrefix(host, "www.")
	for _, suffix := range authoritativeSuffixes {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return true
		}
	}
	return false
}

func filterAuthoritative(items []llm.Citation) []llm.Citation {
	out := make([]llm.Citation, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, it := range items {
		if !authoritativeURL(it.URL) || seen[it.URL] {
			continue
		}
		seen[it.URL] = true
		out = append(out, it)
		if len(out) == 5 {
			break
		}
	}
	return out
}

// research asks the web plugin for authoritative post-publication sources
// with a short, focused prompt. Keeping the article text out of this call
// avoids the search returning copies of the article itself.
func (p *OpenRouter) research(ctx context.Context, src *db.Source) ([]llm.Citation, error) {
	c, cancel := p.callCtx(ctx)
	defer cancel()
	cites := &llm.CitationCollector{}
	c = llm.WithCitations(c, cites)

	user := fmt.Sprintf(`Titolo: %s
Anno: %d
Abstract: %s

Cerca sul web fonti autorevoli (NASA, JPL, ESA, Nature, Science) su cosa è
successo dopo il %d. Usa query mirate, per esempio:
- "%s" %d
- "%s" scoperte
- "%s" risultati
- "%s" conclusione
Rispondi con un elenco di al massimo 5 URL, uno per riga, senza altro testo.`,
		src.Title, src.Year, src.Abstract, src.Year,
		src.Title, src.Year+1, src.Title, src.Title, src.Title)

	out, err := p.Client.Chat(c, llm.ChatOptions{
		Model:       p.editorModel(),
		User:        user,
		Temperature: 0.1,
		MaxTokens:   1200,
		Web:         true,
	})
	if err != nil {
		return nil, err
	}
	items := cites.Items()
	for _, u := range urlRe.FindAllString(out, -1) {
		items = append(items, llm.Citation{URL: u})
	}
	return p.liveSources(ctx, filterAuthoritative(items)), nil
}

// liveSources drops links that return 404/410. A 403 is kept: some sites block
// bots but the page exists.
func (p *OpenRouter) liveSources(ctx context.Context, items []llm.Citation) []llm.Citation {
	client := &http.Client{Timeout: 8 * time.Second}
	keep := make([]bool, len(items))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 5)
	for i, it := range items {
		wg.Add(1)
		go func(i int, u string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			keep[i] = urlAlive(ctx, client, u)
		}(i, it.URL)
	}
	wg.Wait()
	out := make([]llm.Citation, 0, len(items))
	for i, it := range items {
		if keep[i] {
			out = append(out, it)
		}
	}
	return out
}

func urlAlive(ctx context.Context, client *http.Client, raw string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; LeScienze/0.2.3)")
	req.Header.Set("Range", "bytes=0-2048")
	resp, err := client.Do(req)
	if err != nil {
		// Rete assente: non posso escludere la fonte.
		return true
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusGone
}

// editorial writes the update using only the sources found by research.
func (p *OpenRouter) editorial(ctx context.Context, src *db.Source, text string, sources []llm.Citation) (string, []Note, []string, error) {
	var list strings.Builder
	for i, s := range sources {
		fmt.Fprintf(&list, "%d. %s\n   %s\n", i+1, s.URL, truncateRunes(s.Title, 160))
		if s.Content != "" {
			fmt.Fprintf(&list, "   Estratto: %s\n", truncateRunes(strings.TrimSpace(s.Content), 300))
		}
	}
	user := fmt.Sprintf(`Titolo: %s
Anno: %d
Numero: %d
Abstract: %s

Testo OCR (grezzo: ignora gli errori di scansione):
%s

Fonti disponibili (usa SOLO questi URL nel campo sources, senza inventarne altri):
%s

Aggiungi gli aggiornamenti successivi al %d, con fonti. Non inserire link markdown né URL nel testo: gli URL vanno solo nel campo sources.`,
		src.Title, src.Year, src.Number, src.Abstract, text, list.String(), src.Year)

	c, cancel := p.callCtx(ctx)
	defer cancel()
	out, err := p.Client.Chat(c, llm.ChatOptions{
		Model:       p.editorModel(),
		System:      updateSystem,
		User:        user,
		Temperature: 0.1,
		MaxTokens:   12000,
	})
	if err != nil {
		return "", nil, nil, err
	}
	summary, notes, modelSources, err := parseUpdate(out)
	if err != nil {
		return "", nil, nil, err
	}

	allowed := make(map[string]bool, len(sources))
	all := make([]string, 0, len(sources))
	for _, s := range sources {
		allowed[s.URL] = true
		all = append(all, s.URL)
	}
	kept := make([]string, 0, len(modelSources))
	for _, u := range modelSources {
		if allowed[u] {
			kept = append(kept, u)
		}
	}
	if len(kept) == 0 {
		kept = all
	}
	for i := range notes {
		notes[i].Sources = keepAllowed(notes[i].Sources, allowed)
	}
	summary = stripUnsupportedBigNumbers(summary, p.sourceTexts(ctx, kept))
	return summary, notes, kept, nil
}

// sourceTexts fetches the cited pages to check the numbers of the summary.
func (p *OpenRouter) sourceTexts(ctx context.Context, urls []string) []string {
	client := &http.Client{Timeout: 8 * time.Second}
	out := make([]string, len(urls))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 5)
	for i, u := range urls {
		wg.Add(1)
		go func(i int, u string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
			if err != nil {
				return
			}
			req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; LeScienze/0.2.3)")
			resp, err := client.Do(req)
			if err != nil {
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return
			}
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
			out[i] = htmlTagRe.ReplaceAllString(string(body), " ")
		}(i, u)
	}
	wg.Wait()
	return out
}

var bigNumberRe = regexp.MustCompile(`\d[\d.,\x{00A0}\s]*\d`)

// stripUnsupportedBigNumbers removes the sentences with a large number that
// none of the cited pages contains. It catches invented figures such as
// "600.000 immagini" without touching dates or small counts.
func stripUnsupportedBigNumbers(summary string, sources []string) string {
	if strings.TrimSpace(summary) == "" || len(sources) == 0 {
		return summary
	}
	corpus := normalizeNumberText(strings.Join(sources, " "))
	sentences := splitSentences(summary)
	kept := make([]string, 0, len(sentences))
	for _, sentence := range sentences {
		bad := false
		for _, raw := range bigNumberRe.FindAllString(sentence, -1) {
			n := normalizeNumberText(raw)
			if len(n) >= 6 && !strings.Contains(corpus, n) {
				bad = true
				break
			}
		}
		if !bad {
			kept = append(kept, sentence)
		}
	}
	if len(kept) == 0 {
		return summary
	}
	return strings.TrimSpace(strings.Join(kept, " "))
}

func normalizeNumberText(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func splitSentences(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] != '.' && s[i] != '!' && s[i] != '?' {
			continue
		}
		if i+1 < len(s) && s[i+1] == ' ' {
			out = append(out, strings.TrimSpace(s[start:i+1]))
			start = i + 2
			i++
		}
	}
	if start < len(s) {
		out = append(out, strings.TrimSpace(s[start:]))
	}
	return out
}

func keepAllowed(urls []string, allowed map[string]bool) []string {
	out := make([]string, 0, len(urls))
	for _, u := range urls {
		if allowed[u] {
			out = append(out, u)
		}
	}
	return out
}

func filterAuthoritativeURLs(urls []string) []string {
	out := make([]string, 0, len(urls))
	seen := make(map[string]bool, len(urls))
	for _, u := range urls {
		if !authoritativeURL(u) || seen[u] {
			continue
		}
		seen[u] = true
		out = append(out, u)
	}
	return out
}
