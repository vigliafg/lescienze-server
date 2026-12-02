// Package db gives read-only access to the archive SQLite database.
//
// The database is shipped with the content pack and never written by the
// application, so it is opened in read-only mode. FTS5 is provided by the
// pure-Go driver (modernc.org/sqlite), which keeps cross-compilation simple.
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"time"

	_ "modernc.org/sqlite"
)

// ErrMissing is returned when the database file does not exist.
var ErrMissing = errors.New("database non trovato")

// Store is a read-only handle to the archive database.
type Store struct {
	db   *sql.DB
	path string
}

// Stats are the archive totals shown by the UI.
type Stats struct {
	Articles   int `json:"articles"`
	Issues     int `json:"issues"`
	Authors    int `json:"authors"`
	Categories int `json:"categories"`
	Rubriche   int `json:"rubriche"`
	WithText   int `json:"with_text"`
	PDFs       int `json:"pdfs"`
}

// Open opens the SQLite database at path in read-only mode.
func Open(path string) (*Store, error) {
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrMissing, path)
		}
		return nil, err
	}
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		return nil, fmt.Errorf("apertura database: %w", err)
	}
	// A single connection is enough for a read-only archive and avoids
	// duplicated page caches on small machines such as the Raspberry Pi.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("database non leggibile: %w", err)
	}
	return &Store{db: db, path: path}, nil
}

// dsn builds a read-only SQLite URI. The path is percent-encoded so that
// spaces and non-ASCII characters (common on family drives) work everywhere.
func dsn(path string) string {
	u := &url.URL{Scheme: "file", Path: path}
	q := u.Query()
	q.Set("mode", "ro")
	q.Set("_pragma", "query_only(1)")
	q.Set("_pragma", "busy_timeout(5000)")
	u.RawQuery = q.Encode()
	return u.String()
}

// Close releases the database handle.
func (s *Store) Close() error { return s.db.Close() }

// DB exposes the underlying handle for queries.
func (s *Store) DB() *sql.DB { return s.db }

// Path returns the database file path.
func (s *Store) Path() string { return s.path }

// Stats reads the archive totals.
func (s *Store) Stats(ctx context.Context) (Stats, error) {
	var st Stats
	rows := []struct {
		query string
		dst   *int
	}{
		{"SELECT count(*) FROM articles", &st.Articles},
		{"SELECT count(*) FROM issues", &st.Issues},
		{"SELECT count(*) FROM authors", &st.Authors},
		{"SELECT count(*) FROM categories", &st.Categories},
		{"SELECT count(*) FROM rubriche", &st.Rubriche},
		{"SELECT count(*) FROM articles WHERE length(body) > 0", &st.WithText},
		{"SELECT count(*) FROM articles WHERE file <> ''", &st.PDFs},
	}
	for _, r := range rows {
		if err := s.db.QueryRowContext(ctx, r.query).Scan(r.dst); err != nil {
			return st, fmt.Errorf("statistiche: %w", err)
		}
	}
	return st, nil
}

// Ping verifies that the database answers a trivial query.
func (s *Store) Ping(ctx context.Context) error {
	var one int
	return s.db.QueryRowContext(ctx, "SELECT 1").Scan(&one)
}
