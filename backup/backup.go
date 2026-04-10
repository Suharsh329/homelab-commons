// Package backup provides a pluggable backup provider interface and implementations.
package backup

import (
	"context"
	"io"
	"time"
)

// Provider is the interface all backup providers implement.
type Provider interface {
	Upload(ctx context.Context, filename string, reader io.Reader) error
	Download(ctx context.Context, filename string) (io.ReadCloser, error)
	List(ctx context.Context, prefix string) ([]Entry, error)
	Delete(ctx context.Context, filename string) error
}

// Entry represents a single backup file.
type Entry struct {
	Filename  string
	Size      int64
	CreatedAt time.Time
}
