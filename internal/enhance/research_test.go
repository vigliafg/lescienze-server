package enhance

import (
	"strings"
	"testing"
)

func TestStripUnsupportedBigNumbers(t *testing.T) {
	summary := "La sonda ha raccolto più di 600 000 immagini. La missione è durata 13 anni e si è conclusa nel 2017."
	sources := []string{"Cassini è durata 13 anni e si è conclusa nel 2017."}
	got := stripUnsupportedBigNumbers(summary, sources)
	if strings.Contains(got, "600") {
		t.Fatalf("numero non supportato rimasto: %q", got)
	}
	if !strings.Contains(got, "13 anni") || !strings.Contains(got, "2017") {
		t.Fatalf("frase supportata persa: %q", got)
	}
}

func TestStripUnsupportedBigNumbersKeepsSupported(t *testing.T) {
	summary := "La sonda ha raccolto più di 600.000 immagini."
	sources := []string{"La missione ha raccolto più di 600 000 immagini."}
	if got := stripUnsupportedBigNumbers(summary, sources); got != summary {
		t.Fatalf("numero supportato rimosso: %q", got)
	}
}

func TestSplitSentences(t *testing.T) {
	got := splitSentences("Prima frase. Seconda frase! Terza?")
	if len(got) != 3 || got[0] != "Prima frase." {
		t.Fatalf("frasi inattese: %#v", got)
	}
}
