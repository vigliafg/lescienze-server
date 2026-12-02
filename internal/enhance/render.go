package enhance

import (
	"fmt"
	"html"
	"strings"
	"unicode"

	"lescienze/internal/db"
)

// Original builds a read-only view of the OCR text without any AI addition.
// It reuses the same renderers as the enriched version so exports stay
// consistent between the two branches.
func Original(src *db.Source) *Enhanced {
	if src == nil {
		return nil
	}
	return &Enhanced{
		Version:    1,
		Original:   true,
		ArticleID:  src.ID,
		Title:      src.Title,
		Year:       src.Year,
		Number:     src.Number,
		Month:      src.Month,
		Authors:    src.Authors,
		Paragraphs: splitParagraphs(src.Body),
	}
}

// BodyText renders the article as plain text, used for the TXT export.
func BodyText(e *Enhanced) string {
	if e == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", e.Title)
	if e.Authors != "" {
		fmt.Fprintf(&b, "%s\n", e.Authors)
	}
	fmt.Fprintf(&b, "%s %d, n. %d\n\n", e.Month, e.Year, e.Number)
	for _, p := range e.Paragraphs {
		b.WriteString(p)
		b.WriteString("\n\n")
	}
	if strings.TrimSpace(e.Update) != "" {
		fmt.Fprintf(&b, "AGGIORNAMENTO SCIENTIFICO DOPO IL %d\n\n", e.Year)
		b.WriteString(e.Update)
		b.WriteString("\n\n")
		for _, s := range e.Sources {
			fmt.Fprintf(&b, "- %s\n", s)
		}
	}
	if !e.Original {
		b.WriteString("\nTesto rielaborato con AI. Verifica sempre il PDF originale e le fonti.\n")
	}
	return b.String()
}

// BodyHTML renders the enriched article body with inline base64 figures.
func BodyHTML(e *Enhanced) string {
	if e == nil {
		return ""
	}
	byPara := make(map[int][]Figure, len(e.Figures))
	for _, f := range e.Figures {
		byPara[f.AfterParagraph] = append(byPara[f.AfterParagraph], f)
	}
	notesByPara := make(map[int][]Note, len(e.Notes))
	for _, n := range e.Notes {
		notesByPara[n.AfterParagraph] = append(notesByPara[n.AfterParagraph], n)
	}

	var b strings.Builder
	n := 0
	placed := 0
	for i, p := range e.Paragraphs {
		b.WriteString("<p>")
		b.WriteString(html.EscapeString(p))
		b.WriteString("</p>\n")
		for _, f := range byPara[i+1] {
			n++
			placed++
			b.WriteString(figureHTML(n, f))
		}
		for _, note := range notesByPara[i+1] {
			b.WriteString(noteHTML(note))
		}
	}
	// Figure con indice oltre la fine (difensivo): in coda.
	for i := len(e.Paragraphs) + 1; i <= len(e.Paragraphs)+len(e.Figures)+1; i++ {
		for _, f := range byPara[i] {
			n++
			placed++
			b.WriteString(figureHTML(n, f))
		}
	}
	if placed < len(e.Figures) {
		for _, f := range e.Figures {
			n++
			b.WriteString(figureHTML(n, f))
		}
	}

	// Note con indice fuori range: in coda, prima del riepilogo.
	for i := len(e.Paragraphs) + 1; i <= len(e.Paragraphs)+len(e.Notes)+1; i++ {
		for _, note := range notesByPara[i] {
			b.WriteString(noteHTML(note))
		}
	}

	if strings.TrimSpace(e.Update) != "" {
		b.WriteString(`<section class="ai-update">` + "\n")
		fmt.Fprintf(&b, "<h2>Aggiornamento scientifico dopo il %d</h2>\n", e.Year)
		for _, p := range splitParagraphs(e.Update) {
			b.WriteString("<p>" + html.EscapeString(p) + "</p>\n")
		}
		if len(e.Sources) > 0 {
			b.WriteString(`<p class="ai-sources"><b>Fonti:</b> `)
			for i, s := range e.Sources {
				if i > 0 {
					b.WriteString(" · ")
				}
				fmt.Fprintf(&b, `<a href="%s" target="_blank" rel="noopener">%s</a>`,
					html.EscapeString(s), html.EscapeString(s))
			}
			b.WriteString("</p>\n")
		}
		b.WriteString("</section>\n")
	}

	if !e.Original {
		if len(e.Figures) > 0 {
			b.WriteString(`<p class="ai-disclaimer">Testo rielaborato con AI: correzione degli artefatti OCR, aggiornamento scientifico successivo alla pubblicazione e illustrazioni generate. Verifica sempre il PDF originale e le fonti.</p>` + "\n")
		} else {
			b.WriteString(`<p class="ai-disclaimer">Testo rielaborato con AI: correzione degli artefatti OCR e aggiornamento scientifico successivo alla pubblicazione. Verifica sempre il PDF originale e le fonti.</p>` + "\n")
		}
	}
	return b.String()
}

func noteHTML(n Note) string {
	var b strings.Builder
	b.WriteString(`<aside class="ai-note"><span class="ai-tag">Aggiornamento AI</span>` + "\n")
	b.WriteString("<p>" + html.EscapeString(n.Text) + "</p>\n")
	if len(n.Sources) > 0 {
		b.WriteString(`<p class="ai-sources"><b>Fonti:</b> `)
		for i, s := range n.Sources {
			if i > 0 {
				b.WriteString(" · ")
			}
			fmt.Fprintf(&b, `<a href="%s" target="_blank" rel="noopener">%s</a>`,
				html.EscapeString(s), html.EscapeString(s))
		}
		b.WriteString("</p>\n")
	}
	b.WriteString("</aside>\n")
	return b.String()
}

func figureHTML(n int, f Figure) string {
	caption := html.EscapeString(f.Caption)
	tag := "Illustrazione AI"
	if f.Kind == "original" {
		tag = "Rigenerata da figura originale"
	}
	return fmt.Sprintf(`<figure class="ai-figure">
<img src="data:%s;base64,%s" alt="%s" loading="lazy">
<figcaption><b>Fig. %d.</b> %s <span class="ai-tag">%s</span></figcaption>
</figure>
`, f.MIME, f.Data, caption, n, caption, tag)
}

// BodyMarkdown renders the enriched body with data-URI images.
func BodyMarkdown(e *Enhanced) string {
	if e == nil {
		return ""
	}
	byPara := make(map[int][]Figure, len(e.Figures))
	for _, f := range e.Figures {
		byPara[f.AfterParagraph] = append(byPara[f.AfterParagraph], f)
	}
	notesByPara := make(map[int][]Note, len(e.Notes))
	for _, n := range e.Notes {
		notesByPara[n.AfterParagraph] = append(notesByPara[n.AfterParagraph], n)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", e.Title)
	if e.Authors != "" {
		fmt.Fprintf(&b, "*%s* — %s %d, n. %d\n\n", e.Authors, e.Month, e.Year, e.Number)
	} else {
		fmt.Fprintf(&b, "%s %d, n. %d\n\n", e.Month, e.Year, e.Number)
	}

	n := 0
	for i, p := range e.Paragraphs {
		b.WriteString(p + "\n\n")
		for _, f := range byPara[i+1] {
			n++
			b.WriteString(figureMarkdown(n, f))
		}
		for _, note := range notesByPara[i+1] {
			b.WriteString(noteMarkdown(note))
		}
	}
	if n < len(e.Figures) {
		for _, f := range e.Figures {
			n++
			b.WriteString(figureMarkdown(n, f))
		}
	}

	for i := len(e.Paragraphs) + 1; i <= len(e.Paragraphs)+len(e.Notes)+1; i++ {
		for _, note := range notesByPara[i] {
			b.WriteString(noteMarkdown(note))
		}
	}

	if strings.TrimSpace(e.Update) != "" {
		fmt.Fprintf(&b, "## Aggiornamento scientifico dopo il %d\n\n", e.Year)
		b.WriteString(e.Update + "\n\n")
		if len(e.Sources) > 0 {
			b.WriteString("**Fonti:**\n\n")
			for _, s := range e.Sources {
				fmt.Fprintf(&b, "- [%s](%s)\n", s, s)
			}
			b.WriteString("\n")
		}
	}
	if !e.Original {
		if len(e.Figures) > 0 {
			b.WriteString("> Testo rielaborato con AI: correzione OCR, aggiornamento scientifico e illustrazioni generate. Verifica sempre il PDF originale e le fonti.\n")
		} else {
			b.WriteString("> Testo rielaborato con AI: correzione OCR e aggiornamento scientifico. Verifica sempre il PDF originale e le fonti.\n")
		}
	}
	return b.String()
}

func noteMarkdown(n Note) string {
	var b strings.Builder
	b.WriteString("> **Aggiornamento AI:** " + n.Text + "\n")
	if len(n.Sources) > 0 {
		b.WriteString(">\n> Fonti: ")
		for i, s := range n.Sources {
			if i > 0 {
				b.WriteString(" · ")
			}
			fmt.Fprintf(&b, "[%s](%s)", s, s)
		}
		b.WriteString("\n")
	}
	b.WriteString("\n")
	return b.String()
}

func figureMarkdown(n int, f Figure) string {
	caption := strings.ReplaceAll(f.Caption, "]", "\\]")
	kind := "illustrazione AI"
	if f.Kind == "original" {
		kind = "rigenerata da figura originale"
	}
	return fmt.Sprintf("![Fig. %d — %s](data:%s;base64,%s)\n\n*Fig. %d — %s (%s).*\n\n",
		n, caption, f.MIME, f.Data, n, caption, kind)
}

// FullHTML builds a self-contained HTML document for download or printing.
func FullHTML(src *db.Source, e *Enhanced, printMode bool) string {
	if src == nil || e == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<!doctype html>
<html lang="it">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>` + html.EscapeString(e.Title) + `</title>
<style>
:root{--ink:#1a1712;--muted:#6b6257;--red:#b0141c;--paper:#f6f2ea}
body{margin:0;background:var(--paper);color:var(--ink);font-family:Georgia,'Times New Roman',serif;line-height:1.65}
main{max-width:780px;margin:0 auto;padding:48px 22px 80px}
.eyebrow{font-size:11px;letter-spacing:.14em;text-transform:uppercase;color:var(--red);font-weight:700}
h1{font-size:40px;line-height:1.15;margin:.25em 0 .35em}
.byline{color:var(--muted);font-size:14px;margin-bottom:26px}
p{font-size:18px;margin:0 0 1.1em}
figure{margin:28px 0;padding:0}
figure img{width:100%;height:auto;border-radius:6px;border:1px solid #ddd}
figcaption{font-size:13px;color:var(--muted);margin-top:8px;line-height:1.5}
.ai-tag{display:inline-block;margin-left:6px;padding:1px 7px;border-radius:999px;background:#efe6d6;color:#8a5a1f;font-size:10px;letter-spacing:.05em;text-transform:uppercase;vertical-align:1px}
.ai-note{margin:22px 0 26px;padding:14px 18px;border-left:3px solid #b07a28;background:#fbf5e9;border-radius:0 6px 6px 0}
.ai-note p{font-size:16px;margin:0 0 .5em}
.ai-note p:last-child{margin-bottom:0}
.ai-update{margin-top:42px;padding:22px;border-left:4px solid var(--red);background:#fffdf9}
.ai-update h2{font-size:24px;margin:0 0 12px;line-height:1.2}
.ai-sources{font-size:12px;word-break:break-all}
.ai-disclaimer{font-size:12px;color:var(--muted);margin-top:30px;border-top:1px solid #ddd;padding-top:12px}
footer{margin-top:30px;font-size:12px;color:var(--muted)}
@media print{body{background:#fff}main{padding:0}h1{font-size:30px}figure,.ai-update{break-inside:avoid}a{color:inherit;text-decoration:none}}
</style>
</head>
<body><main>
`)
	fmt.Fprintf(&b, `<p class="eyebrow">%s %d · n. %d</p>`+"\n", html.EscapeString(e.Month), e.Year, e.Number)
	fmt.Fprintf(&b, "<h1>%s</h1>\n", html.EscapeString(e.Title))
	if src.Authors != "" {
		fmt.Fprintf(&b, `<p class="byline">di %s</p>`+"\n", html.EscapeString(src.Authors))
	}
	b.WriteString(BodyHTML(e))
	if e.Original {
		fmt.Fprintf(&b, "<footer>Le Scienze — Archivio 1968–2010 · testo OCR del %d, non corretto. Il PDF originale è la fonte autorevole.</footer>\n", e.Year)
	} else {
		fmt.Fprintf(&b, "<footer>Le Scienze — Archivio 1968–2010 · testo originale del %d, rielaborazione %d.</footer>\n", e.Year, e.Created.Year())
	}
	b.WriteString("</main>")
	if printMode {
		b.WriteString("<script>window.addEventListener('load',function(){window.print()})</script>")
	}
	b.WriteString("</body></html>\n")
	return b.String()
}

// Filename returns a readable attachment name.
func Filename(src *db.Source, ext string) string {
	if src == nil {
		return "Le-Scienze-articolo." + ext
	}
	slug := slugify(src.Title)
	return fmt.Sprintf("Le-Scienze-%d-%d-%s.%s", src.Year, src.Number, slug, ext)
}

func slugify(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			dash = false
			continue
		}
		if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "articolo"
	}
	r := []rune(out)
	if len(r) > 60 {
		out = strings.Trim(string(r[:60]), "-")
	}
	return out
}

func imagePrompt(p FigurePlan) string {
	return "Scientific editorial illustration for a magazine article. " + p.Prompt +
		" Style: clean modern editorial illustration, muted palette, high detail, square 1:1. " +
		"No text, no letters, no logos, no watermarks, no photorealistic faces."
}
