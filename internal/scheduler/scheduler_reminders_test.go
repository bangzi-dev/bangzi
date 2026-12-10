package scheduler

import (
	"context"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/checker"
	"github.com/bangzi-dev/bangzi/internal/model"
)

// remindWith turns reminders on for the harness monitor.
func remindWith(t *testing.T, _ *Scheduler, st interface {
	GetMonitor(context.Context, int64) (model.Monitor, error)
	UpdateMonitor(context.Context, model.Monitor) error
}, id int64, minutes int) {
	t.Helper()
	m, err := st.GetMonitor(context.Background(), id)
	if err != nil {
		t.Fatalf("GetMonitor: %v", err)
	}
	m.RemindAfterMin = minutes
	if err := st.UpdateMonitor(context.Background(), m); err != nil {
		t.Fatalf("UpdateMonitor: %v", err)
	}
}

func stillDownEvents(events []model.Event) []model.Event {
	var out []model.Event
	for _, event := range events {
		if event.Type == model.EventStillDown {
			out = append(out, event)
		}
	}
	return out
}

// An outage announced once at 02:00 is a message nobody may see.
func TestStillDownRemindersFollowTheMonitorSchedule(t *testing.T) {
	ctx := context.Background()
	sched, st, sink, m := newHarness(t, []checker.Result{bad()}, 1)
	remindWith(t, sched, st, m.ID, 30)

	now := time.Date(2026, 1, 2, 2, 0, 0, 0, time.UTC)
	sched.now = func() time.Time { return now }
	check := func() {
		t.Helper()
		if err := sched.TriggerNow(ctx, m.ID); err != nil {
			t.Fatalf("TriggerNow: %v", err)
		}
	}

	check() // opens the incident and announces it once
	if got := len(stillDownEvents(sink.snapshot())); got != 0 {
		t.Fatalf("the first check must not remind, got %d", got)
	}

	now = now.Add(29 * time.Minute)
	check()
	if got := len(stillDownEvents(sink.snapshot())); got != 0 {
		t.Fatalf("a reminder before the interval must not fire, got %d", got)
	}

	now = now.Add(time.Minute)
	check()
	reminders := stillDownEvents(sink.snapshot())
	if len(reminders) != 1 {
		t.Fatalf("expected one reminder at 30 minutes, got %d", len(reminders))
	}
	if reminders[0].Incident == nil || reminders[0].Incident.DurationSeconds < 1800 {
		t.Errorf("the reminder should say how long it has been down: %+v", reminders[0].Incident)
	}
	if reminders[0].Check.Status != string(model.StatusDown) {
		t.Errorf("status = %q, want down", reminders[0].Check.Status)
	}

	now = now.Add(29 * time.Minute)
	check()
	if got := len(stillDownEvents(sink.snapshot())); got != 1 {
		t.Fatalf("a reminder before the next interval must not fire, got %d", got)
	}
	now = now.Add(time.Minute)
	check()
	if got := len(stillDownEvents(sink.snapshot())); got != 2 {
		t.Fatalf("expected the second reminder at 60 minutes, got %d", got)
	}

	// The cap keeps a week-long outage from becoming chatter.
	for i := 0; i < 10; i++ {
		now = now.Add(30 * time.Minute)
		check()
	}
	if got := len(stillDownEvents(sink.snapshot())); got != maxStillDownReminders {
		t.Fatalf("expected the cap of %d reminders, got %d", maxStillDownReminders, got)
	}
}

func TestStillDownRemindersResetWithTheIncident(t *testing.T) {
	ctx := context.Background()
	sched, st, sink, m := newHarness(t, []checker.Result{bad(), ok()}, 1)
	remindWith(t, sched, st, m.ID, 10)

	now := time.Date(2026, 1, 2, 2, 0, 0, 0, time.UTC)
	sched.now = func() time.Time { return now }
	if err := sched.TriggerNow(ctx, m.ID); err != nil {
		t.Fatalf("TriggerNow: %v", err)
	}
	now = now.Add(10 * time.Minute)
	// The harness script runs out and keeps returning bad(), so the recovery has
	// to be driven through a second scheduler over the same store.
	recovering := New(st, fakeRegistry{impl: &scriptedChecker{results: []checker.Result{ok()}}}, sink, nil, Options{})
	recovering.now = func() time.Time { return now }
	if err := recovering.TriggerNow(ctx, m.ID); err != nil {
		t.Fatalf("TriggerNow: %v", err)
	}
	before := len(stillDownEvents(sink.snapshot()))

	// A second outage starts a fresh schedule.
	failing := New(st, fakeRegistry{impl: &scriptedChecker{results: []checker.Result{bad()}}}, sink, nil, Options{})
	failing.now = func() time.Time { return now.Add(time.Minute) }
	if err := failing.TriggerNow(ctx, m.ID); err != nil {
		t.Fatalf("TriggerNow: %v", err)
	}
	if got := len(stillDownEvents(sink.snapshot())); got != before {
		t.Fatalf("a new incident must not inherit reminders, got %d then %d", before, got)
	}
	open, err := st.GetOpenIncident(ctx, m.ID, model.LocalProbeID)
	if err != nil {
		t.Fatalf("GetOpenIncident: %v", err)
	}
	if open.RemindersSent != 0 {
		t.Errorf("the new incident should start with no reminders, got %d", open.RemindersSent)
	}
}

func TestStillDownRemindersAreOffByDefault(t *testing.T) {
	ctx := context.Background()
	sched, st, sink, m := newHarness(t, []checker.Result{bad()}, 1)

	now := time.Date(2026, 1, 2, 2, 0, 0, 0, time.UTC)
	sched.now = func() time.Time { return now }
	for i := 0; i < 3; i++ {
		if err := sched.TriggerNow(ctx, m.ID); err != nil {
			t.Fatalf("TriggerNow: %v", err)
		}
		now = now.Add(6 * time.Hour)
	}
	if got := len(stillDownEvents(sink.snapshot())); got != 0 {
		t.Fatalf("no setting means no reminders, got %d", got)
	}
	open, err := st.GetOpenIncident(ctx, m.ID, model.LocalProbeID)
	if err != nil {
		t.Fatalf("GetOpenIncident: %v", err)
	}
	if open.RemindersSent != 0 {
		t.Errorf("nothing should have been spent, got %d", open.RemindersSent)
	}
}

// A planned window silences the reminder, exactly as it silences the alert.
func TestStillDownRemindersAreSuppressedByMaintenance(t *testing.T) {
	ctx := context.Background()
	_, st, sink, m := newHarness(t, []checker.Result{bad()}, 1)
	remindWith(t, nil, st, m.ID, 5)

	if _, err := st.CreateMaintenance(ctx, model.Maintenance{
		Title: "Upgrade", Strategy: model.MaintenanceManual, Active: true, Timezone: "UTC",
		MonitorIDs: []int64{m.ID},
	}); err != nil {
		t.Fatalf("create maintenance: %v", err)
	}

	now := time.Date(2026, 1, 2, 2, 0, 0, 0, time.UTC)
	sched := New(st, fakeRegistry{impl: &scriptedChecker{results: []checker.Result{bad()}}}, sink, nil, Options{Maintenance: st})
	sched.now = func() time.Time { return now }
	for i := 0; i < 3; i++ {
		if err := sched.TriggerNow(ctx, m.ID); err != nil {
			t.Fatalf("TriggerNow: %v", err)
		}
		now = now.Add(10 * time.Minute)
	}
	if got := len(stillDownEvents(sink.snapshot())); got != 0 {
		t.Fatalf("a maintenance window must suppress reminders, got %d", got)
	}
}
