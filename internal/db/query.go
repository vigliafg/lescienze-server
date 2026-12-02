package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// MaxPerPage is the hard limit accepted by the search endpoint, matching the
// Python reference implementation.
const MaxPerPage = 500

// snippetTokens is the number of tokens FTS5 includes in a result snippet.
const snippetTokens = 42

// ftWeights ranks title, abstract, authors and categories higher than the body.
const ftWeights = "8.0, 4.0, 3.0, 2.0, 1.0"

var (
	quotedRe = regexp.MustCompile(`"([^"]+)"`)
	wordRe   = regexp.MustCompile(`[\p{L}\p{N}\p{M}]+`)
)

// Ref is an author or category reference embedded in an article.
type Ref struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// SearchQuery is a parsed /api/search request.
type SearchQuery struct {
	Q        string
	Mode     string
	Prefix   bool
	Fulltext bool
	Sort     string
	Page     int
	Per      int
	Years    []int
	Cats     []int
	Authors  []int
	Rubriche []int
}

// SearchEcho repeats the effective query in the response.
type SearchEcho struct {
	Q        string `json:"q"`
	Mode     string `json:"mode"`
	Prefix   bool   `json:"prefix"`
	Fulltext bool   `json:"fulltext"`
	Sort     string `json:"sort"`
	Years    []int  `json:"years"`
	Cats     []int  `json:"cats"`
	Authors  []int  `json:"authors"`
	Rubriche []int  `json:"rubriche"`
}

// SearchResult is one row of the result list.
type SearchResult struct {
	ID         int64   `json:"id"`
	Title      string  `json:"title"`
	Abstract   string  `json:"abstract"`
	Authors    []Ref   `json:"authors"`
	Categories []Ref   `json:"categories"`
	Year       int     `json:"year"`
	Number     int     `json:"number"`
	Month      string  `json:"month"`
	RubricaID  int     `json:"rubrica_id"`
	ISO        int     `json:"iso"`
	File       string  `json:"file"`
	Cover      string  `json:"cover"`
	BodyLen    int     `json:"body_len"`
	Snippet    *string `json:"snippet"`
}

// SearchResponse is the JSON body of /api/search.
type SearchResponse struct {
	Total   int            `json:"total"`
	Page    int            `json:"page"`
	Per     int            `json:"per"`
	Pages   int            `json:"pages"`
	TookMS  float64        `json:"took_ms"`
	Terms   []string       `json:"terms"`
	Query   SearchEcho     `json:"query"`
	Results []SearchResult `json:"results"`
}

// Neighbor is the previous/next article inside an issue.
type Neighbor struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

// Article is the JSON body of /api/article/{id}.
type Article struct {
	ID           int64     `json:"id"`
	Title        string    `json:"title"`
	Abstract     string    `json:"abstract"`
	Authors      []Ref     `json:"authors"`
	Categories   []Ref     `json:"categories"`
	Year         int       `json:"year"`
	Number       int       `json:"number"`
	Month        string    `json:"month"`
	IssueID      int64     `json:"issue_id"`
	IssueCover   *string   `json:"issue_cover"`
	Rubrica      *string   `json:"rubrica"`
	RubricaID    int       `json:"rubrica_id"`
	File         string    `json:"file"`
	ISO          int       `json:"iso"`
	Size         int64     `json:"size"`
	Seq          int       `json:"seq"`
	BodyLen      int       `json:"body_len"`
	BodyHTML     *string   `json:"body_html"`
	BodyHasMarks bool      `json:"body_has_marks"`
	Position     int       `json:"position"`
	IssueTotal   int       `json:"issue_total"`
	Prev         *Neighbor `json:"prev"`
	Next         *Neighbor `json:"next"`
}

// IssueArticle is one article inside /api/issue/{id}.
type IssueArticle struct {
	ID         int64   `json:"id"`
	Title      string  `json:"title"`
	Abstract   string  `json:"abstract"`
	Authors    []Ref   `json:"authors"`
	Categories []Ref   `json:"categories"`
	File       string  `json:"file"`
	ISO        int     `json:"iso"`
	Seq        int     `json:"seq"`
	HasBody    bool    `json:"has_body"`
	Rubrica    *string `json:"rubrica"`
}

// Issue is the JSON body of /api/issue/{id}.
type Issue struct {
	ID       int64          `json:"id"`
	Number   int            `json:"number"`
	Year     int            `json:"year"`
	Month    string         `json:"month"`
	Cover    *string        `json:"cover"`
	Articles []IssueArticle `json:"articles"`
}

// Volume groups the issues of one year.
type Volume struct {
	Year        int `json:"year"`
	Issues      int `json:"issues"`
	Articles    int `json:"articles"`
	FirstNumber int `json:"first_number"`
	LastNumber  int `json:"last_number"`
	FirstID     int `json:"first_id"`
}

// IssueSummary is one item of /api/issues?year=.
type IssueSummary struct {
	ID       int64   `json:"id"`
	Number   int     `json:"number"`
	Year     int     `json:"year"`
	Month    string  `json:"month"`
	Cover    *string `json:"cover"`
	Articles int     `json:"articles"`
}

// Author is one item of /api/authors.
type Author struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Sort string `json:"sort"`
	N    int    `json:"n"`
}

// AuthorDetail is the JSON body of /api/author/{id}.
type AuthorDetail struct {
	ID       int64          `json:"id"`
	Name     string         `json:"name"`
	N        int            `json:"n"`
	Articles []SearchResult `json:"articles"`
}

// Category is one item of /api/categories.
type Category struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	N    int    `json:"n"`
}

// CategoryDetail is the JSON body of /api/category/{id}.
type CategoryDetail struct {
	ID       int64          `json:"id"`
	Name     string         `json:"name"`
	N        int            `json:"n"`
	Articles []SearchResult `json:"articles"`
}

// Rubrica is one item of /api/rubriche.
type Rubrica struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	N    int    `json:"n"`
}

// Summary is the JSON body of /api/stats.
type Summary struct {
	Articles     int               `json:"articles"`
	Issues       int               `json:"issues"`
	Authors      int               `json:"authors"`
	Categories   int               `json:"categories"`
	WithText     int               `json:"with_text"`
	FirstYear    int               `json:"first_year"`
	LastYear     int               `json:"last_year"`
	Meta         map[string]string `json:"meta"`
	PDFAvailable bool              `json:"pdf_available"`
}

// buildMatch turns user input into an FTS5 MATCH expression, mirroring the
// reference implementation: quoted phrases are kept together, the remaining
// words are OR-ed, AND-ed or joined as a phrase depending on mode.
func buildMatch(q, mode string, prefix bool) (string, []string) {
	q = strings.TrimSpace(q)
	if q == "" {
		return "", nil
	}

	var phrases []string
	for _, m := range quotedRe.FindAllStringSubmatch(q, -1) {
		if p := strings.TrimSpace(m[1]); p != "" {
			phrases = append(phrases, p)
		}
	}
	rest := quotedRe.ReplaceAllString(q, " ")
	words := wordRe.FindAllString(rest, -1)

	quoted := func(s string) string {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}

	parts := make([]string, 0, len(phrases)+1)
	for _, p := range phrases {
		parts = append(parts, quoted(p))
	}

	switch {
	case mode == "phrase":
		if len(words) > 0 {
			parts = append(parts, quoted(strings.Join(words, " ")))
		}
	case len(words) > 0:
		op := " OR "
		if mode == "all" {
			op = " AND "
		}
		toks := make([]string, len(words))
		for idx, w := range words {
			if prefix {
				toks[idx] = w + "*"
			} else {
				toks[idx] = quoted(w)
			}
		}
		parts = append(parts, "("+strings.Join(toks, op)+")")
	}

	if len(parts) == 0 {
		return "", nil
	}
	return strings.Join(parts, " AND "), parseTerms(q)
}

// parseTerms returns the searchable terms in input order, without duplicates.
func parseTerms(q string) []string {
	var terms []string
	for _, m := range quotedRe.FindAllStringSubmatch(q, -1) {
		terms = append(terms, strings.TrimSpace(m[1]))
	}
	rest := quotedRe.ReplaceAllString(q, " ")
	terms = append(terms, wordRe.FindAllString(rest, -1)...)

	seen := make(map[string]bool, len(terms))
	out := make([]string, 0, len(terms))
	for _, t := range terms {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		key := strings.ToLower(t)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, t)
	}
	return out
}

// ftsExpr restricts the match to the metadata columns for "base" search.
func ftsExpr(match string, fulltext bool) string {
	if fulltext {
		return match
	}
	return "{title abstract authors_text categories_text} : (" + match + ")"
}

// placeholder builds "?,?,?" for an IN clause.
func placeholder(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

// mergeAuthorIDs expands the requested author ids with every record sharing
// the same name, because the source database contains duplicates.
func (s *Store) mergeAuthorIDs(ctx context.Context, ids []int) ([]int, error) {
	if len(ids) == 0 {
		return ids, nil
	}
	args := intArgs(ids)
	rows, err := s.db.QueryContext(ctx,
		"SELECT DISTINCT name FROM authors WHERE id IN ("+placeholder(len(ids))+")", args...)
	if err != nil {
		return nil, err
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, err
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if len(names) == 0 {
		return ids, nil
	}

	args = make([]any, len(names))
	for idx, n := range names {
		args[idx] = n
	}
	rows, err = s.db.QueryContext(ctx,
		"SELECT id FROM authors WHERE name IN ("+placeholder(len(names))+") ORDER BY id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]int, 0, len(ids))
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func intArgs(v []int) []any {
	out := make([]any, len(v))
	for i, n := range v {
		out[i] = n
	}
	return out
}

// Search runs /api/search and returns the same JSON shape as the Python app.
func (s *Store) Search(ctx context.Context, q SearchQuery) (SearchResponse, error) {
	started := time.Now()
	if q.Page < 1 {
		q.Page = 1
	}
	if q.Per < 1 {
		q.Per = 20
	}
	if q.Per > MaxPerPage {
		q.Per = MaxPerPage
	}
	switch q.Mode {
	case "any", "all", "phrase":
	default:
		q.Mode = "any"
	}
	switch q.Sort {
	case "relevance", "oldest", "title", "newest":
	default:
		q.Sort = "relevance"
	}
	if q.Years == nil {
		q.Years = []int{}
	}
	if q.Cats == nil {
		q.Cats = []int{}
	}
	if q.Authors == nil {
		q.Authors = []int{}
	}
	if q.Rubriche == nil {
		q.Rubriche = []int{}
	}

	auths := q.Authors
	if len(auths) > 0 {
		merged, err := s.mergeAuthorIDs(ctx, auths)
		if err != nil {
			return SearchResponse{}, err
		}
		auths = merged
	}

	match, terms := buildMatch(q.Q, q.Mode, q.Prefix)
	if match != "" {
		match = ftsExpr(match, q.Fulltext)
	}
	if terms == nil {
		terms = []string{}
	}

	empty := SearchResponse{
		Page:    q.Page,
		Per:     q.Per,
		Terms:   terms,
		Query:   SearchEcho{q.Q, q.Mode, q.Prefix, q.Fulltext, q.Sort, q.Years, q.Cats, auths, q.Rubriche},
		Results: []SearchResult{},
	}
	if q.Q != "" && match == "" {
		empty.TookMS = tookMS(started)
		return empty, nil
	}

	var where []string
	var args []any
	if match != "" {
		where = append(where, "search MATCH ?")
		args = append(args, match)
	}
	if len(q.Years) > 0 {
		where = append(where, "a.year IN ("+placeholder(len(q.Years))+")")
		args = append(args, intArgs(q.Years)...)
	}
	if len(q.Cats) > 0 {
		where = append(where,
			"a.id IN (SELECT article_id FROM article_categories WHERE category_id IN ("+
				placeholder(len(q.Cats))+"))")
		args = append(args, intArgs(q.Cats)...)
	}
	if len(auths) > 0 {
		where = append(where,
			"a.id IN (SELECT article_id FROM article_authors WHERE author_id IN ("+
				placeholder(len(auths))+"))")
		args = append(args, intArgs(auths)...)
	}
	if len(q.Rubriche) > 0 {
		where = append(where, "a.rubrica_id IN ("+placeholder(len(q.Rubriche))+")")
		args = append(args, intArgs(q.Rubriche)...)
	}

	join := ""
	if match != "" {
		join = " JOIN search ON search.rowid = a.id"
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}

	var order string
	switch {
	case match != "" && q.Sort == "relevance":
		order = "bm25(search, " + ftWeights + "), a.year DESC, a.number DESC, a.seq ASC"
	case q.Sort == "oldest":
		order = "a.year ASC, a.number ASC, a.seq ASC"
	case q.Sort == "title":
		order = "a.title COLLATE NOCASE ASC"
	default:
		order = "a.year DESC, a.number DESC, a.seq ASC"
	}

	var total int
	if err := s.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM articles a"+join+whereSQL, args...).Scan(&total); err != nil {
		return SearchResponse{}, fmt.Errorf("conteggio ricerca: %w", err)
	}

	snippetSQL := ", NULL"
	rowArgs := make([]any, 0, len(args)+3)
	if match != "" {
		snippetSQL = ", snippet(search, -1, char(1), char(2), '…', ?)"
		rowArgs = append(rowArgs, snippetTokens)
	}
	rowArgs = append(rowArgs, args...)
	rowArgs = append(rowArgs, q.Per, (q.Page-1)*q.Per)

	rows, err := s.db.QueryContext(ctx, `
		SELECT a.id, a.title, a.abstract, a.authors_json, a.categories_json,
		       a.year, a.number, a.month, a.rubrica_id, a.iso, a.file,
		       a.issue_id, length(a.body)`+snippetSQL+`
		FROM articles a`+join+whereSQL+`
		ORDER BY `+order+`
		LIMIT ? OFFSET ?`, rowArgs...)
	if err != nil {
		return SearchResponse{}, fmt.Errorf("ricerca: %w", err)
	}
	defer rows.Close()

	results := make([]SearchResult, 0, q.Per)
	for rows.Next() {
		var (
			r              SearchResult
			abstract       sql.NullString
			authorsJSON    string
			categoriesJSON string
			rubricaID      sql.NullInt64
			issueID        int64
			snippet        sql.NullString
		)
		if err := rows.Scan(&r.ID, &r.Title, &abstract, &authorsJSON, &categoriesJSON,
			&r.Year, &r.Number, &r.Month, &rubricaID, &r.ISO, &r.File,
			&issueID, &r.BodyLen, &snippet); err != nil {
			return SearchResponse{}, err
		}
		r.Abstract = abstract.String
		r.RubricaID = int(rubricaID.Int64)
		r.Authors = decodeRefs(authorsJSON)
		r.Categories = decodeRefs(categoriesJSON)
		r.Cover = coverFor(issueID)
		if snippet.Valid {
			rendered := renderMarked(snippet.String)
			r.Snippet = &rendered
		}
		results = append(results, r)
	}
	if err := rows.Err(); err != nil {
		return SearchResponse{}, err
	}

	return SearchResponse{
		Total:   total,
		Page:    q.Page,
		Per:     q.Per,
		Pages:   (total + q.Per - 1) / q.Per,
		TookMS:  tookMS(started),
		Terms:   terms,
		Query:   SearchEcho{q.Q, q.Mode, q.Prefix, q.Fulltext, q.Sort, q.Years, q.Cats, auths, q.Rubriche},
		Results: results,
	}, nil
}

// Article returns one article with its issue context.
func (s *Store) Article(ctx context.Context, id int64, q, mode string, prefix bool) (*Article, error) {
	var (
		a              Article
		abstract       sql.NullString
		authorsJSON    string
		categoriesJSON string
		body           string
		issueCover     sql.NullString
		rubrica        sql.NullString
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT a.id, a.title, a.abstract, a.authors_json, a.categories_json,
		       a.year, a.number, a.month, a.issue_id, a.rubrica_id, a.file,
		       a.iso, a.size, a.seq, a.body, i.cover, rb.name
		FROM articles a
		JOIN issues i ON i.id = a.issue_id
		LEFT JOIN rubriche rb ON rb.id = a.rubrica_id
		WHERE a.id = ?`, id).Scan(
		&a.ID, &a.Title, &abstract, &authorsJSON, &categoriesJSON,
		&a.Year, &a.Number, &a.Month, &a.IssueID, &a.RubricaID, &a.File,
		&a.ISO, &a.Size, &a.Seq, &body, &issueCover, &rubrica)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	a.Abstract = abstract.String
	a.Authors = decodeRefs(authorsJSON)
	a.Categories = decodeRefs(categoriesJSON)
	if issueCover.Valid {
		c := coverURL(issueCover.String)
		a.IssueCover = &c
	}
	if rubrica.Valid {
		a.Rubrica = &rubrica.String
	}
	a.BodyLen = utf8.RuneCountInString(body)

	if body != "" {
		html := paragraphsHTML(body)
		a.BodyHTML = &html
		if match, _ := buildMatch(q, mode, prefix); match != "" {
			var hl sql.NullString
			err := s.db.QueryRowContext(ctx,
				"SELECT highlight(search, 4, char(1), char(2)) FROM search "+
					"WHERE rowid = ? AND search MATCH ?", id, match).Scan(&hl)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
			if hl.Valid {
				h := paragraphsHTML(hl.String)
				a.BodyHTML = &h
				a.BodyHasMarks = strings.Contains(hl.String, "\x01")
			}
		}
	}

	if err := s.db.QueryRowContext(ctx,
		"SELECT count(*) FROM articles WHERE issue_id = ? AND seq <= ?",
		a.IssueID, a.Seq).Scan(&a.Position); err != nil {
		return nil, err
	}
	if err := s.db.QueryRowContext(ctx,
		"SELECT count(*) FROM articles WHERE issue_id = ?", a.IssueID).Scan(&a.IssueTotal); err != nil {
		return nil, err
	}

	prev, err := s.neighbor(ctx, a.IssueID, a.Seq, "DESC")
	if err != nil {
		return nil, err
	}
	next, err := s.neighbor(ctx, a.IssueID, a.Seq, "ASC")
	if err != nil {
		return nil, err
	}
	a.Prev, a.Next = prev, next
	return &a, nil
}

func (s *Store) neighbor(ctx context.Context, issueID int64, seq int, dir string) (*Neighbor, error) {
	var n Neighbor
	op := "<"
	if dir == "ASC" {
		op = ">"
	}
	err := s.db.QueryRowContext(ctx,
		"SELECT id, title FROM articles WHERE issue_id = ? AND seq "+op+" ? "+
			"ORDER BY seq "+dir+" LIMIT 1", issueID, seq).Scan(&n.ID, &n.Title)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &n, nil
}

// Issue returns one issue with its article list.
func (s *Store) Issue(ctx context.Context, id int64) (*Issue, error) {
	var (
		iss   Issue
		cover sql.NullString
	)
	err := s.db.QueryRowContext(ctx,
		"SELECT id, number, year, month, cover FROM issues WHERE id = ?", id).
		Scan(&iss.ID, &iss.Number, &iss.Year, &iss.Month, &cover)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if cover.Valid {
		c := coverURL(cover.String)
		iss.Cover = &c
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT a.id, a.title, a.abstract, a.authors_json, a.categories_json,
		       a.file, a.iso, a.seq,
		       (a.body IS NOT NULL AND length(a.body) > 0) AS has_body,
		       rb.name AS rubrica
		FROM articles a LEFT JOIN rubriche rb ON rb.id = a.rubrica_id
		WHERE a.issue_id = ? ORDER BY a.seq ASC, a.id ASC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	iss.Articles = []IssueArticle{}
	for rows.Next() {
		var (
			it             IssueArticle
			abstract       sql.NullString
			authorsJSON    string
			categoriesJSON string
			rubrica        sql.NullString
		)
		if err := rows.Scan(&it.ID, &it.Title, &abstract, &authorsJSON, &categoriesJSON,
			&it.File, &it.ISO, &it.Seq, &it.HasBody, &rubrica); err != nil {
			return nil, err
		}
		it.Abstract = abstract.String
		it.Authors = decodeRefs(authorsJSON)
		it.Categories = decodeRefs(categoriesJSON)
		if rubrica.Valid {
			it.Rubrica = &rubrica.String
		}
		iss.Articles = append(iss.Articles, it)
	}
	return &iss, rows.Err()
}

// Volumes returns the yearly totals.
func (s *Store) Volumes(ctx context.Context) ([]Volume, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT i.year, count(DISTINCT i.id) AS issues, count(a.id) AS articles,
		       min(i.number) AS first_number, max(i.number) AS last_number,
		       (SELECT x.id FROM issues x WHERE x.year = i.year
		         ORDER BY x.number LIMIT 1) AS first_id
		FROM issues i LEFT JOIN articles a ON a.issue_id = i.id
		GROUP BY i.year ORDER BY i.year`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Volume{}
	for rows.Next() {
		var v Volume
		if err := rows.Scan(&v.Year, &v.Issues, &v.Articles, &v.FirstNumber, &v.LastNumber, &v.FirstID); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// IssuesByYear returns the issues of one year.
func (s *Store) IssuesByYear(ctx context.Context, year int) ([]IssueSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT i.id, i.number, i.year, i.month, i.cover, count(a.id) AS articles
		FROM issues i LEFT JOIN articles a ON a.issue_id = i.id
		WHERE i.year = ? GROUP BY i.id ORDER BY i.number`, year)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []IssueSummary{}
	for rows.Next() {
		var (
			v     IssueSummary
			cover sql.NullString
		)
		if err := rows.Scan(&v.ID, &v.Number, &v.Year, &v.Month, &cover, &v.Articles); err != nil {
			return nil, err
		}
		if cover.Valid {
			c := coverURL(cover.String)
			v.Cover = &c
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Authors returns the author list, merging duplicate records with the same name.
func (s *Store) Authors(ctx context.Context) ([]Author, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT min(id) AS id, name, min(sort) AS sort, sum(n) AS n
		FROM authors GROUP BY name HAVING sum(n) > 0 ORDER BY sort`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Author{}
	for rows.Next() {
		var a Author
		if err := rows.Scan(&a.ID, &a.Name, &a.Sort, &a.N); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// Categories returns the category list ordered by name.
func (s *Store) Categories(ctx context.Context) ([]Category, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, name, n FROM categories ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Category{}
	for rows.Next() {
		var c Category
		if err := rows.Scan(&c.ID, &c.Name, &c.N); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Rubriche returns the column list ordered by id.
func (s *Store) Rubriche(ctx context.Context) ([]Rubrica, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, name, n FROM rubriche ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Rubrica{}
	for rows.Next() {
		var r Rubrica
		if err := rows.Scan(&r.ID, &r.Name, &r.N); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// AuthorDetail returns one author and every article they signed.
func (s *Store) AuthorDetail(ctx context.Context, id int64) (*AuthorDetail, error) {
	var (
		ad   AuthorDetail
		name string
		n    int
	)
	err := s.db.QueryRowContext(ctx,
		"SELECT name, n FROM authors WHERE id = ?", id).Scan(&name, &n)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	rows, err := s.db.QueryContext(ctx,
		"SELECT id FROM authors WHERE name = ? ORDER BY id", name)
	if err != nil {
		return nil, err
	}
	var ids []int
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, v)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	var total sql.NullInt64
	if err := s.db.QueryRowContext(ctx,
		"SELECT sum(n) FROM authors WHERE id IN ("+placeholder(len(ids))+")",
		intArgs(ids)...).Scan(&total); err != nil {
		return nil, err
	}
	if total.Valid {
		n = int(total.Int64)
	}

	res, err := s.Search(ctx, SearchQuery{Authors: ids, Per: MaxPerPage, Sort: "newest"})
	if err != nil {
		return nil, err
	}
	ad = AuthorDetail{ID: id, Name: name, N: n, Articles: res.Results}
	return &ad, nil
}

// CategoryDetail returns one category and every article filed under it.
func (s *Store) CategoryDetail(ctx context.Context, id int64) (*CategoryDetail, error) {
	var cd CategoryDetail
	err := s.db.QueryRowContext(ctx,
		"SELECT id, name, n FROM categories WHERE id = ?", id).
		Scan(&cd.ID, &cd.Name, &cd.N)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	res, err := s.Search(ctx, SearchQuery{Cats: []int{int(id)}, Per: MaxPerPage, Sort: "newest"})
	if err != nil {
		return nil, err
	}
	cd.Articles = res.Results
	return &cd, nil
}

// Summary returns the archive totals shown on the home page.
func (s *Store) Summary(ctx context.Context, pdfAvailable bool) (Summary, error) {
	var sm Summary

	rows := []struct {
		query string
		dst   *int
	}{
		{"SELECT count(*) FROM articles", &sm.Articles},
		{"SELECT count(*) FROM issues", &sm.Issues},
		{"SELECT count(DISTINCT name) FROM authors WHERE n > 0", &sm.Authors},
		{"SELECT count(*) FROM categories", &sm.Categories},
		{"SELECT count(*) FROM articles WHERE body IS NOT NULL AND length(body) > 0", &sm.WithText},
	}
	for _, r := range rows {
		if err := s.db.QueryRowContext(ctx, r.query).Scan(r.dst); err != nil {
			return sm, fmt.Errorf("statistiche: %w", err)
		}
	}

	var first, last sql.NullInt64
	if err := s.db.QueryRowContext(ctx,
		"SELECT min(year), max(year) FROM issues").Scan(&first, &last); err != nil {
		return sm, err
	}
	sm.FirstYear, sm.LastYear = int(first.Int64), int(last.Int64)

	metaRows, err := s.db.QueryContext(ctx, "SELECT key, value FROM meta")
	if err != nil {
		return sm, err
	}
	defer metaRows.Close()
	sm.Meta = map[string]string{}
	for metaRows.Next() {
		var k, v string
		if err := metaRows.Scan(&k, &v); err != nil {
			return sm, err
		}
		sm.Meta[k] = v
	}
	if err := metaRows.Err(); err != nil {
		return sm, err
	}
	sm.PDFAvailable = pdfAvailable
	return sm, nil
}

func decodeRefs(raw string) []Ref {
	var refs []Ref
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &refs)
	}
	if refs == nil {
		refs = []Ref{}
	}
	return refs
}

func coverFor(issueID int64) string {
	return fmt.Sprintf("/covers/%03d.jpg", issueID-1)
}

func coverURL(name string) string {
	return "/covers/" + name
}

func tookMS(started time.Time) float64 {
	ms := float64(time.Since(started).Microseconds()) / 1000
	// round to one decimal place like the Python reference
	return float64(int64(ms*10+0.5)) / 10
}

// escapeHTML mirrors Python html.escape(quote=False).
func escapeHTML(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// renderMarked escapes text and turns the \x01/\x02 FTS5 markers into <mark>.
func renderMarked(text string) string {
	return strings.NewReplacer("\x01", "<mark>", "\x02", "</mark>").Replace(escapeHTML(text))
}

// paragraphsHTML wraps each blank-line separated paragraph in <p>.
func paragraphsHTML(text string) string {
	var b strings.Builder
	for _, p := range strings.Split(text, "\n\n") {
		if strings.TrimSpace(p) == "" {
			continue
		}
		b.WriteString("<p>")
		b.WriteString(renderMarked(p))
		b.WriteString("</p>")
	}
	return b.String()
}

// FileForArticle returns the archive file name of an article's PDF.
func (s *Store) FileForArticle(ctx context.Context, id int64) (string, int, bool, error) {
	var (
		name string
		iso  int
	)
	err := s.db.QueryRowContext(ctx,
		"SELECT file, iso FROM articles WHERE id = ?", id).Scan(&name, &iso)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, false, nil
	}
	if err != nil {
		return "", 0, false, err
	}
	return strings.TrimSpace(name), iso, true, nil
}
