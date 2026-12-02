package enhance

import (
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func enhancedFixture(id int64, title string, created time.Time) *Enhanced {
	return &Enhanced{
		Version:     cacheVersion,
		ArticleID:   id,
		Title:       title,
		Year:        1990,
		Number:      42,
		Month:       "gennaio",
		Authors:     "Autore di prova",
		Created:     created,
		Model:       "modello/test",
		EditorModel: "editor/test",
		Options:     Options{Web: true},
		Paragraphs:  []string{"testo riservato che non deve finire nell'indice"},
	}
}

func TestHistoryRecordSortAndReload(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{CacheDir: dir, TextModel: "modello/test", Images: false}
	svc, err := New(cfg, nil, nil, testLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	older := enhancedFixture(1, "Primo articolo", time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC))
	newer := enhancedFixture(2, "Secondo articolo", time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC))
	newer.Usage.CostUSD = 0.0123
	newer.Usage.TotalTokens = 4567
	for _, e := range []*Enhanced{older, newer} {
		if err := svc.saveCache(e); err != nil {
			t.Fatal(err)
		}
		svc.recordHistory(e)
	}

	got := svc.History()
	if len(got) != 2 {
		t.Fatalf("voci: attese 2, ottenute %d", len(got))
	}
	if got[0].ArticleID != 2 || got[1].ArticleID != 1 {
		t.Fatalf("ordine inatteso: %+v", got)
	}
	if got[0].CostUSD != 0.0123 || got[0].TotalTokens != 4567 {
		t.Fatalf("usage non riportato: %+v", got[0])
	}
	if got[0].Model != "modello/test" || !got[0].Options.Web {
		t.Fatalf("metadati mancanti: %+v", got[0])
	}

	// The index must not duplicate the article text.
	raw, err := os.ReadFile(filepath.Join(dir, "enhance", "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "testo riservato") {
		t.Fatal("l'indice contiene il testo dell'articolo")
	}

	// A restart reads the index.
	svc2, err := New(cfg, nil, nil, testLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer svc2.Close()
	if n := len(svc2.History()); n != 2 {
		t.Fatalf("dopo riavvio: attese 2 voci, ottenute %d", n)
	}

	// A missing index is rebuilt from the cached articles.
	if err := os.Remove(filepath.Join(dir, "enhance", "history.json")); err != nil {
		t.Fatal(err)
	}
	svc3, err := New(cfg, nil, nil, testLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer svc3.Close()
	rebuilt := svc3.History()
	if len(rebuilt) != 2 || rebuilt[0].ArticleID != 2 {
		t.Fatalf("ricostruzione inattesa: %+v", rebuilt)
	}
	if rebuilt[0].CostUSD != 0.0123 {
		t.Fatalf("usage perso nella ricostruzione: %+v", rebuilt[0])
	}
}

func TestHistoryReplacesSameArticle(t *testing.T) {
	svc, err := New(Config{CacheDir: t.TempDir()}, nil, nil, testLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	first := enhancedFixture(7, "Titolo vecchio", time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC))
	second := enhancedFixture(7, "Titolo nuovo", time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC))
	svc.recordHistory(first)
	svc.recordHistory(second)

	got := svc.History()
	if len(got) != 1 || got[0].Title != "Titolo nuovo" {
		t.Fatalf("sostituzione non riuscita: %+v", got)
	}
}

func TestHistoryRebuildIgnoresBrokenFiles(t *testing.T) {
	dir := t.TempDir()
	svc, err := New(Config{CacheDir: dir}, nil, nil, testLogger())
	if err != nil {
		t.Fatal(err)
	}
	svc.Close()

	enhanceDir := filepath.Join(dir, "enhance")
	if err := os.WriteFile(filepath.Join(enhanceDir, "3.json"), []byte("{non json"), 0o644); err != nil {
		t.Fatal(err)
	}
	valid := enhancedFixture(4, "Valido", time.Now())
	raw, err := json.Marshal(valid)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(enhanceDir, "4.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(enhanceDir, "history.json")); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}

	svc2, err := New(Config{CacheDir: dir}, nil, nil, testLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer svc2.Close()
	got := svc2.History()
	if len(got) != 1 || got[0].ArticleID != 4 {
		t.Fatalf("file corrotto non ignorato: %+v", got)
	}
}
