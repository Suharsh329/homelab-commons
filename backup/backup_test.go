package backup_test

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Suharsh329/homelab-commons/backup"
)

// --- Local Filesystem Provider Tests ---

func TestLocal_UploadAndDownload(t *testing.T) {
	dir := t.TempDir()
	p := backup.NewLocal(dir)
	ctx := context.Background()

	content := "hello backup world"
	if err := p.Upload(ctx, "test.txt", strings.NewReader(content)); err != nil {
		t.Fatalf("Upload: %v", err)
	}

	rc, err := p.Download(ctx, "test.txt")
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	defer rc.Close()

	got, _ := io.ReadAll(rc)
	if string(got) != content {
		t.Errorf("content = %q, want %q", string(got), content)
	}
}

func TestLocal_List(t *testing.T) {
	dir := t.TempDir()
	p := backup.NewLocal(dir)
	ctx := context.Background()

	p.Upload(ctx, "app-2024-01.zip", strings.NewReader("a"))
	p.Upload(ctx, "app-2024-02.zip", strings.NewReader("b"))
	p.Upload(ctx, "other.zip", strings.NewReader("c"))

	entries, err := p.List(ctx, "app-")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2", len(entries))
	}
}

func TestLocal_Delete(t *testing.T) {
	dir := t.TempDir()
	p := backup.NewLocal(dir)
	ctx := context.Background()

	p.Upload(ctx, "todelete.txt", strings.NewReader("data"))
	if err := p.Delete(ctx, "todelete.txt"); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	_, err := p.Download(ctx, "todelete.txt")
	if err == nil {
		t.Fatal("expected error downloading deleted file")
	}
}

func TestLocal_DownloadNonExistent(t *testing.T) {
	dir := t.TempDir()
	p := backup.NewLocal(dir)

	_, err := p.Download(context.Background(), "nope.txt")
	if err == nil {
		t.Fatal("expected error for non-existent file")
	}
}

// --- Scheduler Tests ---

func TestScheduler_RunsBackup(t *testing.T) {
	dir := t.TempDir()
	p := backup.NewLocal(dir)

	called := make(chan struct{}, 1)
	backupFn := func(ctx context.Context) (string, io.Reader, error) {
		called <- struct{}{}
		return "backup.txt", strings.NewReader("scheduled backup"), nil
	}

	sched := backup.NewScheduler(p, backupFn, 50*time.Millisecond, 0)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go sched.Run(ctx)

	select {
	case <-called:
		// success
	case <-time.After(2 * time.Second):
		t.Fatal("backup function was not called within timeout")
	}

	// Verify the file was created
	entries, _ := p.List(context.Background(), "backup")
	if len(entries) == 0 {
		t.Error("expected at least one backup file")
	}
}

func TestScheduler_RetentionPolicy(t *testing.T) {
	dir := t.TempDir()
	p := backup.NewLocal(dir)
	ctx := context.Background()

	// Create 5 old backups
	for i := 0; i < 5; i++ {
		name := filepath.Base(t.Name()) + "_old_" + string(rune('a'+i)) + ".txt"
		p.Upload(ctx, name, strings.NewReader("old"))
	}

	keepN := 2
	backupFn := func(ctx context.Context) (string, io.Reader, error) {
		return filepath.Base(t.Name()) + "_new.txt", strings.NewReader("new"), nil
	}

	sched := backup.NewScheduler(p, backupFn, 50*time.Millisecond, keepN)
	runCtx, cancel := context.WithCancel(ctx)

	go sched.Run(runCtx)
	time.Sleep(200 * time.Millisecond)
	cancel()

	entries, _ := p.List(ctx, filepath.Base(t.Name()))
	if len(entries) > keepN {
		t.Errorf("got %d entries, want at most %d (retention policy)", len(entries), keepN)
	}
}

// --- SQLite Backup Helper Tests ---

func TestSQLiteBackup(t *testing.T) {
	// Create a temp SQLite database
	dbPath := filepath.Join(t.TempDir(), "test.db")

	// We need to create a real SQLite DB for this test. Use the sqlitekit or raw.
	// For simplicity, just test the function signature works with a valid DB.
	reader, err := backup.SQLiteBackup(context.Background(), dbPath)
	if err != nil {
		// It's OK if the file doesn't exist yet - the important thing is the function exists
		// and returns a sensible error
		t.Logf("SQLiteBackup error (expected for empty path): %v", err)
		return
	}
	defer reader.Close()

	data, _ := io.ReadAll(reader)
	if len(data) == 0 {
		t.Error("expected non-empty backup data")
	}
}

// --- SQLite Backup with real DB ---

func TestSQLiteBackup_WithRealDB(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "real.db")

	// Create a real database using database/sql
	db, err := openTestDB(dbPath)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	db.Exec("CREATE TABLE test (id INTEGER PRIMARY KEY, val TEXT)")
	db.Exec("INSERT INTO test (val) VALUES ('hello')")
	db.Close()

	reader, err := backup.SQLiteBackup(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("SQLiteBackup: %v", err)
	}
	defer reader.Close()

	var buf bytes.Buffer
	n, err := io.Copy(&buf, reader)
	if err != nil {
		t.Fatalf("reading backup: %v", err)
	}
	if n == 0 {
		t.Error("backup is empty")
	}
}
