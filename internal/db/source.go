package db

import (
	"context"
	"database/sql"
	"errors"
)

// Source is the raw article used by the LLM enrichment pipeline. It is not
// exposed by the JSON API: the cleaned version is generated separately.
type Source struct {
	ID       int64
	Title    string
	Abstract string
	Body     string
	Year     int
	Number   int
	Month    string
	Authors  string
	IssueID  int64
}

// Source loads the raw text and metadata of one article.
func (s *Store) Source(ctx context.Context, id int64) (*Source, error) {
	var (
		src      Source
		abstract sql.NullString
		body     sql.NullString
		authors  sql.NullString
	)
	err := s.db.QueryRowContext(ctx, `
		SELECT id, title, abstract, body, year, number, month, authors_text, issue_id
		FROM articles WHERE id = ?`, id).Scan(
		&src.ID, &src.Title, &abstract, &body, &src.Year, &src.Number,
		&src.Month, &authors, &src.IssueID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	src.Abstract = abstract.String
	src.Body = body.String
	src.Authors = authors.String
	return &src, nil
}
