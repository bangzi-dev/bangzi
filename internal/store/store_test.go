package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/model"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	handle, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { handle.Close() })
	return New(handle)
}

func TestMonitorRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	id, err := s.CreateMonitor(ctx, model.Monitor{
		Name:             "example",
		Kind:             model.KindHTTP,
		Target:           "https://example.com",
		Config:           json.RawMessage(`{"keyword":"ok"}`),
		IntervalSec:      60,
		TimeoutSec:       10,
		Retries:          3,
		RetryIntervalSec: 20,
		ChannelIDs:       []int64{1, 2},
		ProbeIDs:         []string{model.LocalProbeID},
		Tags:             []string{"prod"},
		Enabled:          true,
	})
	if err != nil {
		t.Fatalf("CreateMonitor: %v", err)
	}

	got, err := s.GetMonitor(ctx, id)
	if err != nil {
		t.Fatalf("GetMonitor: %v", err)
	}
	if got.Name != "example" || got.Kind != model.KindHTTP {
		t.Errorf("unexpected monitor: %+v", got)
	}
	if len(got.ChannelIDs) != 2 || got.ChannelIDs[1] != 2 {
		t.Errorf("channel ids round trip failed: %v", got.ChannelIDs)
	}
	if len(got.ProbeIDs) != 1 || got.ProbeIDs[0] != model.LocalProbeID {
		t.Errorf("probe ids round trip failed: %v", got.ProbeIDs)
	}
	if string(got.Config) != `{"keyword":"ok"}` {
		t.Errorf("config round trip failed: %s", got.Config)
	}
	if got.CreatedAt.IsZero() || got.UpdatedAt.IsZero() {
		t.Error("timestamps were not populated")
	}
}

func TestGetMonitorNotFound(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.GetMonitor(context.Background(), 4242); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestCheckResultsAndUptime(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	monitorID, err := s.CreateMonitor(ctx, model.Monitor{
		Name: "m", Kind: model.KindTCP, Target: "127.0.0.1:1",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateMonitor: %v", err)
	}

	base := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	latency := int64(42)
	for i := 0; i < 10; i++ {
		err := s.InsertCheckResult(ctx, model.CheckResult{
			MonitorID: monitorID,
			ProbeID:   model.LocalProbeID,
			At:        base.Add(time.Duration(i) * time.Minute),
			OK:        i%2 == 0,
			LatencyMs: &latency,
		})
		if err != nil {
			t.Fatalf("InsertCheckResult: %v", err)
		}
	}

	from := base.Add(-time.Minute)
	to := base.Add(time.Hour)

	point, err := s.UptimeSummaryForMonitor(ctx, monitorID, model.LocalProbeID, from, to)
	if err != nil {
		t.Fatalf("UptimeSummaryForMonitor: %v", err)
	}
	if point.Total != 10 || point.OK != 5 {
		t.Errorf("unexpected summary: %+v", point)
	}
	if point.Ratio() != 0.5 {
		t.Errorf("unexpected ratio: %v", point.Ratio())
	}

	buckets, err := s.LatencySeries(ctx, monitorID, model.LocalProbeID, from, to, 60)
	if err != nil {
		t.Fatalf("LatencySeries: %v", err)
	}
	if len(buckets) != 10 {
		t.Errorf("expected 10 one-minute buckets, got %d", len(buckets))
	}

	results, err := s.ListCheckResults(ctx, monitorID, model.LocalProbeID, from, to, 100)
	if err != nil {
		t.Fatalf("ListCheckResults: %v", err)
	}
	if len(results) != 10 {
		t.Errorf("expected 10 results, got %d", len(results))
	}
	if !results[0].At.After(results[len(results)-1].At) {
		t.Error("results are not ordered newest first")
	}
}

func TestIncidentLifecycle(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	monitorID, err := s.CreateMonitor(ctx, model.Monitor{
		Name: "m", Kind: model.KindHTTP, Target: "https://example.com",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateMonitor: %v", err)
	}

	if _, err := s.GetOpenIncident(ctx, monitorID, model.LocalProbeID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected no open incident, got %v", err)
	}

	id, err := s.CreateIncident(ctx, model.Incident{
		MonitorID: monitorID, ProbeID: model.LocalProbeID,
		ConsecutiveFailures: 3, LastError: "timeout",
	})
	if err != nil {
		t.Fatalf("CreateIncident: %v", err)
	}

	open, err := s.GetOpenIncident(ctx, monitorID, model.LocalProbeID)
	if err != nil {
		t.Fatalf("GetOpenIncident: %v", err)
	}
	if open.ConsecutiveFailures != 3 {
		t.Errorf("unexpected failure count: %d", open.ConsecutiveFailures)
	}

	if err := s.UpdateIncidentFailures(ctx, id, 5, "connection refused"); err != nil {
		t.Fatalf("UpdateIncidentFailures: %v", err)
	}
	if err := s.ResolveIncident(ctx, id, time.Now().UTC()); err != nil {
		t.Fatalf("ResolveIncident: %v", err)
	}

	if _, err := s.GetOpenIncident(ctx, monitorID, model.LocalProbeID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("incident should be resolved, got %v", err)
	}
}

func TestSettingsFallback(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	value, err := s.GetSetting(ctx, "missing", "fallback")
	if err != nil {
		t.Fatalf("GetSetting: %v", err)
	}
	if value != "fallback" {
		t.Errorf("expected fallback, got %q", value)
	}

	if err := s.SetSetting(ctx, "plugin_registry", "https://example.test"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	value, err = s.GetSetting(ctx, "plugin_registry", "fallback")
	if err != nil {
		t.Fatalf("GetSetting: %v", err)
	}
	if value != "https://example.test" {
		t.Errorf("unexpected value %q", value)
	}
}

func TestPluginNamespaceIsolation(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	if err := s.KVSet(ctx, "a", "key", "from-a"); err != nil {
		t.Fatalf("KVSet: %v", err)
	}
	if err := s.KVSet(ctx, "b", "key", "from-b"); err != nil {
		t.Fatalf("KVSet: %v", err)
	}

	a, err := s.KVGet(ctx, "a", "key")
	if err != nil {
		t.Fatalf("KVGet: %v", err)
	}
	if a != "from-a" {
		t.Errorf("namespace leaked: %q", a)
	}

	if _, err := s.KVGet(ctx, "a", "absent"); !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}

	if err := s.KVDeleteAll(ctx, "a"); err != nil {
		t.Fatalf("KVDeleteAll: %v", err)
	}
	if _, err := s.KVGet(ctx, "b", "key"); err != nil {
		t.Errorf("deleting one namespace must not affect another: %v", err)
	}
}

func TestRetentionPruning(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	monitorID, err := s.CreateMonitor(ctx, model.Monitor{
		Name: "m", Kind: model.KindHTTP, Target: "https://example.com",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateMonitor: %v", err)
	}

	old := time.Now().UTC().Add(-200 * 24 * time.Hour)
	if err := s.InsertCheckResult(ctx, model.CheckResult{MonitorID: monitorID, At: old, OK: true}); err != nil {
		t.Fatalf("InsertCheckResult: %v", err)
	}
	if err := s.InsertCheckResult(ctx, model.CheckResult{MonitorID: monitorID, At: time.Now().UTC(), OK: true}); err != nil {
		t.Fatalf("InsertCheckResult: %v", err)
	}

	removed, err := s.RollupAndPruneDay(ctx, old)
	if err != nil {
		t.Fatalf("RollupAndPruneDay: %v", err)
	}
	if removed != 1 {
		t.Errorf("expected 1 pruned row, got %d", removed)
	}
	remaining, err := s.CountCheckResults(ctx)
	if err != nil {
		t.Fatalf("CountCheckResults: %v", err)
	}
	if remaining != 1 {
		t.Errorf("a prune must only touch the day it was given, %d rows left", remaining)
	}
}

func TestRollupAndPruneDayRecordsTheDayItRemoves(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	monitorID, err := s.CreateMonitor(ctx, model.Monitor{
		Name: "m", Kind: model.KindHTTP, Target: "https://example.com",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateMonitor: %v", err)
	}
	day := time.Date(2025, 2, 3, 6, 0, 0, 0, time.UTC)
	for i, ok := range []bool{true, false, true} {
		if err := s.InsertCheckResult(ctx, model.CheckResult{MonitorID: monitorID, At: day.Add(time.Duration(i) * time.Minute), OK: ok}); err != nil {
			t.Fatalf("InsertCheckResult: %v", err)
		}
	}

	removed, err := s.RollupAndPruneDay(ctx, day.Add(9*time.Hour))
	if err != nil {
		t.Fatalf("RollupAndPruneDay: %v", err)
	}
	if removed != 3 {
		t.Fatalf("expected 3 rows pruned, got %d", removed)
	}

	days, err := s.CheckResultDaysBefore(ctx, day.AddDate(0, 0, 1))
	if err != nil {
		t.Fatalf("CheckResultDaysBefore: %v", err)
	}
	if len(days) != 0 {
		t.Errorf("the day should be pruned, %v still listed", days)
	}
	availability, err := s.AvailabilityForMonitor(ctx, monitorID, model.LocalProbeID, day, day.AddDate(0, 0, 1))
	if err != nil {
		t.Fatalf("AvailabilityForMonitor: %v", err)
	}
	if availability.Total != 3 || availability.OK != 2 {
		t.Errorf("availability = %+v, want the pruned day to stay counted", availability)
	}
}

func TestMonitorUnderMaintenanceScopesToLinkedMonitors(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	create := func(name string) int64 {
		t.Helper()
		id, err := s.CreateMonitor(ctx, model.Monitor{
			Name: name, Kind: model.KindHTTP, Target: "https://example.com",
			IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
			Enabled: true,
		})
		if err != nil {
			t.Fatalf("CreateMonitor(%s): %v", name, err)
		}
		return id
	}
	covered := create("covered")
	other := create("other")

	now := time.Now().UTC()
	if _, err := s.CreateMaintenance(ctx, model.Maintenance{
		Title: "Upgrade", Strategy: model.MaintenanceManual, Active: true, Timezone: "UTC",
		MonitorIDs: []int64{covered},
	}); err != nil {
		t.Fatalf("create maintenance: %v", err)
	}
	if _, err := s.CreateMaintenance(ctx, model.Maintenance{
		Title: "Last month", Strategy: model.MaintenanceSingle, Active: true, Timezone: "UTC",
		StartAt: now.AddDate(0, -1, 0), EndAt: now.AddDate(0, -1, 1),
		MonitorIDs: []int64{covered},
	}); err != nil {
		t.Fatalf("create maintenance: %v", err)
	}
	if _, err := s.CreateMaintenance(ctx, model.Maintenance{
		Title: "Paused", Strategy: model.MaintenanceManual, Active: false, Timezone: "UTC",
		MonitorIDs: []int64{other},
	}); err != nil {
		t.Fatalf("create maintenance: %v", err)
	}

	under, err := s.MonitorUnderMaintenance(ctx, covered, now)
	if err != nil {
		t.Fatalf("MonitorUnderMaintenance: %v", err)
	}
	if !under {
		t.Error("the running window linked to the monitor must cover it")
	}
	under, err = s.MonitorUnderMaintenance(ctx, other, now)
	if err != nil {
		t.Fatalf("MonitorUnderMaintenance: %v", err)
	}
	if under {
		t.Error("a paused window must not suppress, and a window of another monitor must not leak")
	}
}

func TestListMonitorsForIDsReturnsOnlyTheSelection(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	var ids []int64
	for _, name := range []string{"a", "b", "c"} {
		id, err := s.CreateMonitor(ctx, model.Monitor{
			Name: name, Kind: model.KindHTTP, Target: "https://example.com",
			IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
			Enabled: true,
		})
		if err != nil {
			t.Fatalf("CreateMonitor: %v", err)
		}
		ids = append(ids, id)
	}

	got, err := s.ListMonitorsForIDs(ctx, []int64{ids[0], ids[2]})
	if err != nil {
		t.Fatalf("ListMonitorsForIDs: %v", err)
	}
	if len(got) != 2 || got[0].ID != ids[0] || got[1].ID != ids[2] {
		t.Fatalf("unexpected selection %+v", got)
	}
	if got, err := s.ListMonitorsForIDs(ctx, nil); err != nil || got != nil {
		t.Fatalf("an empty selection must not query: %v %+v", err, got)
	}
}

func TestCheckResultPhasesRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	monitorID, err := s.CreateMonitor(ctx, model.Monitor{
		Name: "m", Kind: model.KindHTTP, Target: "https://example.com",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateMonitor: %v", err)
	}

	at := time.Now().UTC().Truncate(time.Second)
	dns, connect, handshake, transfer := int64(4), int64(11), int64(70), int64(1000)
	if err := s.InsertCheckResult(ctx, model.CheckResult{
		MonitorID: monitorID, ProbeID: model.LocalProbeID, At: at, OK: true,
		Phases: &model.CheckPhases{DNSMs: &dns, ConnectMs: &connect, TLSMs: &handshake, TransferMs: &transfer},
	}); err != nil {
		t.Fatalf("InsertCheckResult: %v", err)
	}
	if err := s.InsertCheckResult(ctx, model.CheckResult{
		MonitorID: monitorID, ProbeID: model.LocalProbeID, At: at.Add(time.Minute), OK: true,
	}); err != nil {
		t.Fatalf("InsertCheckResult without phases: %v", err)
	}

	results, err := s.ListCheckResults(ctx, monitorID, model.LocalProbeID, at.Add(-time.Minute), at.Add(time.Hour), 10)
	if err != nil {
		t.Fatalf("ListCheckResults: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	if results[0].Phases != nil {
		t.Errorf("a result without phases must stay without them: %+v", results[0].Phases)
	}
	phases := results[1].Phases
	if phases == nil || phases.DNSMs == nil || *phases.DNSMs != dns ||
		phases.ConnectMs == nil || *phases.ConnectMs != connect ||
		phases.TLSMs == nil || *phases.TLSMs != handshake ||
		phases.TransferMs == nil || *phases.TransferMs != transfer {
		t.Errorf("unexpected phases: %+v", phases)
	}
}

func TestAvailabilityWindowClipping(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	monitorID, err := s.CreateMonitor(ctx, model.Monitor{
		Name: "m", Kind: model.KindHTTP, Target: "https://example.com",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateMonitor: %v", err)
	}

	to := time.Now().UTC().Truncate(time.Second)
	from := to.Add(-time.Hour)
	for i := 0; i < 4; i++ {
		if err := s.InsertCheckResult(ctx, model.CheckResult{
			MonitorID: monitorID, ProbeID: model.LocalProbeID,
			At: from.Add(time.Duration(i) * 10 * time.Minute), OK: i != 1,
		}); err != nil {
			t.Fatalf("InsertCheckResult: %v", err)
		}
	}

	// One incident inside the window, one that started before it, one still open.
	open := func(startedAt time.Time, resolvedAt *time.Time) {
		t.Helper()
		id, err := s.CreateIncident(ctx, model.Incident{
			MonitorID: monitorID, ProbeID: model.LocalProbeID, StartedAt: startedAt,
		})
		if err != nil {
			t.Fatalf("CreateIncident: %v", err)
		}
		if resolvedAt != nil {
			if err := s.ResolveIncident(ctx, id, *resolvedAt); err != nil {
				t.Fatalf("ResolveIncident: %v", err)
			}
		}
	}
	resolvedInside := from.Add(12 * time.Minute)
	open(from.Add(10*time.Minute), &resolvedInside)
	resolvedEarlier := from.Add(5 * time.Minute)
	open(from.Add(-5*time.Minute), &resolvedEarlier)
	open(to.Add(-3*time.Minute), nil)

	point, err := s.AvailabilityForMonitor(ctx, monitorID, model.LocalProbeID, from, to)
	if err != nil {
		t.Fatalf("AvailabilityForMonitor: %v", err)
	}
	if point.Total != 4 || point.OK != 3 {
		t.Errorf("unexpected availability: %+v", point)
	}

	incidents, err := s.ListIncidentsInWindow(ctx, monitorID, model.LocalProbeID, from, to)
	if err != nil {
		t.Fatalf("ListIncidentsInWindow: %v", err)
	}
	if len(incidents) != 3 {
		t.Fatalf("expected 3 incidents overlapping the window, got %d", len(incidents))
	}

	stats := SummarizeIncidents(incidents, from, to)
	// 2 min inside + 5 min clipped from the earlier incident + 3 min still open.
	if stats.Count != 3 || stats.DowntimeSec != 600 {
		t.Errorf("unexpected stats: %+v", stats)
	}
	if stats.LongestSec == nil || *stats.LongestSec != 300 {
		t.Errorf("unexpected longest incident: %v", stats.LongestSec)
	}
	if stats.AvgSec == nil || *stats.AvgSec != 200 {
		t.Errorf("unexpected average incident: %v", stats.AvgSec)
	}

	if empty := SummarizeIncidents(nil, from, to); empty.Count != 0 || empty.LongestSec != nil || empty.AvgSec != nil {
		t.Errorf("an empty window must report no incident figures: %+v", empty)
	}
}

func TestMonitorStateUpSince(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	monitorID, err := s.CreateMonitor(ctx, model.Monitor{
		Name: "m", Kind: model.KindHTTP, Target: "https://example.com",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateMonitor: %v", err)
	}

	upSince := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	if err := s.UpsertMonitorState(ctx, model.MonitorState{
		MonitorID: monitorID, ProbeID: model.LocalProbeID, Status: model.StatusUp, UpSince: &upSince,
	}); err != nil {
		t.Fatalf("UpsertMonitorState: %v", err)
	}
	state, err := s.GetMonitorState(ctx, monitorID, model.LocalProbeID)
	if err != nil {
		t.Fatalf("GetMonitorState: %v", err)
	}
	if state.UpSince == nil || !state.UpSince.Equal(upSince) {
		t.Errorf("unexpected up since: %v", state.UpSince)
	}

	if err := s.UpsertMonitorState(ctx, model.MonitorState{
		MonitorID: monitorID, ProbeID: model.LocalProbeID, Status: model.StatusDown,
	}); err != nil {
		t.Fatalf("UpsertMonitorState: %v", err)
	}
	state, err = s.GetMonitorState(ctx, monitorID, model.LocalProbeID)
	if err != nil {
		t.Fatalf("GetMonitorState: %v", err)
	}
	if state.UpSince != nil {
		t.Errorf("a down monitor must not report an up-since: %v", state.UpSince)
	}
}

// The announcement of a standing condition is claimed once, per monitor and
// subject, and claimed again only when it gets worse or the subject changes.
func TestClaimMonitorNotice(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	id, err := s.CreateMonitor(ctx, model.Monitor{
		Name: "m", Kind: model.KindHTTP, Target: "https://example.com",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateMonitor: %v", err)
	}
	expires := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)

	claim := func(at time.Time, band int) bool {
		t.Helper()
		ok, err := s.ClaimMonitorNotice(ctx, id, model.WarningCert, at, band, now)
		if err != nil {
			t.Fatalf("ClaimMonitorNotice: %v", err)
		}
		return ok
	}

	if !claim(expires, 30) {
		t.Fatal("the first announcement must be claimed")
	}
	if claim(expires, 30) {
		t.Error("the same band must not be announced twice")
	}
	if !claim(expires, 14) {
		t.Error("crossing into a tighter band must be claimed")
	}
	if claim(expires, 30) {
		t.Error("a wider band must not re-arm the announcement")
	}
	if !claim(expires, 7) {
		t.Error("crossing into the next band must be claimed")
	}
	renewed := expires.AddDate(1, 0, 0)
	if !claim(renewed, 30) {
		t.Error("a renewed certificate must re-arm the announcement")
	}
}

// Delivery history is debugging material, so it is bounded and answers newest
// first without any payload.
func TestNotificationDeliveryHistory(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	channelID, err := s.CreateChannel(ctx, model.NotificationChannel{
		Name: "hook", Type: model.ChannelWebhook, Enabled: true,
		Config: json.RawMessage(`{"url":"https://example.com/hook"}`),
	})
	if err != nil {
		t.Fatalf("CreateChannel: %v", err)
	}
	now := time.Now().UTC()
	for i := 0; i < 3; i++ {
		if err := s.RecordNotificationDelivery(ctx, model.NotificationDelivery{
			ChannelID: channelID, MonitorID: 4, EventType: string(model.EventDown),
			At: now.Add(time.Duration(i) * time.Minute), Attempts: i + 1, OK: i == 2,
			Error: "provider said no",
		}); err != nil {
			t.Fatalf("RecordNotificationDelivery: %v", err)
		}
	}

	rows, err := s.ListNotificationDeliveries(ctx, channelID, 10)
	if err != nil {
		t.Fatalf("ListNotificationDeliveries: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(rows))
	}
	if !rows[0].OK || rows[0].Attempts != 3 {
		t.Errorf("the newest row should lead: %+v", rows[0])
	}
	if rows[0].MonitorName != "" {
		t.Errorf("a monitor that does not exist has no name, got %q", rows[0].MonitorName)
	}

	if err := s.TrimNotificationDeliveries(ctx, channelID, 2); err != nil {
		t.Fatalf("TrimNotificationDeliveries: %v", err)
	}
	rows, err = s.ListNotificationDeliveries(ctx, channelID, 10)
	if err != nil {
		t.Fatalf("ListNotificationDeliveries: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("the bound should keep 2 rows, got %d", len(rows))
	}
	if rows[0].Attempts != 3 || rows[1].Attempts != 2 {
		t.Errorf("the bound must drop the oldest rows, got %+v", rows)
	}

	removed, err := s.DeleteNotificationDeliveriesBefore(ctx, now.Add(90*time.Second))
	if err != nil {
		t.Fatalf("DeleteNotificationDeliveriesBefore: %v", err)
	}
	if removed != 1 {
		t.Errorf("expected the one row before the cutoff pruned, got %d", removed)
	}
}
