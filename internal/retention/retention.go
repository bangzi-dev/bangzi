// Package retention prunes check results and resolved incidents once they age
// past the configured window.
package retention

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/bangzi-dev/bangzi/internal/settings"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// batchPause is the gap between two pruning batches. It is short enough that a
// large backlog still goes away in seconds and long enough for queued inserts.
const batchPause = 10 * time.Millisecond

// Cleaner deletes rows older than the configured retention period.
type Cleaner struct {
	store  *store.Store
	logger *slog.Logger
	// interval is how often the sweep runs.
	interval time.Duration
}

// New builds a Cleaner that sweeps once a day.
func New(st *store.Store, logger *slog.Logger) *Cleaner {
	if logger == nil {
		logger = slog.Default()
	}
	return &Cleaner{store: st, logger: logger, interval: 24 * time.Hour}
}

// Start runs the sweep on a ticker until ctx is cancelled.
func (c *Cleaner) Start(ctx context.Context) {
	ticker := time.NewTicker(c.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := c.RunOnce(ctx); err != nil {
				c.logger.Error("retention sweep failed", "error", err)
			}
		}
	}
}

// RunOnce performs one sweep and reports what it removed.
func (c *Cleaner) RunOnce(ctx context.Context) error {
	cfg, err := settings.Load(ctx, c.store)
	if err != nil {
		return fmt.Errorf("load settings: %w", err)
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -cfg.RetentionDays)

	results, err := c.pruneResults(ctx, cutoff)
	if err != nil {
		return fmt.Errorf("prune check results: %w", err)
	}
	incidents, err := c.store.DeleteIncidentsBefore(ctx, cutoff)
	if err != nil {
		return fmt.Errorf("prune incidents: %w", err)
	}
	if results > 0 || incidents > 0 {
		// The deleted pages still occupy the write-ahead log, which is what
		// makes the data directory shrink again after a first big sweep.
		if err := c.store.CheckpointWAL(ctx); err != nil {
			c.logger.Warn("checkpoint after retention sweep", "error", err)
		}
		c.logger.Info("retention sweep complete",
			"cutoff", cutoff.Format(time.RFC3339),
			"checkResults", results, "incidents", incidents)
	}
	return nil
}

// pruneResults removes old results in batches, pausing between them so that
// inserts queued behind the single SQLite writer get through.
func (c *Cleaner) pruneResults(ctx context.Context, cutoff time.Time) (int64, error) {
	var total int64
	for {
		removed, err := c.store.DeleteCheckResultsBatch(ctx, cutoff, store.CheckResultDeleteBatch)
		if err != nil {
			return total, err
		}
		total += removed
		if removed < store.CheckResultDeleteBatch {
			return total, nil
		}
		select {
		case <-ctx.Done():
			return total, ctx.Err()
		case <-time.After(batchPause):
		}
	}
}
