package sqlitekit_test

import (
	"database/sql"
	"embed"
	"path/filepath"
	"testing"

	"github.com/Suharsh329/homelab-commons/sqlitekit"
)

func TestOpen_CreatesDB(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	db, err := sqlitekit.Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	// Verify WAL mode
	var journalMode string
	if err := db.QueryRow("PRAGMA journal_mode").Scan(&journalMode); err != nil {
		t.Fatal(err)
	}
	if journalMode != "wal" {
		t.Errorf("journal_mode = %q, want wal", journalMode)
	}

	// Verify foreign keys are enabled
	var fk int
	if err := db.QueryRow("PRAGMA foreign_keys").Scan(&fk); err != nil {
		t.Fatal(err)
	}
	if fk != 1 {
		t.Errorf("foreign_keys = %d, want 1", fk)
	}
}

func TestOpen_ReadOnly(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	// Create the database first
	db, err := sqlitekit.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()

	// Open read-only
	roDB, err := sqlitekit.Open(dbPath, sqlitekit.WithReadOnly())
	if err != nil {
		t.Fatalf("Open read-only: %v", err)
	}
	defer roDB.Close()

	// Should not be able to write
	_, err = roDB.Exec("CREATE TABLE test (id INTEGER)")
	if err == nil {
		t.Fatal("expected error writing to read-only DB")
	}
}

//go:embed testdata/migrations/*.sql
var testMigrations embed.FS

func TestMigrate_AppliesMigrations(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	db, err := sqlitekit.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := sqlitekit.Migrate(db, testMigrations, "testdata/migrations"); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	// Verify the table was created
	var count int
	if err := db.QueryRow("SELECT count(*) FROM users").Scan(&count); err != nil {
		t.Fatalf("users table not created: %v", err)
	}

	// Verify migration was tracked
	var applied int
	if err := db.QueryRow("SELECT count(*) FROM _migrations").Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied != 2 {
		t.Errorf("applied migrations = %d, want 2", applied)
	}
}

func TestMigrate_Idempotent(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	db, err := sqlitekit.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// Run twice
	if err := sqlitekit.Migrate(db, testMigrations, "testdata/migrations"); err != nil {
		t.Fatal(err)
	}
	if err := sqlitekit.Migrate(db, testMigrations, "testdata/migrations"); err != nil {
		t.Fatal(err)
	}

	var applied int
	db.QueryRow("SELECT count(*) FROM _migrations").Scan(&applied)
	if applied != 2 {
		t.Errorf("applied migrations = %d, want 2 (idempotent)", applied)
	}
}

func TestFTS5_CreateAndSearch(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	db, err := sqlitekit.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// Create content table and FTS index
	mustExec(t, db, `CREATE TABLE notes (id INTEGER PRIMARY KEY, title TEXT, body TEXT)`)
	if err := sqlitekit.CreateFTS5(db, "notes_fts", "notes", []string{"title", "body"}); err != nil {
		t.Fatal(err)
	}

	// Insert content
	mustExec(t, db, `INSERT INTO notes (id, title, body) VALUES (1, 'Hello World', 'This is a test note about golang')`)
	mustExec(t, db, `INSERT INTO notes (id, title, body) VALUES (2, 'Recipes', 'Pasta with tomato sauce')`)

	// Sync content into FTS
	if err := sqlitekit.SyncFTS5(db, "notes_fts", "notes", []string{"title", "body"}); err != nil {
		t.Fatal(err)
	}

	// Search
	results, err := sqlitekit.SearchFTS5(db, "notes_fts", "golang", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1", len(results))
	}
	if results[0].RowID != 1 {
		t.Errorf("result rowid = %d, want 1", results[0].RowID)
	}
	if results[0].Snippet == "" {
		t.Error("snippet should not be empty")
	}
}

func mustExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}
