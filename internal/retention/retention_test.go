package retention

import (
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/settings"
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

func TestPruneResultsWalksEveryOldDay(t *testing.T) {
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
	days := []time.Time{
		time.Date(2025, 1, 1, 8, 0, 0, 0, time.UTC),
		time.Date(2025, 1, 2, 8, 0, 0, 0, time.UTC),
		time.Date(2025, 1, 3, 8, 0, 0, 0, time.UTC),
	}
	for _, day := range days {
		for i := 0; i < 2; i++ {
			if err := st.InsertCheckResult(ctx, model.CheckResult{MonitorID: monitorID, At: day.Add(time.Duration(i) * time.Minute), OK: true}); err != nil {
				t.Fatalf("InsertCheckResult: %v", err)
			}
		}
	}

	cleaner := New(st, slog.New(slog.DiscardHandler))
	cutoff := days[len(days)-1].AddDate(0, 0, 1)
	removed, err := cleaner.pruneResults(ctx, cutoff)
	if err != nil {
		t.Fatalf("pruneResults: %v", err)
	}
	if removed != 6 {
		t.Errorf("expected every row of every old day pruned, got %d", removed)
	}
	remaining, err := st.CountCheckResults(ctx)
	if err != nil {
		t.Fatalf("CountCheckResults: %v", err)
	}
	if remaining != 0 {
		t.Errorf("expected an empty table after the sweep, %d rows left", remaining)
	}
	availability, err := st.AvailabilityForMonitor(ctx, monitorID, model.LocalProbeID, days[0], cutoff)
	if err != nil {
		t.Fatalf("AvailabilityForMonitor: %v", err)
	}
	if availability.Total != 6 || availability.OK != 6 {
		t.Errorf("availability = %+v, want every pruned day still counted", availability)
	}
}

// Pruning must not take the long-term availability with it: what a page shows
// for a year cannot depend on how many days of raw results happen to be left.
func TestRunOnceKeepsTheHistoryItPrunes(t *testing.T) {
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
	old := time.Date(2025, 3, 4, 9, 30, 0, 0, time.UTC)
	for i, ok := range []bool{true, true, false} {
		if err := st.InsertCheckResult(ctx, model.CheckResult{MonitorID: monitorID, At: old.Add(time.Duration(i) * time.Minute), OK: ok}); err != nil {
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
	if remaining, err := st.CountCheckResults(ctx); err != nil || remaining != 1 {
		t.Fatalf("raw results: %d left (%v), want only the fresh one", remaining, err)
	}

	days, err := st.DailyUptime(ctx, monitorID, model.LocalProbeID, old.AddDate(0, 0, -1), time.Now().UTC())
	if err != nil {
		t.Fatalf("DailyUptime: %v", err)
	}
	var found bool
	for _, day := range days {
		if day.Start.Format("2006-01-02") != "2025-03-04" {
			continue
		}
		found = true
		if day.Total != 3 || day.OK != 2 {
			t.Errorf("rolled-up day = %+v, want 3 checks and 2 of them up", day)
		}
	}
	if !found {
		t.Fatalf("the pruned day is missing from the daily history: %+v", days)
	}

	availability, err := st.AvailabilityForMonitor(ctx, monitorID, model.LocalProbeID, old.AddDate(0, 0, -1), time.Now().UTC().Add(time.Minute))
	if err != nil {
		t.Fatalf("AvailabilityForMonitor: %v", err)
	}
	if availability.Total != 4 || availability.OK != 3 {
		t.Errorf("availability = %+v, want the pruned and the fresh checks together", availability)
	}

	first, err := st.FirstCheckResultAt(ctx, monitorID, model.LocalProbeID)
	if err != nil {
		t.Fatalf("FirstCheckResultAt: %v", err)
	}
	if first.Format("2006-01-02") != "2025-03-04" {
		t.Errorf("first result = %s, want the rolled-up day", first)
	}
}

// A result that arrives late for a day already rolled up is added, not
// substituted, so the day keeps the checks it was already credited with.
func TestRollupAccumulatesAcrossSweeps(t *testing.T) {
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
	day := time.Date(2025, 5, 1, 12, 0, 0, 0, time.UTC)
	cutoff := day.AddDate(0, 0, 1)

	if err := st.InsertCheckResult(ctx, model.CheckResult{MonitorID: monitorID, At: day, OK: true}); err != nil {
		t.Fatalf("InsertCheckResult: %v", err)
	}
	if _, err := st.RollupAndPruneDay(ctx, day); err != nil {
		t.Fatalf("RollupAndPruneDay: %v", err)
	}

	// A probe that was offline backfills a result for that same day, which the
	// next sweep has to roll in rather than drop.
	if err := st.InsertCheckResult(ctx, model.CheckResult{MonitorID: monitorID, At: day.Add(time.Hour), OK: false}); err != nil {
		t.Fatalf("InsertCheckResult: %v", err)
	}
	cleaner := New(st, slog.New(slog.DiscardHandler))
	if _, err := cleaner.pruneResults(ctx, cutoff); err != nil {
		t.Fatalf("pruneResults: %v", err)
	}

	availability, err := st.AvailabilityForMonitor(ctx, monitorID, model.LocalProbeID, day, cutoff)
	if err != nil {
		t.Fatalf("AvailabilityForMonitor: %v", err)
	}
	if availability.Total != 2 || availability.OK != 1 {
		t.Errorf("availability = %+v, want the late check added to the day", availability)
	}
}

// Delivery history is debugging material with a time bound, not an archive.
func TestRunOncePrunesOldDeliveries(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)

	channelID, err := st.CreateChannel(ctx, model.NotificationChannel{
		Name: "hook", Type: model.ChannelWebhook, Enabled: true,
		Config: json.RawMessage(`{"url":"https://example.com/hook"}`),
	})
	if err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}
	old := time.Now().UTC().AddDate(0, 0, -200)
	if err := st.RecordNotificationDelivery(ctx, model.NotificationDelivery{
		ChannelID: channelID, MonitorID: 1, EventType: string(model.EventDown),
		At: old, Attempts: 1, OK: false, Error: "old",
	}); err != nil {
		t.Fatalf("RecordNotificationDelivery: %v", err)
	}
	if err := st.RecordNotificationDelivery(ctx, model.NotificationDelivery{
		ChannelID: channelID, MonitorID: 1, EventType: string(model.EventDown),
		At: time.Now().UTC(), Attempts: 1, OK: true,
	}); err != nil {
		t.Fatalf("RecordNotificationDelivery: %v", err)
	}

	cleaner := New(st, slog.New(slog.DiscardHandler))
	if err := cleaner.RunOnce(ctx); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}

	rows, err := st.ListNotificationDeliveries(ctx, channelID, 10)
	if err != nil {
		t.Fatalf("ListNotificationDeliveries: %v", err)
	}
	if len(rows) != 1 || !rows[0].OK {
		t.Errorf("only the fresh delivery should survive, got %+v", rows)
	}
}

// A status page can show a year of bars; its incident history must not empty out
// at the result-retention horizon.
func TestResolvedIncidentsOutliveTheResultWindow(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)
	monitorID := createRetentionMonitor(t, st)

	old := time.Now().UTC().AddDate(0, 0, -200)
	id, err := st.CreateIncident(ctx, model.Incident{
		MonitorID: monitorID, ProbeID: model.LocalProbeID, StartedAt: old,
	})
	if err != nil {
		t.Fatalf("CreateIncident: %v", err)
	}
	resolved := old.Add(time.Hour)
	if err := st.ResolveIncident(ctx, id, resolved); err != nil {
		t.Fatalf("ResolveIncident: %v", err)
	}

	cleaner := New(st, slog.New(slog.DiscardHandler))
	if err := cleaner.RunOnce(ctx); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}

	incidents, err := st.ListIncidentsForMonitors(ctx, []int64{monitorID}, old.AddDate(0, 0, -1), time.Now().UTC(), 10)
	if err != nil {
		t.Fatalf("ListIncidentsForMonitors: %v", err)
	}
	if len(incidents) != 1 {
		t.Fatalf("the incident should have survived the sweep, got %d", len(incidents))
	}
}

func TestIncidentRetentionPrunesOnlyWhenConfigured(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)
	monitorID := createRetentionMonitor(t, st)

	cfg, err := settings.Load(ctx, st)
	if err != nil {
		t.Fatalf("load settings: %v", err)
	}
	cfg.IncidentRetentionDays = 30
	if err := cfg.Save(ctx, st); err != nil {
		t.Fatalf("save settings: %v", err)
	}

	old := time.Now().UTC().AddDate(0, 0, -200)
	resolvedID, err := st.CreateIncident(ctx, model.Incident{MonitorID: monitorID, ProbeID: model.LocalProbeID, StartedAt: old})
	if err != nil {
		t.Fatalf("CreateIncident: %v", err)
	}
	if err := st.ResolveIncident(ctx, resolvedID, old.Add(time.Hour)); err != nil {
		t.Fatalf("ResolveIncident: %v", err)
	}
	// Open since long ago: a region that has been down for a year is still down.
	openID, err := st.CreateIncident(ctx, model.Incident{MonitorID: monitorID, ProbeID: model.LocalProbeID, StartedAt: old})
	if err != nil {
		t.Fatalf("CreateIncident: %v", err)
	}

	cleaner := New(st, slog.New(slog.DiscardHandler))
	if err := cleaner.RunOnce(ctx); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}

	incidents, err := st.ListIncidentsForMonitors(ctx, []int64{monitorID}, old.AddDate(0, 0, -1), time.Now().UTC(), 10)
	if err != nil {
		t.Fatalf("ListIncidentsForMonitors: %v", err)
	}
	var ids []int64
	for _, incident := range incidents {
		ids = append(ids, incident.ID)
	}
	if len(ids) != 1 || ids[0] != openID {
		t.Errorf("only the open incident should remain, got %v (open was %d)", ids, openID)
	}
}

func createRetentionMonitor(t *testing.T, st *store.Store) int64 {
	t.Helper()
	id, err := st.CreateMonitor(context.Background(), model.Monitor{
		Name: "m", Kind: model.KindHTTP, Target: "https://example.com",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateMonitor: %v", err)
	}
	return id
}
