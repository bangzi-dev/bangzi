package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/checker"
	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/store"
)

type scriptedChecker struct {
	mu      sync.Mutex
	results []checker.Result
	calls   int
}

func (s *scriptedChecker) Check(ctx context.Context, req checker.Request) checker.Result {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := s.calls
	s.calls++
	if idx >= len(s.results) {
		return s.results[len(s.results)-1]
	}
	return s.results[idx]
}

type fakeRegistry struct{ impl checker.Checker }

func (f fakeRegistry) Get(kind model.MonitorKind) (checker.Checker, bool) {
	if kind == model.KindHTTP {
		return f.impl, true
	}
	return nil, false
}

type recordingSink struct {
	mu     sync.Mutex
	events []model.Event
}

func (r *recordingSink) Dispatch(ctx context.Context, channelIDs []int64, event model.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, event)
}

func (r *recordingSink) snapshot() []model.Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]model.Event, len(r.events))
	copy(out, r.events)
	return out
}

func newHarness(t *testing.T, script []checker.Result, retries int) (*Scheduler, *store.Store, *recordingSink, model.Monitor) {
	t.Helper()
	ctx := context.Background()

	handle, err := db.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { handle.Close() })
	st := store.New(handle)

	channelID, err := st.CreateChannel(ctx, model.NotificationChannel{
		Name: "test", Type: model.ChannelWebhook, Enabled: true,
		Config: json.RawMessage(`{"url":"https://example.test/hook"}`),
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}

	monitorID, err := st.CreateMonitor(ctx, model.Monitor{
		Name: "api", Kind: model.KindHTTP, Target: "https://api.example.com",
		IntervalSec: 60, TimeoutSec: 5, Retries: retries, RetryIntervalSec: 5,
		ChannelIDs: []int64{channelID}, ProbeIDs: []string{model.LocalProbeID},
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}
	monitor, err := st.GetMonitor(ctx, monitorID)
	if err != nil {
		t.Fatalf("get monitor: %v", err)
	}

	sink := &recordingSink{}
	sched := New(st, fakeRegistry{impl: &scriptedChecker{results: script}}, sink, nil, Options{})
	return sched, st, sink, monitor
}

func ok() checker.Result { return checker.Result{OK: true, LatencyMs: 12} }
func bad() checker.Result {
	return checker.Result{OK: false, LatencyMs: 5, Message: "connection refused"}
}

func TestSingleFailureDoesNotAlert(t *testing.T) {
	ctx := context.Background()
	sched, st, sink, m := newHarness(t, []checker.Result{ok(), bad(), ok()}, 3)

	for i := 0; i < 3; i++ {
		if err := sched.TriggerNow(ctx, m.ID); err != nil {
			t.Fatalf("TriggerNow: %v", err)
		}
	}

	if got := len(sink.snapshot()); got != 0 {
		t.Fatalf("expected no events below the retry threshold, got %d", got)
	}
	state, err := st.GetMonitorState(ctx, m.ID, model.LocalProbeID)
	if err != nil {
		t.Fatalf("GetMonitorState: %v", err)
	}
	if state.Status != model.StatusUp || state.ConsecutiveFailures != 0 {
		t.Errorf("unexpected final state %+v", state)
	}
}

func TestDownAfterRetriesOpensIncident(t *testing.T) {
	ctx := context.Background()
	sched, st, sink, m := newHarness(t, []checker.Result{bad()}, 3)

	for i := 0; i < 2; i++ {
		if err := sched.TriggerNow(ctx, m.ID); err != nil {
			t.Fatalf("TriggerNow: %v", err)
		}
	}
	if got := len(sink.snapshot()); got != 0 {
		t.Fatalf("must not alert before the retry threshold, got %d events", got)
	}

	if err := sched.TriggerNow(ctx, m.ID); err != nil {
		t.Fatalf("TriggerNow: %v", err)
	}
	events := sink.snapshot()
	if len(events) != 1 || events[0].Type != model.EventDown {
		t.Fatalf("expected one down event, got %+v", events)
	}
	if events[0].Check.Status != string(model.StatusDown) {
		t.Errorf("check status = %q", events[0].Check.Status)
	}
	if events[0].Incident == nil || events[0].Incident.ConsecutiveFailures != 3 {
		t.Errorf("incident section = %+v", events[0].Incident)
	}

	open, err := st.GetOpenIncident(ctx, m.ID, model.LocalProbeID)
	if err != nil {
		t.Fatalf("expected an open incident: %v", err)
	}
	if open.ConsecutiveFailures != 3 {
		t.Errorf("incident failures = %d", open.ConsecutiveFailures)
	}
}

func TestRepeatedFailuresDoNotRealert(t *testing.T) {
	ctx := context.Background()
	sched, _, sink, m := newHarness(t, []checker.Result{bad()}, 2)

	for i := 0; i < 6; i++ {
		if err := sched.TriggerNow(ctx, m.ID); err != nil {
			t.Fatalf("TriggerNow: %v", err)
		}
	}
	if got := len(sink.snapshot()); got != 1 {
		t.Fatalf("expected exactly one down event, got %d", got)
	}
}

func TestRecoveryResolvesIncident(t *testing.T) {
	ctx := context.Background()
	sched, st, sink, m := newHarness(t, []checker.Result{bad(), bad(), ok()}, 2)

	for i := 0; i < 3; i++ {
		if err := sched.TriggerNow(ctx, m.ID); err != nil {
			t.Fatalf("TriggerNow: %v", err)
		}
	}

	events := sink.snapshot()
	if len(events) != 2 {
		t.Fatalf("expected down then recovered, got %+v", events)
	}
	if events[0].Type != model.EventDown || events[1].Type != model.EventRecovered {
		t.Errorf("unexpected event sequence %s then %s", events[0].Type, events[1].Type)
	}
	if _, err := st.GetOpenIncident(ctx, m.ID, model.LocalProbeID); err == nil {
		t.Error("incident should have been resolved")
	}
	state, err := st.GetMonitorState(ctx, m.ID, model.LocalProbeID)
	if err != nil {
		t.Fatalf("GetMonitorState: %v", err)
	}
	if state.Status != model.StatusUp {
		t.Errorf("status = %s", state.Status)
	}
}

func TestResultsAreRecorded(t *testing.T) {
	ctx := context.Background()
	sched, st, _, m := newHarness(t, []checker.Result{ok(), bad()}, 5)

	for i := 0; i < 2; i++ {
		if err := sched.TriggerNow(ctx, m.ID); err != nil {
			t.Fatalf("TriggerNow: %v", err)
		}
	}
	results, err := st.ListCheckResults(ctx, m.ID, model.LocalProbeID,
		time.Now().Add(-time.Hour), time.Now().Add(time.Hour), 100)
	if err != nil {
		t.Fatalf("ListCheckResults: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	if results[0].OK || !results[1].OK {
		t.Error("results should be newest first, so the later failure comes first")
	}
}

func TestPushMonitorFailsWithoutHeartbeat(t *testing.T) {
	ctx := context.Background()
	handle, err := db.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer handle.Close()
	st := store.New(handle)

	monitorID, err := st.CreateMonitor(ctx, model.Monitor{
		Name: "backup", Kind: model.KindPush, Target: "token",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		ProbeIDs: []string{model.LocalProbeID}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}
	monitor, err := st.GetMonitor(ctx, monitorID)
	if err != nil {
		t.Fatalf("get monitor: %v", err)
	}

	sched := New(st, fakeRegistry{}, nil, nil, Options{})
	if err := sched.TriggerNow(ctx, monitor.ID); err != nil {
		t.Fatalf("TriggerNow: %v", err)
	}
	state, err := st.GetMonitorState(ctx, monitor.ID, model.LocalProbeID)
	if err != nil {
		t.Fatalf("GetMonitorState: %v", err)
	}
	if state.Status != model.StatusDown {
		t.Errorf("a push monitor with no heartbeat must be down, got %s", state.Status)
	}

	if err := st.RecordPushPing(ctx, monitor.ID, time.Now().UTC(), "1.2.3.4"); err != nil {
		t.Fatalf("RecordPushPing: %v", err)
	}
	if err := sched.TriggerNow(ctx, monitor.ID); err != nil {
		t.Fatalf("TriggerNow: %v", err)
	}
	state, err = st.GetMonitorState(ctx, monitor.ID, model.LocalProbeID)
	if err != nil {
		t.Fatalf("GetMonitorState: %v", err)
	}
	if state.Status != model.StatusUp {
		t.Errorf("a fresh heartbeat must clear the monitor, got %s", state.Status)
	}
}

func TestProbeLabellerIsApplied(t *testing.T) {
	ctx := context.Background()
	handle, err := db.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer handle.Close()
	st := store.New(handle)

	channelID, err := st.CreateChannel(ctx, model.NotificationChannel{
		Name: "c", Type: model.ChannelWebhook, Enabled: true,
		Config: json.RawMessage(`{"url":"https://example.test/hook"}`),
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	monitorID, err := st.CreateMonitor(ctx, model.Monitor{
		Name: "api", Kind: model.KindHTTP, Target: "https://api.example.com",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		ChannelIDs: []int64{channelID}, ProbeIDs: []string{model.LocalProbeID, "shanghai"},
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}
	monitor, err := st.GetMonitor(ctx, monitorID)
	if err != nil {
		t.Fatalf("get monitor: %v", err)
	}

	sink := &recordingSink{}
	sched := New(st, fakeRegistry{}, sink, nil, Options{
		Labeller: func(ctx context.Context, probeID string) string { return "上海 · 腾讯云" },
	})

	if err := sched.ProcessResult(ctx, monitor, "shanghai", model.CheckOutcome{OK: false, Message: "timeout"}); err != nil {
		t.Fatalf("ProcessResult: %v", err)
	}
	events := sink.snapshot()
	if len(events) != 1 {
		t.Fatalf("expected one event, got %d", len(events))
	}
	if events[0].Probe != "上海 · 腾讯云" {
		t.Errorf("probe label = %q", events[0].Probe)
	}

	if err := sched.ProcessResult(ctx, monitor, model.LocalProbeID, model.CheckOutcome{OK: false, Message: "timeout"}); err != nil {
		t.Fatalf("ProcessResult: %v", err)
	}
	events = sink.snapshot()
	if len(events) != 2 {
		t.Fatalf("expected a second event, got %d", len(events))
	}
	if events[1].Probe != "" {
		t.Errorf("local probe must carry no location label, got %q", events[1].Probe)
	}
}

func TestIncidentsArePerProbe(t *testing.T) {
	ctx := context.Background()
	handle, err := db.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer handle.Close()
	st := store.New(handle)

	monitorID, err := st.CreateMonitor(ctx, model.Monitor{
		Name: "api", Kind: model.KindHTTP, Target: "https://api.example.com",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		ProbeIDs: []string{model.LocalProbeID, "shanghai"}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}
	monitor, err := st.GetMonitor(ctx, monitorID)
	if err != nil {
		t.Fatalf("get monitor: %v", err)
	}

	sched := New(st, fakeRegistry{}, &recordingSink{}, nil, Options{})
	if err := sched.ProcessResult(ctx, monitor, "shanghai", model.CheckOutcome{OK: false}); err != nil {
		t.Fatalf("ProcessResult: %v", err)
	}
	if err := sched.ProcessResult(ctx, monitor, model.LocalProbeID, model.CheckOutcome{OK: true}); err != nil {
		t.Fatalf("ProcessResult: %v", err)
	}

	states, err := st.ListMonitorStatesForMonitor(ctx, monitor.ID)
	if err != nil {
		t.Fatalf("ListMonitorStatesForMonitor: %v", err)
	}
	if len(states) != 2 {
		t.Fatalf("expected one state per probe, got %d", len(states))
	}
	byProbe := map[string]model.MonitorStatus{}
	for _, s := range states {
		byProbe[s.ProbeID] = s.Status
	}
	if byProbe["shanghai"] != model.StatusDown || byProbe[model.LocalProbeID] != model.StatusUp {
		t.Errorf("states must be tracked per probe, got %v", byProbe)
	}
}

func TestPushGracePeriodOverridesInterval(t *testing.T) {
	ctx := context.Background()
	handle, err := db.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer handle.Close()
	st := store.New(handle)

	monitorID, err := st.CreateMonitor(ctx, model.Monitor{
		Name: "backup", Kind: model.KindPush, Target: "token",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		Config:   json.RawMessage(`{"graceSec": 3600}`),
		ProbeIDs: []string{model.LocalProbeID},
		Enabled:  true,
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}
	monitor, err := st.GetMonitor(ctx, monitorID)
	if err != nil {
		t.Fatalf("get monitor: %v", err)
	}

	// A heartbeat older than the interval but inside the grace period is fine.
	if err := st.RecordPushPing(ctx, monitor.ID, time.Now().UTC().Add(-10*time.Minute), "1.2.3.4"); err != nil {
		t.Fatalf("RecordPushPing: %v", err)
	}

	sched := New(st, fakeRegistry{}, nil, nil, Options{})
	if err := sched.TriggerNow(ctx, monitor.ID); err != nil {
		t.Fatalf("TriggerNow: %v", err)
	}
	state, err := st.GetMonitorState(ctx, monitor.ID, model.LocalProbeID)
	if err != nil {
		t.Fatalf("GetMonitorState: %v", err)
	}
	if state.Status != model.StatusUp {
		t.Errorf("a heartbeat inside the grace period must stay up, got %s", state.Status)
	}
}

func TestRemoteOnlyMonitorIsNotCheckedLocally(t *testing.T) {
	ctx := context.Background()
	handle, err := db.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer handle.Close()
	st := store.New(handle)

	monitorID, err := st.CreateMonitor(ctx, model.Monitor{
		Name: "remote only", Kind: model.KindHTTP, Target: "https://api.example.com",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		ProbeIDs: []string{"shanghai"}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}

	sched := New(st, fakeRegistry{impl: &scriptedChecker{results: []checker.Result{ok()}}}, nil, nil, Options{})
	if err := sched.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer sched.Stop()

	if err := sched.TriggerNow(ctx, monitorID); !errors.Is(err, ErrNotAssignedLocally) {
		t.Fatalf("expected ErrNotAssignedLocally, got %v", err)
	}

	states, err := st.ListMonitorStatesForMonitor(ctx, monitorID)
	if err != nil {
		t.Fatalf("ListMonitorStatesForMonitor: %v", err)
	}
	if len(states) != 0 {
		t.Errorf("a monitor assigned only to a remote probe must have no local state, got %+v", states)
	}
}

func TestLocalMonitorStillRuns(t *testing.T) {
	ctx := context.Background()
	handle, err := db.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer handle.Close()
	st := store.New(handle)

	monitorID, err := st.CreateMonitor(ctx, model.Monitor{
		Name: "both", Kind: model.KindHTTP, Target: "https://api.example.com",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		ProbeIDs: []string{model.LocalProbeID, "shanghai"}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}

	sched := New(st, fakeRegistry{impl: &scriptedChecker{results: []checker.Result{ok()}}}, nil, nil, Options{})
	if err := sched.TriggerNow(ctx, monitorID); err != nil {
		t.Fatalf("TriggerNow: %v", err)
	}
	state, err := st.GetMonitorState(ctx, monitorID, model.LocalProbeID)
	if err != nil {
		t.Fatalf("GetMonitorState: %v", err)
	}
	if state.Status != model.StatusUp {
		t.Errorf("status = %s", state.Status)
	}
}

// An expiring certificate is a standing condition: the monitor stays up, the
// operator is told when it enters a band, and twice is once too often.
func TestCertWarningIsAnnouncedOncePerBand(t *testing.T) {
	ctx := context.Background()
	sched, st, sink, m := newHarness(t, []checker.Result{ok()}, 1)

	expires := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	at := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	warning := func(band int, notAfter time.Time) model.CheckOutcome {
		return model.CheckOutcome{
			OK: true, LatencyMs: 8,
			Warning:          "http: TLS certificate expires in 28 day(s), below the 30 day threshold",
			WarningKind:      model.WarningCert,
			WarningExpiresAt: &notAfter,
			WarningBand:      band,
			CertNotAfter:     &notAfter,
		}
	}

	if err := sched.ProcessResultAt(ctx, m, model.LocalProbeID, warning(30, expires), at); err != nil {
		t.Fatalf("ProcessResultAt: %v", err)
	}
	events := sink.snapshot()
	if len(events) != 1 || events[0].Type != model.EventCertExpiring {
		t.Fatalf("expected one certificate event, got %+v", events)
	}
	if events[0].Check.Warning == "" || events[0].Check.CertNotAfter == nil {
		t.Errorf("the event should carry the warning and the expiry, got %+v", events[0].Check)
	}

	state, err := st.GetMonitorState(ctx, m.ID, model.LocalProbeID)
	if err != nil {
		t.Fatalf("GetMonitorState: %v", err)
	}
	if state.Status != model.StatusUp {
		t.Errorf("an expiring certificate must not take the monitor down, state = %s", state.Status)
	}
	if state.LastMessage != warning(30, expires).Warning {
		t.Errorf("last message = %q, want the warning next to a green monitor", state.LastMessage)
	}

	// The same band is the same news, however many checks report it and from
	// however many probes.
	later := at.Add(6 * time.Hour)
	for _, probe := range []string{model.LocalProbeID, "probe-a", "probe-b"} {
		if err := sched.ProcessResultAt(ctx, m, probe, warning(30, expires), later); err != nil {
			t.Fatalf("ProcessResultAt(%s): %v", probe, err)
		}
	}
	if got := len(sink.snapshot()); got != 1 {
		t.Fatalf("the same band must be announced once, got %d events", got)
	}

	// A tighter band is news again, a wider one is not.
	if err := sched.ProcessResultAt(ctx, m, "probe-a", warning(14, expires), later.Add(time.Hour)); err != nil {
		t.Fatalf("ProcessResultAt: %v", err)
	}
	if got := len(sink.snapshot()); got != 2 {
		t.Fatalf("crossing into a tighter band must be announced, got %d events", got)
	}
	if err := sched.ProcessResultAt(ctx, m, "probe-b", warning(30, expires), later.Add(2*time.Hour)); err != nil {
		t.Fatalf("ProcessResultAt: %v", err)
	}
	if got := len(sink.snapshot()); got != 2 {
		t.Fatalf("a wider band must not re-announce, got %d events", got)
	}

	// A renewed certificate is a new subject, so the next expiry warns again.
	renewed := expires.AddDate(1, 0, 0)
	if err := sched.ProcessResultAt(ctx, m, model.LocalProbeID, warning(30, renewed), later.Add(3*time.Hour)); err != nil {
		t.Fatalf("ProcessResultAt: %v", err)
	}
	if got := len(sink.snapshot()); got != 3 {
		t.Fatalf("a renewal must re-arm the warning, got %d events", got)
	}
}

// The watermark lives in the database, so a restarted host does not repeat a
// warning it already sent.
func TestCertWarningSurvivesARestart(t *testing.T) {
	ctx := context.Background()
	sched, st, sink, m := newHarness(t, []checker.Result{ok()}, 1)

	expires := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	at := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	outcome := model.CheckOutcome{
		OK: true, LatencyMs: 8,
		Warning: "http: TLS certificate expires in 28 day(s)", WarningKind: model.WarningCert,
		WarningExpiresAt: &expires, WarningBand: 30, CertNotAfter: &expires,
	}
	if err := sched.ProcessResultAt(ctx, m, model.LocalProbeID, outcome, at); err != nil {
		t.Fatalf("ProcessResultAt: %v", err)
	}

	// A new scheduler over the same store stands in for a restarted host.
	restarted := New(st, fakeRegistry{impl: &scriptedChecker{results: []checker.Result{ok()}}}, sink, nil, Options{})
	if err := restarted.ProcessResultAt(ctx, m, model.LocalProbeID, outcome, at.Add(time.Minute)); err != nil {
		t.Fatalf("ProcessResultAt: %v", err)
	}
	if got := len(sink.snapshot()); got != 1 {
		t.Fatalf("a restart must not repeat an announcement, got %d events", got)
	}
}

// A registration is its own condition, so it is announced as one.
func TestDomainWarningUsesItsOwnEventType(t *testing.T) {
	ctx := context.Background()
	sched, _, sink, m := newHarness(t, []checker.Result{ok()}, 1)

	expires := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	at := time.Date(2026, 5, 12, 10, 0, 0, 0, time.UTC)
	outcome := model.CheckOutcome{
		OK: true, LatencyMs: 8,
		Warning:          "http: domain example.com registration expires in 20 day(s)",
		WarningKind:      model.WarningDomain,
		WarningExpiresAt: &expires,
		WarningBand:      30,
	}
	if err := sched.ProcessResultAt(ctx, m, model.LocalProbeID, outcome, at); err != nil {
		t.Fatalf("ProcessResultAt: %v", err)
	}
	events := sink.snapshot()
	if len(events) != 1 {
		t.Fatalf("expected one event, got %d", len(events))
	}
	if events[0].Type != model.EventDomainExpiring {
		t.Errorf("event type = %s, want %s", events[0].Type, model.EventDomainExpiring)
	}
	if !strings.Contains(events[0].Check.Warning, "example.com") {
		t.Errorf("the event should carry the warning, got %q", events[0].Check.Warning)
	}
}
