package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// stubRunner is a CheckRunner that answers with a fixed outcome and error, the
// two shapes the plugin runtime produces.
type stubRunner struct {
	outcome model.CheckOutcome
	err     error
	calls   int
}

func (r *stubRunner) Check(ctx context.Context, pluginID, target string, cfg json.RawMessage) (model.CheckOutcome, error) {
	r.calls++
	return r.outcome, r.err
}

func newPluginHarness(t *testing.T, runner CheckRunner, retries int) (*Scheduler, *store.Store, *recordingSink, model.Monitor) {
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
		Name: "pg", Kind: model.KindPlugin, PluginID: "check-postgres",
		Target: "postgres://127.0.0.1:5432", IntervalSec: 60, TimeoutSec: 5,
		Retries: retries, RetryIntervalSec: 5, ChannelIDs: []int64{channelID},
		ProbeIDs: []string{model.LocalProbeID}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}
	monitor, err := st.GetMonitor(ctx, monitorID)
	if err != nil {
		t.Fatalf("get monitor: %v", err)
	}

	sink := &recordingSink{}
	return New(st, fakeRegistry{}, sink, runner, Options{}), st, sink, monitor
}

func TestSkippedCheckLeavesHealthAlone(t *testing.T) {
	ctx := context.Background()
	runner := &stubRunner{outcome: model.CheckOutcome{OK: true, LatencyMs: 7}}
	sched, st, sink, m := newPluginHarness(t, runner, 1)

	if err := sched.TriggerNow(ctx, m.ID); err != nil {
		t.Fatalf("TriggerNow: %v", err)
	}

	runner.err = fmt.Errorf("%w: runtime: plugin is disabled", model.ErrCheckNotPerformed)
	if err := sched.TriggerNow(ctx, m.ID); !errors.Is(err, model.ErrCheckNotPerformed) {
		t.Fatalf("a harness fault must reach the caller, got %v", err)
	}

	state, err := st.GetMonitorState(ctx, m.ID, model.LocalProbeID)
	if err != nil {
		t.Fatalf("GetMonitorState: %v", err)
	}
	if state.Status != model.StatusUp {
		t.Errorf("the runtime breaking says nothing about the service, status = %s", state.Status)
	}
	if state.ConsecutiveFailures != 0 {
		t.Errorf("a skipped check must not count towards the retry threshold, got %d", state.ConsecutiveFailures)
	}
	if !strings.HasPrefix(state.LastMessage, "check not performed:") {
		t.Errorf("the operator must still see why, message = %q", state.LastMessage)
	}
	if got := len(sink.snapshot()); got != 0 {
		t.Errorf("expected no alert for a check that never ran, got %d", got)
	}
	if _, err := st.GetOpenIncident(ctx, m.ID, model.LocalProbeID); err == nil {
		t.Error("a skipped check must not open an incident")
	}
	results, err := st.ListCheckResults(ctx, m.ID, model.LocalProbeID,
		time.Now().Add(-time.Hour), time.Now().Add(time.Hour), 100)
	if err != nil {
		t.Fatalf("ListCheckResults: %v", err)
	}
	if len(results) != 1 {
		t.Errorf("nothing was measured, so nothing should be plotted, got %d results", len(results))
	}
}

func TestSkippedFirstCheckStaysPending(t *testing.T) {
	ctx := context.Background()
	runner := &stubRunner{err: fmt.Errorf("%w: no worker", model.ErrCheckNotPerformed)}
	sched, st, _, m := newPluginHarness(t, runner, 1)

	if err := sched.TriggerNow(ctx, m.ID); !errors.Is(err, model.ErrCheckNotPerformed) {
		t.Fatalf("TriggerNow: %v", err)
	}
	state, err := st.GetMonitorState(ctx, m.ID, model.LocalProbeID)
	if err != nil {
		t.Fatalf("GetMonitorState: %v", err)
	}
	if state.Status != model.StatusPending {
		t.Errorf("an unmeasured monitor must not guess, status = %s", state.Status)
	}
}

func TestPluginVerdictStillFailsTheMonitor(t *testing.T) {
	ctx := context.Background()
	runner := &stubRunner{err: errors.New("plugin error: SCRAM authentication failed")}
	sched, st, sink, m := newPluginHarness(t, runner, 1)

	if err := sched.TriggerNow(ctx, m.ID); err != nil {
		t.Fatalf("a plugin verdict is a check result, not an error: %v", err)
	}
	state, err := st.GetMonitorState(ctx, m.ID, model.LocalProbeID)
	if err != nil {
		t.Fatalf("GetMonitorState: %v", err)
	}
	if state.Status != model.StatusDown {
		t.Errorf("a plugin that reports the target unreachable must fail the monitor, status = %s", state.Status)
	}
	events := sink.snapshot()
	if len(events) != 1 || events[0].Type != model.EventDown {
		t.Fatalf("expected one down event, got %+v", events)
	}
	if !strings.Contains(events[0].Check.Error, "SCRAM") {
		t.Errorf("event error = %q", events[0].Check.Error)
	}
	if _, err := st.GetOpenIncident(ctx, m.ID, model.LocalProbeID); err != nil {
		t.Errorf("expected an open incident: %v", err)
	}
}

func TestUnavailableCheckPluginsMeasureNothing(t *testing.T) {
	ctx := context.Background()
	sched, st, sink, m := newPluginHarness(t, nil, 1)

	if err := sched.TriggerNow(ctx, m.ID); !errors.Is(err, model.ErrCheckNotPerformed) {
		t.Fatalf("TriggerNow: %v", err)
	}
	if _, err := st.GetMonitorState(ctx, m.ID, model.LocalProbeID); err != nil {
		t.Fatalf("GetMonitorState: %v", err)
	}
	if got := len(sink.snapshot()); got != 0 {
		t.Errorf("expected no alert without a plugin runtime, got %d", got)
	}
}
