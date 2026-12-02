package enhance

import (
	"strings"
	"testing"

	"lescienze/internal/pricing"
)

func TestEstimateArticle(t *testing.T) {
	body := strings.Repeat("parola ", 2000) // ~14.000 caratteri
	text := pricing.Model{Prompt: 0.0000001, Completion: 0.0000002, Reasoning: true}
	editor := pricing.Model{Prompt: 0.00000005, Completion: 0.00000025, Reasoning: true}
	img := pricing.Model{}

	est := EstimateArticle(EstimateInput{
		Body: body, Web: true, Images: true, HasPDF: true, MaxFigures: 3,
	}, text, editor, img, 0.01)

	ids := make(map[string]bool)
	for _, l := range est.Lines {
		ids[l.ID] = true
		if l.Max <= 0 {
			t.Errorf("voce %s senza costo: %+v", l.ID, l)
		}
	}
	for _, want := range []string{"clean", "update", "vision", "images"} {
		if !ids[want] {
			t.Errorf("voce mancante: %s", want)
		}
	}
	if est.Figures != 3 || est.ImagePrice != 0.01 {
		t.Fatalf("figure/prezzo inattesi: %d %v", est.Figures, est.ImagePrice)
	}
	if est.TotalMin <= 0 || est.TotalMax < est.TotalMin {
		t.Fatalf("totale inatteso: %v–%v", est.TotalMin, est.TotalMax)
	}
	if est.Chunks < 2 {
		t.Fatalf("blocchi inattesi: %d", est.Chunks)
	}

	free := EstimateArticle(EstimateInput{Body: body}, text, editor, img, 0.01)
	if len(free.Lines) != 1 || free.Lines[0].ID != "clean" {
		t.Fatalf("senza opzioni deve restare solo la pulizia: %+v", free.Lines)
	}

	noPDF := EstimateArticle(EstimateInput{Body: body, Web: false, Images: true, HasPDF: false}, text, editor, img, 0.01)
	if len(noPDF.Lines) != 1 {
		t.Fatalf("senza PDF non ci devono essere figure: %+v", noPDF.Lines)
	}
}

func TestEstimateImagePriceFallsBack(t *testing.T) {
	est := EstimateArticle(EstimateInput{
		Body: "testo", Images: true, HasPDF: true, MaxFigures: 2,
	}, pricing.Model{}, pricing.Model{}, pricing.Model{}, pricing.DefaultImagePrice)
	if est.ImagePrice != pricing.DefaultImagePrice {
		t.Fatalf("prezzo immagine %v, atteso %v", est.ImagePrice, pricing.DefaultImagePrice)
	}
}
