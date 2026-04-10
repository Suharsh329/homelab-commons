package backup

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Local implements Provider using the local filesystem.
type Local struct {
	dir string
}

// NewLocal creates a local filesystem backup provider writing to dir.
func NewLocal(dir string) *Local {
	return &Local{dir: dir}
}

func (l *Local) Upload(_ context.Context, filename string, reader io.Reader) error {
	path := filepath.Join(l.dir, filepath.Clean(filename))
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("backup: local upload: %w", err)
	}
	defer f.Close()
	if _, err := io.Copy(f, reader); err != nil {
		return fmt.Errorf("backup: local upload copy: %w", err)
	}
	return nil
}

func (l *Local) Download(_ context.Context, filename string) (io.ReadCloser, error) {
	path := filepath.Join(l.dir, filepath.Clean(filename))
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("backup: local download: %w", err)
	}
	return f, nil
}

func (l *Local) List(_ context.Context, prefix string) ([]Entry, error) {
	entries, err := os.ReadDir(l.dir)
	if err != nil {
		return nil, fmt.Errorf("backup: local list: %w", err)
	}

	var result []Entry
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if prefix != "" && !strings.HasPrefix(e.Name(), prefix) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		result = append(result, Entry{
			Filename:  e.Name(),
			Size:      info.Size(),
			CreatedAt: info.ModTime(),
		})
	}
	return result, nil
}

func (l *Local) Delete(_ context.Context, filename string) error {
	path := filepath.Join(l.dir, filepath.Clean(filename))
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("backup: local delete: %w", err)
	}
	return nil
}
