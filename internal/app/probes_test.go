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
	return NewProbeService(st, "srv-2"), st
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
	// The down monitor's open incident started two hours ago; detail must
	// surface that as the outage's start.
	downSince := now.Add(-2 * time.Hour)
	if _, err := st.CreateIncident(ctx, model.Incident{
		MonitorID: downID, ProbeID: probeID, StartedAt: downSince, ConsecutiveFailures: 3, LastError: "boom",
	}); err != nil {
		t.Fatalf("seed incident: %v", err)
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

	summaries, err := service.List(ctx, "24h")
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
	if got.Checks != 3 || got.OK != 2 {
		t.Errorf("checks/ok = %d/%d, want 3/2 (outside-window check excluded)", got.Checks, got.OK)
	}
	if got.SuccessRate == nil || *got.SuccessRate != 2.0/3.0 {
		t.Errorf("successRate = %v, want 2/3", got.SuccessRate)
	}
	if got.AvgLatencyMs == nil || *got.AvgLatencyMs != 200 {
		t.Errorf("avgLatencyMs = %v, want 200", got.AvgLatencyMs)
	}
	if got.LastResultAt == nil || !got.LastResultAt.Equal(now) {
		t.Errorf("lastResultAt = %v, want %v", got.LastResultAt, now)
	}
	if got.Window != "24h" {
		t.Errorf("window = %q, want 24h echo", got.Window)
	}
	if got.Outdated {
		t.Error("a probe that has not reported a version yet must not read as outdated")
	}

	detail, err := service.Detail(ctx, probeID, "24h")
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
	if byID[downID].DownSince == nil || !byID[downID].DownSince.Equal(downSince) {
		t.Errorf("down monitor downSince = %v, want %v", byID[downID].DownSince, downSince)
	}
	if byID[upID].DownSince != nil {
		t.Errorf("up monitor downSince = %v, want unset", byID[upID].DownSince)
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
	summaries, err := service.List(ctx, "24h")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(summaries) != 1 || summaries[0].ID != created.ID {
		t.Fatalf("summaries = %+v", summaries)
	}
	got := summaries[0]
	if got.SuccessRate != nil || got.AvgLatencyMs != nil || got.LastResultAt != nil {
		t.Errorf("fresh probe rates = rate:%v avg:%v last:%v, want all unset, not fabricated", got.SuccessRate, got.AvgLatencyMs, got.LastResultAt)
	}
	if got.Checks != 0 || got.AssignedMonitors != 0 {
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
	if _, err := service.Detail(ctx, "probe-missing", "24h"); err == nil {
		t.Fatal("detail of a missing probe must fail")
	}
}

// A 30d window must keep counting checks that retention already rolled
// into daily_uptime, while 24h must not suddenly include them. The rollup
// deletes the raw day it folds in, so raw+rolledup must agree, not double.
func TestProbeSummaryWindowIncludesRolledUpDays(t *testing.T) {
	ctx := context.Background()
	service, st := newProbeTestService(t)

	created, _ := mustRegister(t, service, "Windowed", "win-1")
	monitorID := mustCreateMonitor(t, st, "hist", created.ID)

	now := time.Now().UTC()
	oldDay := now.AddDate(0, 0, -10)
	for _, result := range []model.CheckResult{
		{MonitorID: monitorID, ProbeID: created.ID, At: oldDay, OK: true, LatencyMs: int64p(300)},
		{MonitorID: monitorID, ProbeID: created.ID, At: oldDay, OK: false, LatencyMs: int64p(300)},
		{MonitorID: monitorID, ProbeID: created.ID, At: now, OK: true, LatencyMs: int64p(100)},
	} {
		if err := st.InsertCheckResult(ctx, result); err != nil {
			t.Fatalf("seed result: %v", err)
		}
	}
	if _, err := st.RollupAndPruneDay(ctx, oldDay); err != nil {
		t.Fatalf("roll up old day: %v", err)
	}

	thirty, err := service.List(ctx, "30d")
	if err != nil {
		t.Fatalf("List 30d: %v", err)
	}
	if len(thirty) != 1 || thirty[0].Window != "30d" {
		t.Fatalf("30d summaries = %+v", thirty)
	}
	if got := thirty[0]; got.Checks != 3 || got.OK != 2 {
		t.Errorf("30d checks/ok = %d/%d, want 3/2 including the rolled-up day once", got.Checks, got.OK)
	} else if got.AvgLatencyMs == nil || *got.AvgLatencyMs != 700.0/3 {
		t.Errorf("30d avgLatency = %v, want 700/3 across raw and rolled segments", got.AvgLatencyMs)
	}

	day, err := service.List(ctx, "24h")
	if err != nil {
		t.Fatalf("List 24h: %v", err)
	}
	if got := day[0]; got.Checks != 1 || got.OK != 1 {
		t.Errorf("24h checks/ok = %d/%d, want 1/1 (rolled day outside the window)", got.Checks, got.OK)
	}

	if _, err := service.List(ctx, "90d"); err == nil {
		t.Fatal("an unknown window must be rejected")
	}
}

func TestProbeTrendZeroFillsBuckets(t *testing.T) {
	ctx := context.Background()
	service, st := newProbeTestService(t)

	created, _ := mustRegister(t, service, "Trendy", "tr-1")
	monitorID := mustCreateMonitor(t, st, "waves", created.ID)

	now := time.Now().UTC()
	for _, result := range []model.CheckResult{
		{MonitorID: monitorID, ProbeID: created.ID, At: now.Add(-2 * time.Hour), OK: true, LatencyMs: int64p(50)},
		{MonitorID: monitorID, ProbeID: created.ID, At: now.Add(-2 * time.Hour), OK: false, LatencyMs: int64p(50)},
		{MonitorID: monitorID, ProbeID: created.ID, At: now.AddDate(0, 0, -3), OK: true, LatencyMs: int64p(80)},
	} {
		if err := st.InsertCheckResult(ctx, result); err != nil {
			t.Fatalf("seed result: %v", err)
		}
	}

	hourly, err := service.Trend(ctx, created.ID, "24h")
	if err != nil {
		t.Fatalf("Trend 24h: %v", err)
	}
	if hourly.Bucket != "hour" || len(hourly.Points) < 24 || len(hourly.Points) > 25 {
		t.Fatalf("24h trend = bucket %q with %d points, want hour buckets covering a day", hourly.Bucket, len(hourly.Points))
	}
	total, ok := 0, 0
	for _, point := range hourly.Points {
		total += point.Total
		ok += point.OK
	}
	if total != 2 || ok != 1 {
		t.Errorf("24h trend totals = %d/%d, want 2/1 (the 3-day-old check is outside)", total, ok)
	}

	daily, err := service.Trend(ctx, created.ID, "7d")
	if err != nil {
		t.Fatalf("Trend 7d: %v", err)
	}
	if daily.Bucket != "day" || len(daily.Points) < 7 || len(daily.Points) > 8 {
		t.Fatalf("7d trend = bucket %q with %d points, want day buckets covering the window", daily.Bucket, len(daily.Points))
	}
	total, ok = 0, 0
	for _, point := range daily.Points {
		total += point.Total
		ok += point.OK
	}
	if total != 3 || ok != 2 {
		t.Errorf("7d trend totals = %d/%d, want 3/2", total, ok)
	}

	if _, err := service.Trend(ctx, "probe-missing", "24h"); err == nil {
		t.Fatal("trend of a missing probe must fail")
	}
}

// Outdated compares the version a probe reported at handshake with the
// running server's. Both sides known and different means outdated; unknown
// on either side must not flag.
func TestProbeOutdatedComparesReportedVersion(t *testing.T) {
	ctx := context.Background()
	service, st := newProbeTestService(t) // server version "srv-2"

	current, _ := mustRegister(t, service, "Current", "cur-1")
	stale, _ := mustRegister(t, service, "Stale", "stale-1")
	now := time.Now().UTC()
	if err := st.UpdateProbeHeartbeat(ctx, current.ID, "srv-2", 2, now); err != nil {
		t.Fatalf("heartbeat current: %v", err)
	}
	if err := st.UpdateProbeHeartbeat(ctx, stale.ID, "srv-1", 2, now); err != nil {
		t.Fatalf("heartbeat stale: %v", err)
	}

	summaries, err := service.List(ctx, "24h")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	byID := map[string]model.ProbeSummary{}
	for _, summary := range summaries {
		byID[summary.ID] = summary
	}
	if byID[current.ID].Outdated {
		t.Error("probe reporting the server version must not read as outdated")
	}
	if !byID[stale.ID].Outdated {
		t.Error("probe reporting an older version must read as outdated")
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
