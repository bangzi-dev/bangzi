package scheduler

import (
	"context"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/checker"
	"github.com/bangzi-dev/bangzi/internal/model"
)

// A failure inside a planned window is expected, so it must still be recorded
// — the state machine is unchanged — but nobody is told about it.
func TestMaintenanceSuppressesNotifications(t *testing.T) {
	ctx := context.Background()
	_, st, sink, monitor := newHarness(t, []checker.Result{bad()}, 1)

	if _, err := st.CreateMaintenance(ctx, model.Maintenance{
		Title: "Upgrade", Strategy: model.MaintenanceManual, Active: true, Timezone: "UTC",
		MonitorIDs: []int64{monitor.ID},
	}); err != nil {
		t.Fatalf("create maintenance: %v", err)
	}

	sched := New(st, fakeRegistry{impl: &scriptedChecker{results: []checker.Result{bad()}}}, sink, nil, Options{Maintenance: st})
	for i := 0; i < 2; i++ {
		if err := sched.TriggerNow(ctx, monitor.ID); err != nil {
			t.Fatalf("TriggerNow: %v", err)
		}
	}

	if got := len(sink.snapshot()); got != 0 {
		t.Fatalf("a maintenance window must suppress notifications, got %d events", got)
	}
	state, err := st.GetMonitorState(ctx, monitor.ID, model.LocalProbeID)
	if err != nil {
		t.Fatalf("GetMonitorState: %v", err)
	}
	if state.Status != model.StatusDown {
		t.Errorf("the failure must still be recorded, state = %+v", state)
	}

	windows, err := st.ListMaintenances(ctx)
	if err != nil || len(windows) != 1 {
		t.Fatalf("list maintenances: %v %+v", err, windows)
	}
	windows[0].Active = false
	if _, err := st.UpdateMaintenance(ctx, windows[0]); err != nil {
		t.Fatalf("update maintenance: %v", err)
	}

	recovering := New(st, fakeRegistry{impl: &scriptedChecker{results: []checker.Result{ok()}}}, sink, nil, Options{Maintenance: st})
	if err := recovering.TriggerNow(ctx, monitor.ID); err != nil {
		t.Fatalf("TriggerNow after the window: %v", err)
	}
	if got := len(sink.snapshot()); got != 1 {
		t.Fatalf("a recovery outside a window must notify, got %d events", got)
	}
}

// A window silences the announcement, so it must not also spend the band: after
// the window the operator still has to hear about the certificate.
func TestWarningBandSurvivesAMaintenanceWindow(t *testing.T) {
	ctx := context.Background()
	_, st, sink, monitor := newHarness(t, []checker.Result{ok()}, 1)

	window, err := st.CreateMaintenance(ctx, model.Maintenance{
		Title: "Upgrade", Strategy: model.MaintenanceManual, Active: true, Timezone: "UTC",
		MonitorIDs: []int64{monitor.ID},
	})
	if err != nil {
		t.Fatalf("create maintenance: %v", err)
	}

	expires := time.Now().UTC().AddDate(0, 0, 28)
	outcome := model.CheckOutcome{
		OK: true, LatencyMs: 5,
		Warning: "http: TLS certificate expires in 28 day(s)", WarningKind: model.WarningCert,
		WarningExpiresAt: &expires, WarningBand: 30, CertNotAfter: &expires,
	}
	sched := New(st, fakeRegistry{impl: &scriptedChecker{results: []checker.Result{ok()}}}, sink, nil, Options{Maintenance: st})
	if err := sched.ProcessResultAt(ctx, monitor, model.LocalProbeID, outcome, time.Now().UTC()); err != nil {
		t.Fatalf("ProcessResultAt: %v", err)
	}
	if got := len(sink.snapshot()); got != 0 {
		t.Fatalf("a maintenance window must suppress the warning, got %d events", got)
	}

	window.Active = false
	if _, err := st.UpdateMaintenance(ctx, window); err != nil {
		t.Fatalf("update maintenance: %v", err)
	}
	if err := sched.ProcessResultAt(ctx, monitor, model.LocalProbeID, outcome, time.Now().UTC().Add(time.Minute)); err != nil {
		t.Fatalf("ProcessResultAt: %v", err)
	}
	if got := len(sink.snapshot()); got != 1 {
		t.Fatalf("the band must still be announced after the window, got %d events", got)
	}
}
