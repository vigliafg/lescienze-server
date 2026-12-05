package enhance

import (
	"strings"
	"testing"
)

// joinParagraphs builds n paragraphs of width runes, separated by a blank line.
func joinParagraphs(n, width int) string {
	paras := make([]string, n)
	for i := range paras {
		paras[i] = strings.Repeat("a", width)
	}
	return strings.Join(paras, "\n\n")
}

func TestValidateCleanAcceptsRebuiltParagraphs(t *testing.T) {
	// Un blocco OCR con pochi paragrafi lunghi può essere ripulito in più
	// paragrafi: non è un errore (articolo 3129, blocco 8).
	in := joinParagraphs(3, 1000)
	out := joinParagraphs(9, 333)
	if err := validateClean(in, out); err != nil {
		t.Fatalf("paragrafi ricostruiti rifiutati: %v", err)
	}
}

func TestValidateCleanRejectsCollapsedParagraphs(t *testing.T) {
	in := joinParagraphs(6, 200)
	out := joinParagraphs(1, 1200)
	if err := validateClean(in, out); err == nil {
		t.Fatal("fusione dei paragrafi non rilevata")
	}
}

func TestValidateCleanRejectsFragments(t *testing.T) {
	in := joinParagraphs(3, 1000)
	out := joinParagraphs(30, 100)
	if err := validateClean(in, out); err == nil {
		t.Fatal("frammentazione in righe brevi non rilevata")
	}
}

func TestValidateCleanRejectsTruncatedOutput(t *testing.T) {
	in := joinParagraphs(1, 1000)
	out := joinParagraphs(1, 500)
	if err := validateClean(in, out); err == nil {
		t.Fatal("risposta troncata non rilevata")
	}
}
