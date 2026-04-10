// Package sqlitekit provides SQLite connection helpers, migration runner, and FTS5 utilities.
// Built on modernc.org/sqlite (CGo-free).
package sqlitekit

import (
	"database/sql"
	"fmt"
	"net/url"

	_ "modernc.org/sqlite"
)

// Option configures the database connection.
type Option func(*openOptions)

type openOptions struct {
	readOnly bool
}

// WithReadOnly opens the database in read-only mode.
func WithReadOnly() Option {
	return func(o *openOptions) {
		o.readOnly = true
	}
}

// Open opens a SQLite database with WAL mode, foreign keys enabled,
// and sensible defaults for single-user self-hosted apps.
func Open(path string, opts ...Option) (*sql.DB, error) {
	var o openOptions
	for _, opt := range opts {
		opt(&o)
	}

	params := url.Values{}
	params.Set("_pragma", "journal_mode(wal)")
	params.Set("_pragma", "foreign_keys(1)")
	params.Set("_pragma", "busy_timeout(5000)")

	mode := "rwc"
	if o.readOnly {
		mode = "ro"
	}
	params.Set("mode", mode)

	dsn := fmt.Sprintf("file:%s?%s", path, params.Encode())
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("sqlitekit: open: %w", err)
	}

	// Apply pragmas that can't be set via DSN reliably
	pragmas := []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA foreign_keys=ON",
		"PRAGMA busy_timeout=5000",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			db.Close()
			return nil, fmt.Errorf("sqlitekit: %s: %w", p, err)
		}
	}

	if !o.readOnly {
		db.SetMaxOpenConns(1) // single writer
	}

	return db, nil
}
