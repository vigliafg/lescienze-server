package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lescienze/internal/config"
	"lescienze/internal/enhance"
)

func TestAIHistoryEmpty(t *testing.T) {
	srv := newTestServer(t, &config.Config{})
	rec := get(t, srv.Handler(), "GET", "/api/ai/history")
	if rec.Code != 200 {
		t.Fatalf("atteso 200, ottenuto %d", rec.Code)
	}
	var body struct {
		Items []enhance.HistoryEntry `json:"items"`
		Total int                    `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Items == nil || body.Total != 0 {
		t.Fatalf("attesa lista vuota, ottenuto %+v", body)
	}
}

func TestAIHistoryPagination(t *testing.T) {
	dir := t.TempDir()
	enhanceDir := filepath.Join(dir, "enhance")
	if err := os.MkdirAll(enhanceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for i := 1; i <= 3; i++ {
		e := enhance.Enhanced{
			Version:    2,
			ArticleID:  int64(i),
			Title:      "Articolo " + string(rune('0'+i)),
			Year:       1990 + i,
			Number:     i,
			Created:    base.Add(time.Duration(i) * time.Hour),
			Paragraphs: []string{"testo"},
		}
		raw, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(enhanceDir, string(rune('0'+i))+".json"), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	svc, err := enhance.New(enhance.Config{CacheDir: dir, TextModel: "modello/test"}, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	srv := newTestServer(t, &config.Config{})
	srv.SetEnhancer(svc)

	rec := get(t, srv.Handler(), "GET", "/api/ai/history?limit=2&offset=2")
	if rec.Code != 200 {
		t.Fatalf("atteso 200, ottenuto %d", rec.Code)
	}
	var body struct {
		Items  []enhance.HistoryEntry `json:"items"`
		Total  int                    `json:"total"`
		Limit  int                    `json:"limit"`
		Offset int                    `json:"offset"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Total != 3 || len(body.Items) != 1 || body.Offset != 2 || body.Limit != 2 {
		t.Fatalf("paginazione inattesa: %+v", body)
	}
	// Newest first: 3, 2, 1, so offset 2 is the oldest.
	if body.Items[0].ArticleID != 1 {
		t.Fatalf("ordine inatteso: %+v", body.Items)
	}
}
