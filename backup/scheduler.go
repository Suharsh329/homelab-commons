package backup

import (
	"context"
	"io"
	"log"
	"sort"
	"time"
)

// BackupFunc produces a backup. It returns the filename, a reader with the data, and any error.
type BackupFunc func(ctx context.Context) (filename string, data io.Reader, err error)

// Scheduler runs backups on a schedule with optional retention.
type Scheduler struct {
	provider Provider
	backupFn BackupFunc
	interval time.Duration
	keepN    int // 0 means keep all
}

// NewScheduler creates a backup scheduler.
func NewScheduler(provider Provider, backupFn BackupFunc, interval time.Duration, keepN int) *Scheduler {
	return &Scheduler{
		provider: provider,
		backupFn: backupFn,
		interval: interval,
		keepN:    keepN,
	}
}

// Run starts the scheduler loop. It blocks until ctx is cancelled.
func (s *Scheduler) Run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	// Run immediately on start
	s.runOnce(ctx)

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.runOnce(ctx)
		}
	}
}

func (s *Scheduler) runOnce(ctx context.Context) {
	filename, reader, err := s.backupFn(ctx)
	if err != nil {
		log.Printf("backup: backup function error: %v", err)
		return
	}

	if err := s.provider.Upload(ctx, filename, reader); err != nil {
		log.Printf("backup: upload error: %v", err)
		return
	}

	if s.keepN > 0 {
		s.enforceRetention(ctx)
	}
}

func (s *Scheduler) enforceRetention(ctx context.Context) {
	entries, err := s.provider.List(ctx, "")
	if err != nil {
		log.Printf("backup: list for retention: %v", err)
		return
	}

	if len(entries) <= s.keepN {
		return
	}

	// Sort by creation time, newest first
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].CreatedAt.After(entries[j].CreatedAt)
	})

	// Delete oldest entries beyond keepN
	for _, entry := range entries[s.keepN:] {
		if err := s.provider.Delete(ctx, entry.Filename); err != nil {
			log.Printf("backup: retention delete %s: %v", entry.Filename, err)
		}
	}
}
