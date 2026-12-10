package scheduler

import (
	"context"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/checker"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// multiProbeMonitor turns the harness monitor into one watched from several
// locations under a policy.
func multiProbeMonitor(t *testing.T, st *store.Store, m model.Monitor, policy string, probes ...string) model.Monitor {
	t.Helper()
	m.ProbeIDs = probes
	m.ProbePolicy = policy
	if err := st.UpdateMonitor(context.Background(), m); err != nil {
		t.Fatalf("UpdateMonitor: %v", err)
	}
	updated, err := st.GetMonitor(context.Background(), m.ID)
	if err != nil {
		t.Fatalf("GetMonitor: %v", err)
	}
	return updated
}

func eventsOfType(events []model.Event, kind model.EventType) []model.Event {
	var out []model.Event
	for _, event := range events {
		if event.Type == kind {
			out = append(out, event)
		}
	}
	return out
}

func downOutcome() model.CheckOutcome {
	return model.CheckOutcome{OK: false, LatencyMs: 5, Message: "connection refused"}
}

// One outage seen from three locations is one outage.
func TestAllPolicyAnnouncesOneOutage(t *testing.T) {
	ctx := context.Background()
	sched, st, sink, m := newHarness(t, []checker.Result{ok()}, 1)
	m = multiProbeMonitor(t, st, m, "all", "local", "probe-a", "probe-b")

	now := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	for _, probe := range m.ProbeIDs {
		if err := sched.ProcessResultAt(ctx, m, probe, downOutcome(), now); err != nil {
			t.Fatalf("ProcessResultAt(%s): %v", probe, err)
		}
	}

	down := eventsOfType(sink.snapshot(), model.EventDown)
	if len(down) != 1 {
		t.Fatalf("expected one alert for one outage, got %d", len(down))
	}
	if len(down[0].Probes) != 3 {
		t.Errorf("the alert should name all three locations, got %v", down[0].Probes)
	}
	if down[0].Check.Status != string(model.StatusDown) {
		t.Errorf("status = %q, want down", down[0].Check.Status)
	}

	// The recovery follows the same rule: one message, and no duplicate.
	if err := sched.ProcessResultAt(ctx, m, "probe-a", model.CheckOutcome{OK: true, LatencyMs: 4}, now.Add(time.Minute)); err != nil {
		t.Fatalf("ProcessResultAt: %v", err)
	}
	if err := sched.ProcessResultAt(ctx, m, "probe-a", model.CheckOutcome{OK: true, LatencyMs: 4}, now.Add(2*time.Minute)); err != nil {
		t.Fatalf("ProcessResultAt: %v", err)
	}
	recovered := eventsOfType(sink.snapshot(), model.EventRecovered)
	if len(recovered) != 1 {
		t.Fatalf("expected one recovery, got %d", len(recovered))
	}
	if len(recovered[0].Probes) != 3 {
		t.Errorf("the recovery should name where it was down, got %v", recovered[0].Probes)
	}
}

func TestQuorumPolicyNeedsEnoughLocations(t *testing.T) {
	ctx := context.Background()
	sched, st, sink, m := newHarness(t, []checker.Result{ok()}, 1)
	m = multiProbeMonitor(t, st, m, "quorum:2", "local", "probe-a", "probe-b")

	now := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	if err := sched.ProcessResultAt(ctx, m, "local", downOutcome(), now); err != nil {
		t.Fatalf("ProcessResultAt: %v", err)
	}
	if got := len(eventsOfType(sink.snapshot(), model.EventDown)); got != 0 {
		t.Fatalf("one failing location is not a quorum, got %d alerts", got)
	}

	if err := sched.ProcessResultAt(ctx, m, "probe-a", downOutcome(), now.Add(time.Minute)); err != nil {
		t.Fatalf("ProcessResultAt: %v", err)
	}
	down := eventsOfType(sink.snapshot(), model.EventDown)
	if len(down) != 1 {
		t.Fatalf("two of three is a quorum, got %d alerts", len(down))
	}
	if len(down[0].Probes) != 2 {
		t.Errorf("the alert should name the two failing locations, got %v", down[0].Probes)
	}
}

// The default must stay byte for byte what it was: every location speaks.
func TestAnyPolicyKeepsOneAlertPerProbe(t *testing.T) {
	ctx := context.Background()
	sched, st, sink, m := newHarness(t, []checker.Result{ok()}, 1)
	m = multiProbeMonitor(t, st, m, "", "local", "probe-a", "probe-b")

	now := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	for _, probe := range m.ProbeIDs {
		if err := sched.ProcessResultAt(ctx, m, probe, downOutcome(), now); err != nil {
			t.Fatalf("ProcessResultAt(%s): %v", probe, err)
		}
	}
	if got := len(eventsOfType(sink.snapshot(), model.EventDown)); got != 3 {
		t.Fatalf("the default policy keeps one alert per location, got %d", got)
	}
}

// With one location every policy says the same thing.
func TestSingleLocationIgnoresThePolicy(t *testing.T) {
	for _, policy := range []string{"any", "all", "quorum:2"} {
		ctx := context.Background()
		sched, st, sink, m := newHarness(t, []checker.Result{ok()}, 1)
		m = multiProbeMonitor(t, st, m, policy, model.LocalProbeID)

		if err := sched.ProcessResultAt(ctx, m, model.LocalProbeID, downOutcome(), time.Now().UTC()); err != nil {
			t.Fatalf("ProcessResultAt: %v", err)
		}
		if got := len(eventsOfType(sink.snapshot(), model.EventDown)); got != 1 {
			t.Errorf("policy %s with one location: got %d alerts, want 1", policy, got)
		}
	}
}

// A maintenance window silences the aggregate alert too.
func TestAggregateAlertRespectsMaintenance(t *testing.T) {
	ctx := context.Background()
	_, st, sink, m := newHarness(t, []checker.Result{ok()}, 1)
	m = multiProbeMonitor(t, st, m, "all", model.LocalProbeID, "probe-a")

	if _, err := st.CreateMaintenance(ctx, model.Maintenance{
		Title: "Upgrade", Strategy: model.MaintenanceManual, Active: true, Timezone: "UTC",
		MonitorIDs: []int64{m.ID},
	}); err != nil {
		t.Fatalf("create maintenance: %v", err)
	}
	sched := New(st, fakeRegistry{impl: &scriptedChecker{results: []checker.Result{ok()}}}, sink, nil, Options{Maintenance: st})

	now := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	for _, probe := range m.ProbeIDs {
		if err := sched.ProcessResultAt(ctx, m, probe, downOutcome(), now); err != nil {
			t.Fatalf("ProcessResultAt: %v", err)
		}
	}
	if got := len(sink.snapshot()); got != 0 {
		t.Fatalf("a maintenance window must suppress the aggregate alert, got %d events", got)
	}
}
