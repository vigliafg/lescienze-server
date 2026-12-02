package enhance

import (
	"context"
	"html"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

// noteVerificationTimeout bounds the extra network work after an update.
const noteVerificationTimeout = 20 * time.Second

var htmlTagRe = regexp.MustCompile(`(?s)<[^>]+>`)

// verifyNotes drops the notes whose cited pages do not contain any
// distinctive term of the note. A note with no sources is kept: there is
// nothing to verify, and the export already shows that it has no source.
func (s *Service) verifyNotes(ctx context.Context, articleID int64, articleYear int, notes []Note) []Note {
	if len(notes) == 0 || s == nil {
		return notes
	}
	vctx, cancel := context.WithTimeout(ctx, noteVerificationTimeout)
	defer cancel()
	client := &http.Client{Timeout: 10 * time.Second}
	out := make([]Note, 0, len(notes))
	for i, n := range notes {
		if !noteInScope(n.Text, articleYear) {
			if s.log != nil {
				s.log.Warn("nota AI scartata: non riguarda sviluppi successivi all'articolo",
					"article", articleID, "note", i+1)
			}
			continue
		}
		if len(n.Sources) == 0 {
			out = append(out, n)
			continue
		}
		keep := make([]bool, len(n.Sources))
		var wg sync.WaitGroup
		sem := make(chan struct{}, 3)
		for j, u := range n.Sources {
			wg.Add(1)
			go func(j int, u string) {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-vctx.Done():
					return
				}
				keep[j] = sourceMatches(vctx, client, u, n.Text)
			}(j, u)
		}
		wg.Wait()
		if vctx.Err() != nil {
			// Rete lenta o annullata: non scarto nulla, non è una verifica.
			return notes
		}
		kept := make([]string, 0, len(n.Sources))
		for j, u := range n.Sources {
			if keep[j] {
				kept = append(kept, u)
			}
		}
		if len(kept) == 0 {
			if s.log != nil {
				s.log.Warn("nota AI scartata: fonti non pertinenti",
					"article", articleID, "note", i+1, "fonti", len(n.Sources))
			}
			continue
		}
		n.Sources = kept
		out = append(out, n)
	}
	return out
}

// sourceMatches fetches the page and looks for the distinctive terms of the
// note. When the page cannot be fetched (403, timeout, PDF) the URL itself is
// used, which still catches obviously unrelated sources.
func sourceMatches(ctx context.Context, client *http.Client, url, note string) bool {
	if !authoritativeURL(url) {
		return false
	}
	terms := noteTerms(note)
	if len(terms) == 0 {
		return true
	}
	text := url
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err == nil {
		req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; LeScienze/0.2.3)")
		req.Header.Set("Accept", "text/html,application/xhtml+xml")
		if resp, err := client.Do(req); err == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
				text = stripHTML(string(body))
			}
		}
	}
	low := strings.ToLower(text)
	for _, num := range noteNumbers(note) {
		if !strings.Contains(low, num) {
			return false
		}
	}
	matches := 0
	for _, t := range terms {
		if strings.Contains(low, t.stem) {
			matches++
			if t.rare {
				return true
			}
		}
	}
	return matches >= 2
}

// noteNumbers returns the numeric claims of a note (dates, counts, years),
// which a supporting source must contain.
func noteNumbers(s string) []string {
	var out []string
	for _, w := range splitWords(s) {
		if allDigits(w) && len(w) >= 2 && !strings.HasPrefix(w, "0") {
			out = append(out, w)
		}
	}
	return out
}

// noteInScope reports whether a note talks about something after the article
// year. Notes about the launch or the events already described are not
// updates and are dropped.
func noteInScope(text string, articleYear int) bool {
	years := 0
	for _, w := range splitWords(text) {
		if len(w) != 4 || !allDigits(w) {
			continue
		}
		y := 0
		for _, r := range w {
			y = y*10 + int(r-'0')
		}
		if y < 1900 || y > 2100 {
			continue
		}
		years++
		if y > articleYear {
			return true
		}
	}
	return years == 0
}

type noteTerm struct {
	stem string
	rare bool
}

// commonTerms appear in almost every page about the mission, so they do not
// prove that a source supports the specific claim of a note.
var commonTerms = map[string]bool{
	"cassini": true, "huygens": true, "saturno": true, "titano": true,
	"nasa": true, "esa": true, "asi": true, "spazio": true, "missione": true,
	"sonda": true, "pianeta": true, "luna": true,
}

// sentenceStarters are capitalised only because they open a sentence.
var sentenceStarters = map[string]bool{
	"dopo": true, "durante": true, "nel": true, "nella": true, "nei": true,
	"nelle": true, "la": true, "il": true, "lo": true, "le": true, "gli": true,
	"i": true, "un": true, "una": true, "uno": true, "questo": true,
	"questa": true, "questi": true, "queste": true, "sono": true, "ha": true,
	"hanno": true, "e": true, "ma": true, "non": true, "più": true,
	"anche": true, "come": true, "quando": true, "dove": true, "con": true,
	"per": true, "da": true, "del": true, "della": true, "dei": true,
	"delle": true, "sul": true, "sulla": true, "al": true, "alla": true,
	"in": true, "a": true, "tra": true, "fra": true, "è": true, "era": true,
	"ora": true, "poi": true, "quindi": true, "così": true, "infine": true,
	"inoltre": true, "tuttavia": true, "però": true, "dunque": true,
	"allora": true, "ecco": true, "sì": true, "no": true,
}

func noteTerms(s string) []noteTerm {
	seen := make(map[string]bool)
	var out []noteTerm
	for _, w := range splitWords(s) {
		if allDigits(w) {
			if len(w) >= 4 && !seen[w] {
				seen[w] = true
				out = append(out, noteTerm{stem: w})
			}
			continue
		}
		if i := strings.LastIndex(w, "'"); i >= 0 && i+1 < len(w) {
			tail := w[i+1:]
			if tr := []rune(tail); len(tr) >= 4 && unicode.IsUpper(tr[0]) {
				w = tail
			}
		}
		r := []rune(w)
		if len(r) < 4 || !unicode.IsUpper(r[0]) {
			continue
		}
		low := strings.ToLower(w)
		if sentenceStarters[low] || seen[low] {
			continue
		}
		seen[low] = true
		stem := firstRunes(low, 5)
		out = append(out, noteTerm{stem: stem, rare: !commonTerms[low]})
	}
	return out
}

func splitWords(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\''
	})
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func firstRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func stripHTML(s string) string {
	s = htmlTagRe.ReplaceAllString(s, " ")
	return html.UnescapeString(s)
}
