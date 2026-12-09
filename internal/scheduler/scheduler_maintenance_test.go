package scheduler

import (
	"context"
	"testing"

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
