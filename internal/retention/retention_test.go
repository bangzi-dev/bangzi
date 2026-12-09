package retention

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/store"
)

func newTestStore(t *testing.T) *store.Store {
	t.Helper()
	handle, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { handle.Close() })
	return store.New(handle)
}

func TestRunOncePrunesOnlyResultsPastTheWindow(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)

	monitorID, err := st.CreateMonitor(ctx, model.Monitor{
		Name: "m", Kind: model.KindHTTP, Target: "https://example.com",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateMonitor: %v", err)
	}
	old := time.Now().UTC().AddDate(0, 0, -200)
	for i := 0; i < 3; i++ {
		if err := st.InsertCheckResult(ctx, model.CheckResult{MonitorID: monitorID, At: old, OK: true}); err != nil {
			t.Fatalf("InsertCheckResult: %v", err)
		}
	}
	if err := st.InsertCheckResult(ctx, model.CheckResult{MonitorID: monitorID, At: time.Now().UTC(), OK: true}); err != nil {
		t.Fatalf("InsertCheckResult: %v", err)
	}

	cleaner := New(st, slog.New(slog.DiscardHandler))
	if err := cleaner.RunOnce(ctx); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}

	remaining, err := st.CountCheckResults(ctx)
	if err != nil {
		t.Fatalf("CountCheckResults: %v", err)
	}
	if remaining != 1 {
		t.Errorf("expected the sweep to keep only the fresh result, %d rows left", remaining)
	}
}

func TestPruneResultsStopsAtTheEndOfTheBacklog(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)

	monitorID, err := st.CreateMonitor(ctx, model.Monitor{
		Name: "m", Kind: model.KindHTTP, Target: "https://example.com",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateMonitor: %v", err)
	}
	old := time.Now().UTC().AddDate(0, 0, -200)
	// One row over a batch boundary, so the loop runs a second, partial batch.
	total := store.CheckResultDeleteBatch + 1
	for i := 0; i < total; i++ {
		if err := st.InsertCheckResult(ctx, model.CheckResult{MonitorID: monitorID, At: old, OK: true}); err != nil {
			t.Fatalf("InsertCheckResult: %v", err)
		}
	}

	cleaner := New(st, slog.New(slog.DiscardHandler))
	removed, err := cleaner.pruneResults(ctx, time.Now().UTC().AddDate(0, 0, -90))
	if err != nil {
		t.Fatalf("pruneResults: %v", err)
	}
	if removed != int64(total) {
		t.Errorf("expected %d rows pruned, got %d", total, removed)
	}
	remaining, err := st.CountCheckResults(ctx)
	if err != nil {
		t.Fatalf("CountCheckResults: %v", err)
	}
	if remaining != 0 {
		t.Errorf("expected an empty table after the sweep, %d rows left", remaining)
	}
}
