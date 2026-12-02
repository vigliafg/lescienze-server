package enhance

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"lescienze/internal/pricing"
)

// EstimateInput describes one article and the options selected by the user.
type EstimateInput struct {
	Body       string
	Web        bool
	Images     bool
	MaxFigures int
	Pages      int // PDF pages analysed by the vision model
	HasPDF     bool
}

// EstimateLine is one voice of the price breakdown.
type EstimateLine struct {
	ID    string  `json:"id"`
	Label string  `json:"label"`
	Note  string  `json:"note,omitempty"`
	Min   float64 `json:"min"`
	Max   float64 `json:"max"`
}

// Estimate is the complete, non-binding forecast for one article.
type Estimate struct {
	Chars      int            `json:"chars"`
	Chunks     int            `json:"chunks"`
	Pages      int            `json:"pages"`
	Figures    int            `json:"figures"`
	Lines      []EstimateLine `json:"lines"`
	TotalMin   float64        `json:"total_min"`
	TotalMax   float64        `json:"total_max"`
	Currency   string         `json:"currency"`
	ImagePrice float64        `json:"image_price"`
}

// charsPerToken approximates the tokenizer for Italian prose.
const charsPerToken = 3.5

// approxTokens converts a character count to tokens.
func approxTokens(chars int) float64 { return float64(chars) / charsPerToken }

// EstimateArticle builds the forecast. Cleaning is always included because the
// pipeline always cleans the OCR text; update, vision and images follow the
// requested options and the server capabilities.
func EstimateArticle(in EstimateInput, text, editor, image pricing.Model, imagePrice float64) Estimate {
	if in.Pages <= 0 {
		in.Pages = 8
	}
	if in.MaxFigures <= 0 {
		in.MaxFigures = 3
	}
	chars := utf8.RuneCountInString(in.Body)
	chunks := len(splitChunks(in.Body, 6000))
	est := Estimate{Chars: chars, Chunks: chunks, Pages: in.Pages, Currency: "USD"}

	// Pulizia OCR: un blocco per chiamata, con il prompt di sistema ripetuto.
	base := approxTokens(chars)
	cleanIn := base + float64(chunks)*260
	cleanOut := base * 1.05
	if text.Reasoning {
		// I modelli con ragionamento spendono token di output anche per il
		// ragionamento interno: la stima deve coprirli.
		cleanOut = base * 1.55
	}
	cleanCost := cleanIn*text.Prompt + cleanOut*text.Completion
	est.Lines = append(est.Lines, EstimateLine{
		ID:    "clean",
		Label: "Pulizia OCR",
		Note:  plural(chunks, "blocco", "blocchi") + " · ≈" + strconv.Itoa(int(cleanIn)) + " token input",
		Min:   cleanCost * 0.8,
		Max:   cleanCost * 1.25,
	})

	if in.Web {
		updChars := chars
		if updChars > 12000 {
			updChars = 12000
		}
		updIn := approxTokens(updChars) + 300
		updOut := 700.0
		if editor.Reasoning {
			updOut = 1200
		}
		cost := updIn*editor.Prompt + updOut*editor.Completion + pricing.WebSearchCost(editor)
		est.Lines = append(est.Lines, EstimateLine{
			ID:    "update",
			Label: "Aggiornamento scientifico",
			Note:  "riepilogo, note e ricerca web (modello editoriale)",
			Min:   cost * 0.85,
			Max:   cost * 1.3,
		})
		// Se la prima ricerca non trova aggiornamenti, il server fa un
		// secondo tentativo con query più esplicite.
		est.Lines = append(est.Lines, EstimateLine{
			ID:    "retry",
			Label: "Secondo tentativo di ricerca",
			Note:  "solo se il primo non trova aggiornamenti",
			Min:   0,
			Max:   cost * 1.1,
		})
	}

	wantFigures := in.Images && in.HasPDF && in.MaxFigures > 0
	if wantFigures {
		visionIn := float64(in.Pages)*1400 + 400
		visionOut := 400.0
		cost := visionIn*text.Prompt + visionOut*text.Completion
		est.Lines = append(est.Lines, EstimateLine{
			ID:    "vision",
			Label: "Riconoscimento figure",
			Note:  "vision su " + plural(in.Pages, "pagina", "pagine") + " del PDF",
			Min:   cost * 0.85,
			Max:   cost * 1.3,
		})

		one := pricing.ImageCost(image, imagePrice)
		est.Figures = in.MaxFigures
		est.ImagePrice = one
		est.Lines = append(est.Lines, EstimateLine{
			ID:    "images",
			Label: plural(in.MaxFigures, "Illustrazione 1K", "Illustrazioni 1K"),
			Note:  "prezzo unitario ≈ " + money(one),
			Min:   one * float64(in.MaxFigures),
			Max:   one * float64(in.MaxFigures),
		})
	}

	for _, l := range est.Lines {
		est.TotalMin += l.Min
		est.TotalMax += l.Max
	}
	return est
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

func money(v float64) string {
	s := strconv.FormatFloat(v, 'f', 4, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "" {
		s = "0"
	}
	return "$" + s
}
