package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/probe"
	"github.com/bangzi-dev/bangzi/internal/store"
)

func newProbeTestService(t *testing.T) (*ProbeService, *store.Store) {
	t.Helper()
	handle, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { handle.Close() })
	st := store.New(handle)
	return NewProbeService(st), st
}

func mustCreateMonitor(t *testing.T, st *store.Store, name string, probeIDs ...string) int64 {
	t.Helper()
	id, err := st.CreateMonitor(context.Background(), model.Monitor{
		Name: name, Kind: model.KindHTTP, Target: "https://example.com",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		ProbeIDs: probeIDs, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create monitor %s: %v", name, err)
	}
	return id
}

// The summary a list render shows must agree with what the probe actually
// reported: assigned counts follow the monitors' probe lists (a stale state
// from a detached probe does not count), and the 24h window aggregates only
// this probe's checks.
func TestProbeSummaryAggregatesAssignedMonitorsAndWindow(t *testing.T) {
	ctx := context.Background()
	service, st := newProbeTestService(t)

	created, _ := mustRegister(t, service, "Shanghai", "sh-1")
	probeID := created.ID

	upID := mustCreateMonitor(t, st, "up-one", probeID)
	downID := mustCreateMonitor(t, st, "down-one", probeID)
	uncheckedID := mustCreateMonitor(t, st, "unchecked", probeID)
	otherID := mustCreateMonitor(t, st, "other", model.LocalProbeID)

	now := time.Now().UTC()
	latency := int64(100)
	for _, state := range []model.MonitorState{
		{MonitorID: upID, ProbeID: probeID, Status: model.StatusUp, LastCheckAt: &now, LastLatencyMs: &latency},
		{MonitorID: downID, ProbeID: probeID, Status: model.StatusDown, LastCheckAt: &now, LastMessage: "boom"},
		{MonitorID: otherID, ProbeID: probeID, Status: model.StatusDown, LastCheckAt: &now},
	} {
		if err := st.UpsertMonitorState(ctx, state); err != nil {
			t.Fatalf("seed state: %v", err)
		}
	}
	// 3 checks in the window (2 ok, avg 200ms) and 1 older than the window.
	for _, result := range []model.CheckResult{
		{MonitorID: upID, ProbeID: probeID, At: now, OK: true, LatencyMs: &latency},
		{MonitorID: upID, ProbeID: probeID, At: now, OK: true, LatencyMs: &latency},
		{MonitorID: downID, ProbeID: probeID, At: now, OK: false, LatencyMs: &latency},
		{MonitorID: downID, ProbeID: probeID, At: now.Add(-48 * time.Hour), OK: false, LatencyMs: &latency},
	} {
		result.LatencyMs = int64p(200)
		if err := st.InsertCheckResult(ctx, result); err != nil {
			t.Fatalf("seed result: %v", err)
		}
	}

	summaries, err := service.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(summaries) != 1 {
		t.Fatalf("summaries = %d, want 1", len(summaries))
	}
	got := summaries[0]
	if got.AssignedMonitors != 3 || got.UpMonitors != 1 || got.DownMonitors != 1 {
		t.Errorf("assigned/up/down = %d/%d/%d, want 3/1/1 (detached state must not count)", got.AssignedMonitors, got.UpMonitors, got.DownMonitors)
	}
	if got.Checks24h != 3 || got.OK24h != 2 {
		t.Errorf("checks24h/ok24h = %d/%d, want 3/2 (outside-window check excluded)", got.Checks24h, got.OK24h)
	}
	if got.SuccessRate24h == nil || *got.SuccessRate24h != 2.0/3.0 {
		t.Errorf("successRate24h = %v, want 2/3", got.SuccessRate24h)
	}
	if got.AvgLatencyMs24h == nil || *got.AvgLatencyMs24h != 200 {
		t.Errorf("avgLatencyMs24h = %v, want 200", got.AvgLatencyMs24h)
	}
	if got.LastResultAt == nil || !got.LastResultAt.Equal(now) {
		t.Errorf("lastResultAt = %v, want %v", got.LastResultAt, now)
	}

	detail, err := service.Detail(ctx, probeID)
	if err != nil {
		t.Fatalf("Detail: %v", err)
	}
	if len(detail.Monitors) != 3 {
		t.Fatalf("detail monitors = %+v, want the 3 assigned", detail.Monitors)
	}
	byID := map[int64]model.ProbeMonitor{}
	for _, entry := range detail.Monitors {
		byID[entry.MonitorID] = entry
	}
	if byID[upID].Status != model.StatusUp || byID[downID].Status != model.StatusDown {
		t.Errorf("detail states = %+v", detail.Monitors)
	}
	if unchecked := byID[uncheckedID]; unchecked.Status != model.StatusPending || unchecked.LastCheckAt != nil {
		t.Errorf("unchecked monitor = %+v, want pending with no last check", unchecked)
	}
	if _, ok := byID[otherID]; ok {
		t.Error("detail must not list a monitor that does not name this probe")
	}
}

func TestProbeSummaryWithoutHistoryLeavesRatesUnset(t *testing.T) {
	ctx := context.Background()
	service, _ := newProbeTestService(t)

	created, _ := mustRegister(t, service, "Fresh", "fresh-1")
	summaries, err := service.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(summaries) != 1 || summaries[0].ID != created.ID {
		t.Fatalf("summaries = %+v", summaries)
	}
	got := summaries[0]
	if got.SuccessRate24h != nil || got.AvgLatencyMs24h != nil || got.LastResultAt != nil {
		t.Errorf("fresh probe rates = rate:%v avg:%v last:%v, want all unset, not fabricated", got.SuccessRate24h, got.AvgLatencyMs24h, got.LastResultAt)
	}
	if got.Checks24h != 0 || got.AssignedMonitors != 0 {
		t.Errorf("fresh probe counts = %+v, want zeros", got)
	}
}

// A partial edit must leave every field it does not name untouched — above
// all enabled, so renaming a probe from an older client cannot disable it —
// and must not touch the token hash, or a rename would strand the deployment.
func TestProbeUpdateIsPartialAndKeepsToken(t *testing.T) {
	ctx := context.Background()
	service, st := newProbeTestService(t)

	created, token := mustRegister(t, service, "Old name", "old-loc")

	renamed := "New name"
	updated, err := service.Update(ctx, created.ID, &renamed, nil, nil)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Name != "New name" || updated.Location != "old-loc" || !updated.Enabled {
		t.Errorf("after rename = %+v, want only the name changed", updated)
	}
	if _, err := st.GetProbeByTokenHash(ctx, probe.HashToken(token)); err != nil {
		t.Fatalf("token must still resolve after edit: %v", err)
	}

	disabled := false
	updated, err = service.Update(ctx, created.ID, nil, nil, &disabled)
	if err != nil {
		t.Fatalf("Update disable: %v", err)
	}
	if updated.Enabled || updated.Name != "New name" {
		t.Errorf("after disable = %+v, want disabled with name kept", updated)
	}

	if _, err := service.Update(ctx, "probe-missing", &renamed, nil, nil); err == nil {
		t.Fatal("updating a missing probe must fail")
	}
	if _, err := service.Detail(ctx, "probe-missing"); err == nil {
		t.Fatal("detail of a missing probe must fail")
	}
}

func mustRegister(t *testing.T, service *ProbeService, name, location string) (model.Probe, string) {
	t.Helper()
	created, token, err := service.Register(context.Background(), name, location)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	return created, token
}

func int64p(v int64) *int64 { return &v }
