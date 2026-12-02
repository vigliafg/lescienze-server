package enhance

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fakeClient(status int, body string) *http.Client {
	return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: status,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    r,
		}, nil
	})}
}

func TestNoteTerms(t *testing.T) {
	terms := noteTerms("La sonda Huygens è atterrata su Titano il 14 gennaio 2005")
	stems := make(map[string]bool)
	for _, t := range terms {
		stems[t.stem] = true
	}
	for _, want := range []string{"huyge", "titan", "2005"} {
		if !stems[want] {
			t.Errorf("termine mancante %q in %+v", want, terms)
		}
	}
	if stems["14"] {
		t.Error("numero troppo corto incluso")
	}

	// Encelado è un termine distintivo, non comune alla missione.
	for _, term := range noteTerms("Cassini ha scoperto geyser su Encelado nel 2005") {
		if term.stem == "encel" && !term.rare {
			t.Error("Encelado dovrebbe essere un termine distintivo")
		}
	}
}

func TestSourceMatches(t *testing.T) {
	note := "La sonda Huygens è atterrata su Titano il 14 gennaio 2005"
	client := fakeClient(http.StatusOK, `<html><body>Huygens landed on Titan on 14 January 2005, the ESA mission.</body></html>`)
	if !sourceMatches(context.Background(), client, "https://www.nasa.gov/cassini-huygens", note) {
		t.Fatal("fonte pertinente rifiutata")
	}
	if sourceMatches(context.Background(), client, "https://www.lescienze.it/archivio/articolo", note) {
		t.Fatal("fonte non autorevole accettata")
	}

	// Fonte sbagliata: parla dell'arrivo di Cassini, non dei geyser di Encelado.
	wrong := fakeClient(http.StatusOK, `<html><body>Cassini spacecraft arrives at Saturn in 2004.</body></html>`)
	if sourceMatches(context.Background(), wrong, "https://www.jpl.nasa.gov/news/cassini-spacecraft-arrives-at-saturn", "Cassini ha scoperto geyser su Encelado nel 2005") {
		t.Fatal("fonte non pertinente accettata")
	}

	// Se la pagina non è leggibile (403), l'URL può ancora salvare la verifica.
	blocked := fakeClient(http.StatusForbidden, "")
	if !sourceMatches(context.Background(), blocked, "https://www.nasa.gov/enceladus-geysers-2005", "Cassini ha scoperto geyser su Encelado nel 2005") {
		t.Fatal("URL pertinente non riconosciuto con risposta 403")
	}
	if sourceMatches(context.Background(), blocked, "https://www.jpl.nasa.gov/cassini-arrives-at-saturn", "Cassini ha scoperto geyser su Encelado nel 2005") {
		t.Fatal("URL non pertinente accettato con risposta 403")
	}
}

func TestNoteInScope(t *testing.T) {
	if noteInScope("Cassini è entrata in orbita il 30 giugno 2004", 2004) {
		t.Error("una nota del 2004 non è un aggiornamento")
	}
	if noteInScope("La sonda è stata lanciata nel 1997", 2004) {
		t.Error("una nota sul lancio non è un aggiornamento")
	}
	if !noteInScope("Huygens è atterrata su Titano nel 2005", 2004) {
		t.Error("una nota del 2005 è un aggiornamento")
	}
	if !noteInScope("Cassini ha scoperto un oceano su Encelado", 2004) {
		t.Error("una nota senza anno non va scartata a priori")
	}
}

func TestSourceMatchesRejectsWrongNumber(t *testing.T) {
	client := fakeClient(http.StatusOK, `<html><body>Cassini arrived in orbit on 1 July 2004.</body></html>`)
	if sourceMatches(context.Background(), client, "https://www.nasa.gov/cassini-arrival", "Cassini è entrata in orbita il 30 giugno 2004") {
		t.Fatal("una data sbagliata non deve passare")
	}
}

func TestAuthoritativeURL(t *testing.T) {
	for _, u := range []string{
		"https://www.nasa.gov/x", "https://science.nasa.gov/x", "https://www.esa.int/x",
		"https://jpl.nasa.gov/x", "https://www.nature.com/articles/x",
	} {
		if !authoritativeURL(u) {
			t.Errorf("URL autorevole rifiutato: %s", u)
		}
	}
	for _, u := range []string{
		"https://www.lescienze.it/x", "https://biblio.istitutogk.it/x",
		"https://www.castfvg.it/x", "not-a-url",
	} {
		if authoritativeURL(u) {
			t.Errorf("URL non autorevole accettato: %s", u)
		}
	}
}
