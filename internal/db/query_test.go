package db

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildMatch(t *testing.T) {
	cases := []struct {
		q      string
		mode   string
		prefix bool
		want   string
		terms  []string
	}{
		{"robot", "any", false, `("robot")`, []string{"robot"}},
		{"robot dna", "any", false, `("robot" OR "dna")`, []string{"robot", "dna"}},
		{"robot dna", "all", false, `("robot" AND "dna")`, []string{"robot", "dna"}},
		{"robot dna", "all", true, `(robot* AND dna*)`, []string{"robot", "dna"}},
		{`"clima caldo" energia`, "any", false, `"clima caldo" AND ("energia")`, []string{"clima caldo", "energia"}},
		{`"clima caldo" energia`, "phrase", false, `"clima caldo" AND "energia"`, []string{"clima caldo", "energia"}},
		{"Perché città", "any", false, `("Perché" OR "città")`, []string{"Perché", "città"}},
		{"robot robot", "any", false, `("robot" OR "robot")`, []string{"robot"}},
		{"   ", "any", false, "", nil},
		{"!!!", "any", false, "", nil},
	}
	for _, c := range cases {
		got, terms := buildMatch(c.q, c.mode, c.prefix)
		if got != c.want {
			t.Errorf("buildMatch(%q,%q,%v) = %q, atteso %q", c.q, c.mode, c.prefix, got, c.want)
		}
		if strings.Join(terms, "|") != strings.Join(c.terms, "|") {
			t.Errorf("termini di %q = %v, attesi %v", c.q, terms, c.terms)
		}
	}
}

func TestRenderMarked(t *testing.T) {
	got := renderMarked("un \x01robot\x02 & <b>")
	want := "un <mark>robot</mark> &amp; &lt;b&gt;"
	if got != want {
		t.Errorf("renderMarked = %q, atteso %q", got, want)
	}
}

func TestParagraphsHTML(t *testing.T) {
	got := paragraphsHTML("primo\n\n\nsecondo & terzo\n\n  \n")
	want := "<p>primo</p><p>\nsecondo &amp; terzo</p>"
	if got != want {
		t.Errorf("paragraphsHTML = %q, atteso %q", got, want)
	}
}

// newFixture builds a small database with the real schema, so query tests run
// everywhere without the 245 MB archive.
func newFixture(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fixture.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()

	stmts := []string{
		`CREATE TABLE issues (id INTEGER PRIMARY KEY, number INTEGER, year INTEGER,
			month TEXT, cover TEXT)`,
		`CREATE TABLE rubriche (id INTEGER PRIMARY KEY, name TEXT, n INTEGER DEFAULT 0)`,
		`CREATE TABLE authors (id INTEGER PRIMARY KEY, name TEXT NOT NULL,
			sort TEXT NOT NULL, n INTEGER DEFAULT 0)`,
		`CREATE TABLE categories (id INTEGER PRIMARY KEY, name TEXT NOT NULL,
			n INTEGER DEFAULT 0)`,
		`CREATE TABLE articles (
			id INTEGER PRIMARY KEY, issue_id INTEGER NOT NULL, rubrica_id INTEGER,
			title TEXT NOT NULL, abstract TEXT, body TEXT, file TEXT NOT NULL,
			iso INTEGER NOT NULL DEFAULT 0, size INTEGER, seq INTEGER, year INTEGER,
			number INTEGER, month TEXT, authors_text TEXT, categories_text TEXT,
			authors_json TEXT, categories_json TEXT)`,
		`CREATE TABLE article_authors (article_id INTEGER NOT NULL,
			author_id INTEGER NOT NULL, PRIMARY KEY (article_id, author_id))`,
		`CREATE TABLE article_categories (article_id INTEGER NOT NULL,
			category_id INTEGER NOT NULL, PRIMARY KEY (article_id, category_id))`,
		`CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT)`,
		`CREATE VIRTUAL TABLE search USING fts5(
			title, abstract, authors_text, categories_text, body,
			content='articles', content_rowid='id',
			tokenize="unicode61 remove_diacritics 2")`,
		`INSERT INTO issues VALUES
			(1, 0, 1968, 'Luglio', '000.jpg'),
			(2, 1, 1968, 'Settembre', '001.jpg')`,
		`INSERT INTO rubriche VALUES (1, 'Giochi Matematici', 1)`,
		`INSERT INTO authors VALUES
			(1, 'Ada Lovelace', 'lovelace ada', 2),
			(2, 'Bruno Rossi', 'rossi bruno', 1)`,
		`INSERT INTO categories VALUES
			(1, 'Fisica', 1), (2, 'Matematica', 1)`,
		`INSERT INTO articles VALUES
			(1, 1, 1, 'Il robot che impara', 'Un automa capace di percepire',
			 'Un robot impara davvero.' || char(10) || char(10) || 'Secondo paragrafo.',
			 '1968_000_1.pdf', 2, 1000, 1, 1968, 0, 'Luglio',
			 'Ada Lovelace', 'Fisica',
			 '[{"id":1,"name":"Ada Lovelace"}]', '[{"id":1,"name":"Fisica"}]'),
			(2, 1, 0, 'Perché il cielo è blu', 'La diffusione della luce',
			 'La luce del sole attraversa l''atmosfera.',
			 '1968_000_2.pdf', 2, 1200, 2, 1968, 0, 'Luglio',
			 'Bruno Rossi', 'Fisica',
			 '[{"id":2,"name":"Bruno Rossi"}]', '[{"id":1,"name":"Fisica"}]'),
			(3, 2, 0, 'Città e periferia', 'Urbanistica e società',
			 'Le città crescono.', '1968_001_1.pdf', 2, 900, 1, 1968, 1, 'Settembre',
			 'Ada Lovelace', 'Matematica',
			 '[{"id":1,"name":"Ada Lovelace"}]', '[{"id":2,"name":"Matematica"}]')`,
		`INSERT INTO article_authors VALUES (1,1),(2,2),(3,1)`,
		`INSERT INTO article_categories VALUES (1,1),(2,1),(3,2)`,
		`INSERT INTO meta VALUES ('schema','1'),('built','2026-01-01T00:00:00')`,
		`INSERT INTO search (search) VALUES ('rebuild')`,
	}
	for _, q := range stmts {
		if _, err := raw.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	raw.Close()

	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func TestSearchFixture(t *testing.T) {
	store := newFixture(t)
	ctx := context.Background()

	res, err := store.Search(ctx, SearchQuery{Q: "robot", Mode: "any", Fulltext: true, Page: 1, Per: 20})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 1 || len(res.Results) != 1 {
		t.Fatalf("attesi 1 risultato, ottenuti %d/%d", res.Total, len(res.Results))
	}
	r := res.Results[0]
	if r.ID != 1 || r.Cover != "/covers/000.jpg" {
		t.Errorf("riga inattesa: %+v", r)
	}
	if r.Snippet == nil || !strings.Contains(*r.Snippet, "<mark>robot</mark>") {
		t.Errorf("snippet senza evidenziazione: %v", r.Snippet)
	}
	if len(r.Authors) != 1 || r.Authors[0].Name != "Ada Lovelace" {
		t.Errorf("autori inattesi: %+v", r.Authors)
	}
	if res.Query.Q != "robot" || res.Query.Mode != "any" || !res.Query.Fulltext {
		t.Errorf("eco della query errata: %+v", res.Query)
	}
	if res.Pages != 1 || res.TookMS < 0 {
		t.Errorf("paginazione inattesa: %+v", res)
	}
}

func TestSearchMetadataOnly(t *testing.T) {
	store := newFixture(t)
	ctx := context.Background()

	// "paragrafo" appears only in the body: excluded by fulltext=0.
	res, err := store.Search(ctx, SearchQuery{Q: "paragrafo", Fulltext: false, Per: 20})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 0 {
		t.Errorf("la ricerca base non deve leggere il corpo, trovati %d", res.Total)
	}

	// "automa" is in the abstract: included.
	res, err = store.Search(ctx, SearchQuery{Q: "automa", Fulltext: false, Per: 20})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 1 || res.Results[0].ID != 1 {
		t.Errorf("ricerca base nell'abstract fallita: %+v", res.Results)
	}
}

func TestSearchFilters(t *testing.T) {
	store := newFixture(t)
	ctx := context.Background()

	cases := []struct {
		name string
		q    SearchQuery
		want []int64
	}{
		{"anni", SearchQuery{Years: []int{1968}, Per: 20}, []int64{3, 1, 2}},
		{"categoria", SearchQuery{Cats: []int{1}, Per: 20}, []int64{1, 2}},
		{"autore", SearchQuery{Authors: []int{1}, Per: 20}, []int64{3, 1}},
		{"rubrica", SearchQuery{Rubriche: []int{1}, Per: 20}, []int64{1}},
		{"ordine vecchio", SearchQuery{Sort: "oldest", Per: 20}, []int64{1, 2, 3}},
		{"ordine titolo", SearchQuery{Sort: "title", Per: 20}, []int64{3, 1, 2}},
	}
	for _, c := range cases {
		res, err := store.Search(ctx, c.q)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if len(res.Results) != len(c.want) {
			t.Errorf("%s: attesi %d risultati, ottenuti %d", c.name, len(c.want), len(res.Results))
			continue
		}
		for i, id := range c.want {
			if res.Results[i].ID != id {
				t.Errorf("%s: posizione %d, atteso id %d, ottenuto %d", c.name, i, id, res.Results[i].ID)
			}
		}
	}
}

func TestArticleFixture(t *testing.T) {
	store := newFixture(t)
	ctx := context.Background()

	a, err := store.Article(ctx, 1, "robot", "any", false)
	if err != nil {
		t.Fatal(err)
	}
	if a == nil {
		t.Fatal("articolo 1 assente")
	}
	if !a.BodyHasMarks || a.BodyHTML == nil || !strings.Contains(*a.BodyHTML, "<mark>robot</mark>") {
		t.Errorf("evidenziazione assente: %+v", a.BodyHTML)
	}
	if a.BodyLen != len([]rune("Un robot impara davvero.\n\nSecondo paragrafo.")) {
		t.Errorf("body_len = %d", a.BodyLen)
	}
	if a.Position != 1 || a.IssueTotal != 2 {
		t.Errorf("posizione = %d/%d", a.Position, a.IssueTotal)
	}
	if a.Prev != nil || a.Next == nil || a.Next.ID != 2 {
		t.Errorf("navigazione errata: prev=%+v next=%+v", a.Prev, a.Next)
	}
	if a.IssueCover == nil || *a.IssueCover != "/covers/000.jpg" {
		t.Errorf("copertina = %v", a.IssueCover)
	}
	if a.Rubrica == nil || *a.Rubrica != "Giochi Matematici" {
		t.Errorf("rubrica = %v", a.Rubrica)
	}

	plain, err := store.Article(ctx, 1, "", "any", false)
	if err != nil {
		t.Fatal(err)
	}
	if plain.BodyHasMarks {
		t.Error("senza query non devono esserci marcatori")
	}

	missing, err := store.Article(ctx, 999, "", "any", false)
	if err != nil || missing != nil {
		t.Errorf("articolo inesistente: %v %v", missing, err)
	}
}

func TestIssueAndIndexesFixture(t *testing.T) {
	store := newFixture(t)
	ctx := context.Background()

	iss, err := store.Issue(ctx, 1)
	if err != nil || iss == nil {
		t.Fatalf("numero 1: %v %v", iss, err)
	}
	if len(iss.Articles) != 2 || iss.Articles[0].ID != 1 || !iss.Articles[0].HasBody {
		t.Errorf("indice del numero errato: %+v", iss.Articles)
	}

	vols, err := store.Volumes(ctx)
	if err != nil || len(vols) != 1 {
		t.Fatalf("volumi: %v %v", vols, err)
	}
	if vols[0].Year != 1968 || vols[0].Issues != 2 || vols[0].Articles != 3 || vols[0].FirstID != 1 {
		t.Errorf("volume errato: %+v", vols[0])
	}

	issues, err := store.IssuesByYear(ctx, 1968)
	if err != nil || len(issues) != 2 {
		t.Fatalf("numeri 1968: %v %v", issues, err)
	}
	if issues[1].Articles != 1 {
		t.Errorf("conteggio articoli errato: %+v", issues[1])
	}

	authors, err := store.Authors(ctx)
	if err != nil || len(authors) != 2 {
		t.Fatalf("autori: %v %v", authors, err)
	}
	if authors[0].Name != "Ada Lovelace" || authors[0].N != 2 {
		t.Errorf("autore errato: %+v", authors[0])
	}

	cats, err := store.Categories(ctx)
	if err != nil || len(cats) != 2 || cats[0].Name != "Fisica" {
		t.Fatalf("categorie: %v %v", cats, err)
	}
	rubs, err := store.Rubriche(ctx)
	if err != nil || len(rubs) != 1 {
		t.Fatalf("rubriche: %v %v", rubs, err)
	}

	ad, err := store.AuthorDetail(ctx, 1)
	if err != nil || ad == nil {
		t.Fatalf("dettaglio autore: %v %v", ad, err)
	}
	if ad.N != 2 || len(ad.Articles) != 2 || ad.Articles[0].ID != 3 {
		t.Errorf("dettaglio autore errato: %+v", ad)
	}

	cd, err := store.CategoryDetail(ctx, 1)
	if err != nil || cd == nil {
		t.Fatalf("dettaglio categoria: %v %v", cd, err)
	}
	if cd.N != 1 || len(cd.Articles) != 2 {
		t.Errorf("dettaglio categoria errato: %+v", cd)
	}

	sm, err := store.Summary(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if sm.Articles != 3 || sm.Issues != 2 || sm.Authors != 2 || sm.WithText != 3 {
		t.Errorf("statistiche errate: %+v", sm)
	}
	if sm.FirstYear != 1968 || sm.LastYear != 1968 || !sm.PDFAvailable {
		t.Errorf("statistiche errate: %+v", sm)
	}
	if sm.Meta["schema"] != "1" {
		t.Errorf("meta errata: %+v", sm.Meta)
	}
}

func TestSearchInvalidPageIsClamped(t *testing.T) {
	store := newFixture(t)
	ctx := context.Background()

	res, err := store.Search(ctx, SearchQuery{Page: 0, Per: 9999})
	if err != nil {
		t.Fatal(err)
	}
	if res.Page != 1 || res.Per != MaxPerPage {
		t.Errorf("paginazione non normalizzata: page=%d per=%d", res.Page, res.Per)
	}
}
