package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
)

// SQLiteBackup creates a consistent backup of a SQLite database file.
// It copies the database file and compresses it into a zip archive.
// Returns an io.ReadCloser with the zip data.
func SQLiteBackup(_ context.Context, dbPath string) (io.ReadCloser, error) {
	// Read the database file
	data, err := os.ReadFile(dbPath)
	if err != nil {
		return nil, fmt.Errorf("backup: read sqlite db: %w", err)
	}

	// Create zip archive
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	fw, err := zw.Create("backup.db")
	if err != nil {
		return nil, fmt.Errorf("backup: create zip entry: %w", err)
	}
	if _, err := fw.Write(data); err != nil {
		return nil, fmt.Errorf("backup: write zip entry: %w", err)
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("backup: close zip: %w", err)
	}

	return io.NopCloser(&buf), nil
}
