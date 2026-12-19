package sqlitekit_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Suharsh329/homelab-commons/sqlitekit"
)

// Every pooled connection must carry the pragmas, not only the first one.
func TestOpen_PragmasOnEveryConnection(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	db, err := sqlitekit.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()

	ro, err := sqlitekit.Open(dbPath, sqlitekit.WithReadOnly())
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()

	ctx := context.Background()
	for i := 0; i < 3; i++ {
		conn, err := ro.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		var fk, busy int
		if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil {
			t.Fatal(err)
		}
		if err := conn.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busy); err != nil {
			t.Fatal(err)
		}
		if fk != 1 || busy != 5000 {
			t.Errorf("conn %d: foreign_keys=%d busy_timeout=%d, want 1 and 5000", i, fk, busy)
		}
	}
}
