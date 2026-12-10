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

// dayPause is the gap between two pruning days. It is short enough that a long
// backlog still goes away in seconds and long enough for queued inserts.
const dayPause = 10 * time.Millisecond

// pruneRounds bounds how often the sweep re-lists the days it still has to
// prune, so a target that keeps writing results with old timestamps cannot keep
// the sweep running.
const pruneRounds = 3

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
	// The cutoff is a day boundary: a day is rolled up and pruned as a whole,
	// so the rollup can accumulate a day's checks without a later sweep seeing
	// a fragment of it again.
	cutoff := dayStart(time.Now().UTC().AddDate(0, 0, -cfg.RetentionDays))

	results, err := c.pruneResults(ctx, cutoff)
	if err != nil {
		return fmt.Errorf("prune check results: %w", err)
	}
	// Incident history is not tied to the result window: with no setting it is
	// kept forever, because a resolved incident is tiny and a year of status
	// page bars next to a quarter of incident history reads as a bug.
	var incidents int64
	if cfg.IncidentRetentionDays > 0 {
		incidentCutoff := dayStart(time.Now().UTC().AddDate(0, 0, -cfg.IncidentRetentionDays))
		incidents, err = c.store.DeleteIncidentsBefore(ctx, incidentCutoff)
		if err != nil {
			return fmt.Errorf("prune incidents: %w", err)
		}
	}
	deliveries, err := c.store.DeleteNotificationDeliveriesBefore(ctx, cutoff)
	if err != nil {
		return fmt.Errorf("prune notification deliveries: %w", err)
	}
	if results > 0 || incidents > 0 || deliveries > 0 {
		// The deleted pages still occupy the write-ahead log, which is what
		// makes the data directory shrink again after a first big sweep.
		if err := c.store.CheckpointWAL(ctx); err != nil {
			c.logger.Warn("checkpoint after retention sweep", "error", err)
		}
		c.logger.Info("retention sweep complete",
			"cutoff", cutoff.Format(time.RFC3339),
			"checkResults", results, "incidents", incidents, "deliveries", deliveries)
	}
	return nil
}

// pruneResults walks the days that still hold results past the cutoff and
// moves each into the daily history before deleting it. A day is one short
// transaction, and the pause between days lets inserts queued behind the
// single SQLite writer through.
//
// A round can leave a day behind: a probe that backfills a result for a day
// already visited inserts it after the round passed it. The loop re-lists the
// days, which is what keeps such a result from being pruned unrolled.
func (c *Cleaner) pruneResults(ctx context.Context, cutoff time.Time) (int64, error) {
	var total int64
	for round := 0; round < pruneRounds; round++ {
		days, err := c.store.CheckResultDaysBefore(ctx, cutoff)
		if err != nil {
			return total, err
		}
		if len(days) == 0 {
			return total, nil
		}
		for _, day := range days {
			removed, err := c.store.RollupAndPruneDay(ctx, day)
			if err != nil {
				return total, err
			}
			total += removed
			select {
			case <-ctx.Done():
				return total, ctx.Err()
			case <-time.After(dayPause):
			}
		}
	}
	return total, nil
}

// dayStart is the instant the UTC day of t begins.
func dayStart(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}
