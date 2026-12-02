// Package dbconvert converts the original 2010 LeScienze.db shipped inside
// the DVD installer into the normalized library.db used by the server.
package dbconvert

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const schemaVersion = 1

// Options configures a conversion.
type Options struct {
	SourceDB  string
	CoversDir string
	OutDB     string
	OutCovers string
	ISO1Name  string
	ISO2Name  string
	ISO1Sizes map[string]int64 // lowercase file name -> size
	ISO2Sizes map[string]int64
	Progress  func(done, total int)
}

// Stats summarizes the generated archive.
type Stats struct {
	Articles   int
	Issues     int
	Authors    int
	Categories int
	Rubriche   int
	Covers     int
	WithText   int
	Missing    []string
	Duplicates int
	ISO1Files  int
	ISO2Files  int
}

type issue struct {
	id     int64
	number int64
	year   int64
	month  string
	cover  sql.NullString
}

type ref struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Convert reads the original database and writes a normalized library.db
// plus the covers directory.
func Convert(ctx context.Context, opt Options) (Stats, error) {
	st := Stats{Missing: []string{}}
	if opt.SourceDB == "" || opt.OutDB == "" {
		return st, errors.New("sorgente o destinazione mancante")
	}
	if _, err := os.Stat(opt.SourceDB); err != nil {
		return st, fmt.Errorf("database originale: %w", err)
	}
	if opt.OutCovers == "" {
		opt.OutCovers = filepath.Join(filepath.Dir(opt.OutDB), "..", "copertine")
	}

	// Covers first: issues.cover is NULL when the file is missing.
	if opt.CoversDir != "" {
		n, err := copyCovers(opt.CoversDir, opt.OutCovers)
		if err != nil {
			return st, err
		}
		st.Covers = n
	}

	src, err := sql.Open("sqlite", readOnlyDSN(opt.SourceDB))
	if err != nil {
		return st, err
	}
	defer src.Close()
	src.SetMaxOpenConns(1)

	tmp := opt.OutDB + ".tmp"
	_ = os.Remove(tmp)
	dst, err := sql.Open("sqlite", tmp)
	if err != nil {
		return st, err
	}
	defer dst.Close()
	dst.SetMaxOpenConns(1)

	if _, err := dst.Exec(`PRAGMA page_size=4096`); err != nil {
		return st, err
	}
	for _, p := range []string{`PRAGMA journal_mode=OFF`, `PRAGMA synchronous=OFF`} {
		if _, err := dst.Exec(p); err != nil {
			return st, err
		}
	}
	if err := createSchema(dst); err != nil {
		return st, err
	}

	tx, err := dst.BeginTx(ctx, nil)
	if err != nil {
		return st, err
	}
	defer tx.Rollback()

	issues, err := loadIssues(src, opt.OutCovers)
	if err != nil {
		return st, err
	}
	st.Issues = len(issues)
	if err := insertIssues(tx, issues); err != nil {
		return st, err
	}

	rubriche, err := loadSimple(src, "SELECT Id,Rubrica FROM Rubriche")
	if err != nil {
		return st, err
	}
	st.Rubriche = len(rubriche)
	rubCounts, err := counts(src, "SELECT IdRubrica,COUNT(*) FROM Articoli GROUP BY IdRubrica")
	if err != nil {
		return st, err
	}
	if err := insertSimple(tx, "rubriche", rubriche, rubCounts); err != nil {
		return st, err
	}

	cats, err := loadCategories(src)
	if err != nil {
		return st, err
	}
	st.Categories = len(cats)

	authors, err := loadAuthors(src)
	if err != nil {
		return st, err
	}
	st.Authors = len(authors)

	artAuthors, err := loadJoin(src, "SELECT IdArticolo,IdAutore FROM Articoli_Autori")
	if err != nil {
		return st, err
	}
	artCats, err := loadJoin(src, "SELECT IdArticolo,IdCategoria FROM Articoli_Categorie")
	if err != nil {
		return st, err
	}
	catCounts := map[int64]int64{}
	for _, ids := range artCats {
		for _, id := range ids {
			catCounts[id]++
		}
	}
	authorCounts := map[int64]int64{}
	for _, ids := range artAuthors {
		for _, id := range ids {
			authorCounts[id]++
		}
	}
	if err := insertSimple(tx, "categories", cats, catCounts); err != nil {
		return st, err
	}
	if err := insertAuthors(tx, authors, authorCounts); err != nil {
		return st, err
	}

	artStmt, err := tx.Prepare(`INSERT INTO articles
		(id,issue_id,rubrica_id,title,abstract,body,file,iso,size,seq,
		 year,number,month,authors_text,categories_text,authors_json,categories_json)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return st, err
	}
	defer artStmt.Close()
	aaStmt, err := tx.Prepare(`INSERT INTO article_authors(article_id,author_id) VALUES(?,?)`)
	if err != nil {
		return st, err
	}
	defer aaStmt.Close()
	acStmt, err := tx.Prepare(`INSERT INTO article_categories(article_id,category_id) VALUES(?,?)`)
	if err != nil {
		return st, err
	}
	defer acStmt.Close()

	rows, err := src.QueryContext(ctx, `
		SELECT a.Id, a.IdRivista, a.IdRubrica, a.Titolo, a.Abstract, a.FilePDF,
		       r.TestoEsteso
		FROM Articoli a
		LEFT JOIN RicercaEstesa r ON r.IdArticolo = a.Id
		ORDER BY a.Id`)
	if err != nil {
		return st, err
	}
	defer rows.Close()

	seen := map[string]bool{}
	for rows.Next() {
		var (
			aid, iid       int64
			rid            sql.NullInt64
			title, abs, fp []byte
			body           []byte
		)
		if err := rows.Scan(&aid, &iid, &rid, &title, &abs, &fp, &body); err != nil {
			return st, err
		}
		rawTitle := prettyTitle(smartDecode(title))
		rawAbs := cleanText(smartDecode(abs))
		file := cleanLine(smartDecode(fp))
		low := strings.ToLower(file)
		if seen[low] {
			st.Duplicates++
		}
		seen[low] = true

		var iso int64
		var size any
		if n, ok := opt.ISO1Sizes[low]; ok {
			iso, size = 1, n
			st.ISO1Files++
		} else if n, ok := opt.ISO2Sizes[low]; ok {
			iso, size = 2, n
			st.ISO2Files++
		} else {
			st.Missing = append(st.Missing, file)
		}

		iss, ok := issues[iid]
		if !ok {
			iss = issue{year: 0, number: 0, month: ""}
		}

		aIDs := artAuthors[aid]
		cIDs := artCats[aid]
		aRefs := make([]ref, 0, len(aIDs))
		cRefs := make([]ref, 0, len(cIDs))
		aNames := make([]string, 0, len(aIDs))
		cNames := make([]string, 0, len(cIDs))
		for _, id := range aIDs {
			name := authors[id]
			if name == "" {
				name = "?"
			}
			aRefs = append(aRefs, ref{ID: id, Name: name})
			aNames = append(aNames, name)
		}
		for _, id := range cIDs {
			name := cats[id]
			if name == "" {
				name = "?"
			}
			cRefs = append(cRefs, ref{ID: id, Name: name})
			cNames = append(cNames, name)
		}
		aJSON, _ := json.Marshal(aRefs)
		cJSON, _ := json.Marshal(cRefs)

		titleOut := normalizeInline(rawTitle)
		absOut := normalizeInline(rawAbs)
		aText := strings.Join(aNames, ", ")
		bodyOut := normalizeBody(smartDecode(body), rawTitle, rawAbs, aText)
		if bodyOut != "" {
			st.WithText++
		}

		if _, err := artStmt.Exec(
			aid, iid, nullInt(rid), titleOut, absOut, bodyOut, file, iso, size,
			parseSeq(file), iss.year, iss.number, iss.month,
			strings.Join(aNames, ", "), strings.Join(cNames, ", "),
			string(aJSON), string(cJSON),
		); err != nil {
			return st, fmt.Errorf("articolo %d: %w", aid, err)
		}
		for _, id := range aIDs {
			if _, err := aaStmt.Exec(aid, id); err != nil {
				return st, err
			}
		}
		for _, id := range cIDs {
			if _, err := acStmt.Exec(aid, id); err != nil {
				return st, err
			}
		}
		st.Articles++
		if opt.Progress != nil && st.Articles%500 == 0 {
			opt.Progress(st.Articles, 4576)
		}
	}
	if err := rows.Err(); err != nil {
		return st, err
	}
	st.ISO1Files = len(opt.ISO1Sizes)
	st.ISO2Files = len(opt.ISO2Sizes)
	if err := tx.Commit(); err != nil {
		return st, err
	}

	for _, q := range []string{
		`CREATE INDEX idx_articles_year ON articles(year,number,seq)`,
		`CREATE INDEX idx_articles_issue ON articles(issue_id,seq)`,
		`CREATE INDEX idx_articles_rubrica ON articles(rubrica_id)`,
		`CREATE INDEX idx_aa_author ON article_authors(author_id,article_id)`,
		`CREATE INDEX idx_ac_cat ON article_categories(category_id,article_id)`,
		`INSERT INTO search(search) VALUES('rebuild')`,
		`INSERT INTO search(search) VALUES('optimize')`,
	} {
		if _, err := dst.Exec(q); err != nil {
			return st, fmt.Errorf("indici/FTS: %w", err)
		}
	}

	meta := map[string]string{
		"schema":     fmt.Sprint(schemaVersion),
		"built":      time.Now().Format("2006-01-02T15:04:05"),
		"articles":   fmt.Sprint(st.Articles),
		"issues":     fmt.Sprint(st.Issues),
		"authors":    fmt.Sprint(st.Authors),
		"categories": fmt.Sprint(st.Categories),
		"iso1":       opt.ISO1Name,
		"iso2":       opt.ISO2Name,
		"iso1_files": fmt.Sprint(len(opt.ISO1Sizes)),
		"iso2_files": fmt.Sprint(len(opt.ISO2Sizes)),
		"missing":    mustJSON(st.Missing),
	}
	for k, v := range meta {
		if _, err := dst.Exec(`INSERT INTO meta(key,value) VALUES(?,?)`, k, v); err != nil {
			return st, err
		}
	}
	if _, err := dst.Exec(`PRAGMA optimize`); err != nil {
		return st, err
	}
	if err := dst.Close(); err != nil {
		return st, err
	}
	if err := os.Rename(tmp, opt.OutDB); err != nil {
		return st, err
	}
	return st, nil
}

func readOnlyDSN(path string) string {
	u := &url.URL{Scheme: "file", Path: path}
	q := u.Query()
	q.Set("mode", "ro")
	q.Set("_pragma", "query_only(1)")
	u.RawQuery = q.Encode()
	return u.String()
}

func createSchema(db *sql.DB) error {
	stmts := []string{
		`CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT)`,
		`CREATE TABLE issues (id INTEGER PRIMARY KEY, number INTEGER NOT NULL,
			year INTEGER NOT NULL, month TEXT NOT NULL, cover TEXT)`,
		`CREATE TABLE articles (id INTEGER PRIMARY KEY, issue_id INTEGER NOT NULL,
			rubrica_id INTEGER, title TEXT NOT NULL, abstract TEXT, body TEXT,
			file TEXT NOT NULL, iso INTEGER NOT NULL DEFAULT 0, size INTEGER,
			seq INTEGER, year INTEGER, number INTEGER, month TEXT,
			authors_text TEXT, categories_text TEXT, authors_json TEXT,
			categories_json TEXT)`,
		`CREATE TABLE authors (id INTEGER PRIMARY KEY, name TEXT NOT NULL,
			sort TEXT NOT NULL, n INTEGER DEFAULT 0)`,
		`CREATE TABLE categories (id INTEGER PRIMARY KEY, name TEXT NOT NULL,
			n INTEGER DEFAULT 0)`,
		`CREATE TABLE rubriche (id INTEGER PRIMARY KEY, name TEXT NOT NULL,
			n INTEGER DEFAULT 0)`,
		`CREATE TABLE article_authors (article_id INTEGER NOT NULL,
			author_id INTEGER NOT NULL, PRIMARY KEY (article_id, author_id))`,
		`CREATE TABLE article_categories (article_id INTEGER NOT NULL,
			category_id INTEGER NOT NULL, PRIMARY KEY (article_id, category_id))`,
		`CREATE VIRTUAL TABLE search USING fts5(
			title, abstract, authors_text, categories_text, body,
			content='articles', content_rowid='id',
			tokenize="unicode61 remove_diacritics 2")`,
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			return fmt.Errorf("schema: %w", err)
		}
	}
	return nil
}

func loadIssues(src *sql.DB, covers string) (map[int64]issue, error) {
	rows, err := src.Query(`SELECT Id,Numero,Anno,Mese,FileCopertina FROM Riviste`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]issue{}
	for rows.Next() {
		var (
			id, number, year int64
			month, cover     []byte
		)
		if err := rows.Scan(&id, &number, &year, &month, &cover); err != nil {
			return nil, err
		}
		iss := issue{id: id, number: number, year: year, month: monthName(smartDecode(month))}
		name := fmt.Sprintf("%03d.jpg", id-1)
		if _, err := os.Stat(filepath.Join(covers, name)); err == nil {
			iss.cover = sql.NullString{String: name, Valid: true}
		}
		out[id] = iss
	}
	return out, rows.Err()
}

func loadSimple(src *sql.DB, rowsSQL string) (map[int64]string, error) {
	rows, err := src.Query(rowsSQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var name []byte
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[id] = cleanLine(smartDecode(name))
	}
	return out, rows.Err()
}

func loadCategories(src *sql.DB) (map[int64]string, error) {
	rows, err := src.Query(`SELECT Id,Categoria FROM Categorie`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var name []byte
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[id] = normalizeInline(prettyCategory(smartDecode(name)))
	}
	return out, rows.Err()
}

func loadAuthors(src *sql.DB) (map[int64]string, error) {
	rows, err := src.Query(`SELECT Id,Autore,Cognome,Nome FROM Autori`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var display, given, surname []byte
		if err := rows.Scan(&id, &display, &given, &surname); err != nil {
			return nil, err
		}
		out[id] = prettyAuthor(smartDecode(display), smartDecode(given), smartDecode(surname))
	}
	return out, rows.Err()
}

func loadJoin(src *sql.DB, q string) (map[int64][]int64, error) {
	rows, err := src.Query(q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]int64{}
	for rows.Next() {
		var a, b int64
		if err := rows.Scan(&a, &b); err != nil {
			return nil, err
		}
		out[a] = append(out[a], b)
	}
	for k := range out {
		sort.Slice(out[k], func(i, j int) bool { return out[k][i] < out[k][j] })
	}
	return out, rows.Err()
}

func counts(src *sql.DB, q string) (map[int64]int64, error) {
	rows, err := src.Query(q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int64{}
	for rows.Next() {
		var id, n int64
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

func insertIssues(tx *sql.Tx, issues map[int64]issue) error {
	stmt, err := tx.Prepare(`INSERT INTO issues(id,number,year,month,cover) VALUES(?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	ids := make([]int64, 0, len(issues))
	for id := range issues {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		iss := issues[id]
		if _, err := stmt.Exec(iss.id, iss.number, iss.year, iss.month, iss.cover); err != nil {
			return err
		}
	}
	return nil
}

func insertSimple(tx *sql.Tx, table string, values map[int64]string, counts map[int64]int64) error {
	stmt, err := tx.Prepare(`INSERT INTO ` + table + `(id,name,n) VALUES(?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	ids := make([]int64, 0, len(values))
	for id := range values {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		if _, err := stmt.Exec(id, values[id], counts[id]); err != nil {
			return err
		}
	}
	return nil
}

func insertAuthors(tx *sql.Tx, values map[int64]string, counts map[int64]int64) error {
	stmt, err := tx.Prepare(`INSERT INTO authors(id,name,sort,n) VALUES(?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	ids := make([]int64, 0, len(values))
	for id := range values {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		name := values[id]
		parts := strings.Fields(name)
		sortKey := name
		if len(parts) > 1 {
			sortKey = parts[len(parts)-1] + " " + strings.Join(parts[:len(parts)-1], " ")
		}
		if _, err := stmt.Exec(id, name, strings.ToLower(sortKey), counts[id]); err != nil {
			return err
		}
	}
	return nil
}

func copyCovers(src, dst string) (int, error) {
	files, err := filepath.Glob(filepath.Join(src, "*.jpg"))
	if err != nil {
		return 0, err
	}
	if len(files) == 0 {
		return 0, nil
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return 0, err
	}
	n := 0
	for _, p := range files {
		in, err := os.Open(p)
		if err != nil {
			return n, err
		}
		out, err := os.Create(filepath.Join(dst, filepath.Base(p)))
		if err != nil {
			in.Close()
			return n, err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			in.Close()
			return n, err
		}
		out.Close()
		in.Close()
		n++
	}
	return n, nil
}

func nullInt(n sql.NullInt64) any {
	if n.Valid {
		return n.Int64
	}
	return nil
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
