package db

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCorruptDatabaseFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.db")
	if err := os.WriteFile(path, []byte("questo non è un database SQLite"), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := Open(path)
	if err == nil {
		defer store.Close()
		_, err = store.Summary(context.Background(), false)
	}
	if err == nil {
		t.Fatal("un database corrotto è stato accettato")
	}
}

// TestFTS5 proves that the pure-Go driver ships with FTS5 enabled and that
// the tokenizer used by the archive is available.
func TestFTS5(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.db")

	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`CREATE TABLE articles (id INTEGER PRIMARY KEY, title TEXT, body TEXT)`,
		`CREATE VIRTUAL TABLE search USING fts5(
			title, body,
			content='articles', content_rowid='id',
			tokenize="unicode61 remove_diacritics 2"
		)`,
		`INSERT INTO articles (id, title, body) VALUES
			(1, 'Il robot che impara', 'Un automa capace di percezione'),
			(2, 'Perché il cielo è blu', 'La diffusione della luce'),
			(3, 'Città e periferia', 'Urbanistica e società')`,
		`INSERT INTO search (search) VALUES ('rebuild')`,
	}
	for _, q := range stmts {
		if _, err := raw.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	raw.Close()

	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cases := map[string]int{
		"robot":   1,
		"perche":  1, // remove_diacritics: "perché"
		"citta":   1,
		"robot*":  1,
		"societa": 1,
	}
	for q, want := range cases {
		var n int
		err := st.DB().QueryRow(`SELECT count(*) FROM search WHERE search MATCH ?`, q).Scan(&n)
		if err != nil {
			t.Fatalf("MATCH %q: %v", q, err)
		}
		if n != want {
			t.Errorf("MATCH %q: attesi %d risultati, ottenuti %d", q, want, n)
		}
	}

	// bm25 is the ranking function used by the application.
	var title string
	err = st.DB().QueryRow(
		`SELECT a.title FROM search JOIN articles a ON a.id = search.rowid
		 WHERE search MATCH ? ORDER BY bm25(search) LIMIT 1`, "robot").
		Scan(&title)
	if err != nil {
		t.Fatalf("bm25: %v", err)
	}
	if title != "Il robot che impara" {
		t.Errorf("titolo inatteso: %q", title)
	}
}

// TestOpenRealArchive runs against the real 245 MB archive when LESCIENZE_DB
// is set, so the spike can be repeated on the Raspberry Pi.
func TestOpenRealArchive(t *testing.T) {
	path := os.Getenv("LESCIENZE_DB")
	if path == "" {
		t.Skip("LESCIENZE_DB non impostato")
	}
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	stats, err := st.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("statistiche: %+v", stats)
	if stats.Articles != 4576 {
		t.Errorf("attesi 4576 articoli, ottenuti %d", stats.Articles)
	}

	queries := []struct {
		match string
		min   int
	}{
		{"robot", 1},
		{"perche", 1},
		{"citta", 1},
		{"relativita", 1},
		{"dna", 1},
	}
	for _, q := range queries {
		start := time.Now()
		var n int
		err := st.DB().QueryRow(
			`SELECT count(*) FROM search JOIN articles a ON a.id = search.rowid
			 WHERE search MATCH ?`, q.match).Scan(&n)
		if err != nil {
			t.Fatalf("MATCH %q: %v", q.match, err)
		}
		t.Logf("MATCH %-12q %5d risultati in %v", q.match, n, time.Since(start).Round(time.Microsecond))
		if n < q.min {
			t.Errorf("MATCH %q: attesi almeno %d risultati, ottenuti %d", q.match, q.min, n)
		}
	}
}

// BenchmarkArchiveSearch measures FTS5 query latency on the real archive.
// Run with: LESCIENZE_DB=/path/library.db go test ./internal/db -bench . -benchmem
func BenchmarkArchiveSearch(b *testing.B) {
	path := os.Getenv("LESCIENZE_DB")
	if path == "" {
		b.Skip("LESCIENZE_DB non impostato")
	}
	st, err := Open(path)
	if err != nil {
		b.Fatal(err)
	}
	defer st.Close()

	queries := []string{"robot", "perche", "citta", "relativita", "dna"}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, q := range queries {
			var n int
			if err := st.DB().QueryRow(
				`SELECT count(*) FROM search JOIN articles a ON a.id = search.rowid
				 WHERE search MATCH ?`, q).Scan(&n); err != nil {
				b.Fatal(err)
			}
		}
	}
}
