package sqlitekit

import (
	"database/sql"
	"fmt"
	"strings"
)

// FTS5Result holds a single full-text search result.
type FTS5Result struct {
	RowID   int64
	Snippet string
	Rank    float64
}

// CreateFTS5 creates an FTS5 virtual table for the given content table and columns.
func CreateFTS5(db *sql.DB, ftsTable, contentTable string, columns []string) error {
	cols := strings.Join(columns, ", ")
	query := fmt.Sprintf(
		`CREATE VIRTUAL TABLE IF NOT EXISTS %s USING fts5(%s, content=%s, content_rowid=id)`,
		ftsTable, cols, contentTable,
	)
	if _, err := db.Exec(query); err != nil {
		return fmt.Errorf("sqlitekit: create FTS5 %s: %w", ftsTable, err)
	}
	return nil
}

// SyncFTS5 rebuilds the FTS5 index from the content table.
func SyncFTS5(db *sql.DB, ftsTable, contentTable string, columns []string) error {
	// Use FTS5 rebuild command to re-read content from the content table
	query := fmt.Sprintf(`INSERT INTO %s(%s) VALUES('rebuild')`, ftsTable, ftsTable)
	if _, err := db.Exec(query); err != nil {
		return fmt.Errorf("sqlitekit: rebuild FTS5 %s: %w", ftsTable, err)
	}
	return nil
}

// SearchFTS5 queries the FTS5 table and returns results with snippets.
func SearchFTS5(db *sql.DB, ftsTable, query string, limit int) ([]FTS5Result, error) {
	q := fmt.Sprintf(
		`SELECT rowid, snippet(%s, -1, '<b>', '</b>', '...', 32), rank FROM %s WHERE %s MATCH ? ORDER BY rank LIMIT ?`,
		ftsTable, ftsTable, ftsTable,
	)
	rows, err := db.Query(q, query, limit)
	if err != nil {
		return nil, fmt.Errorf("sqlitekit: search FTS5 %s: %w", ftsTable, err)
	}
	defer rows.Close()

	var results []FTS5Result
	for rows.Next() {
		var r FTS5Result
		if err := rows.Scan(&r.RowID, &r.Snippet, &r.Rank); err != nil {
			return nil, err
		}
		results = append(results, r)
	}
	return results, rows.Err()
}
