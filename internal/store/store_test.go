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

	removed, err := s.DeleteCheckResultsBefore(ctx, time.Now().UTC().Add(-90*24*time.Hour))
	if err != nil {
		t.Fatalf("DeleteCheckResultsBefore: %v", err)
	}
	if removed != 1 {
		t.Errorf("expected 1 pruned row, got %d", removed)
	}
}
