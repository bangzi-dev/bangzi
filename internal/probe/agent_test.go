package probe

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
)

func TestInitialStaggerSpreadsFirstRuns(t *testing.T) {
	if got := initialStagger(0, 1, time.Minute); got != 0 {
		t.Fatalf("a lone monitor must run immediately, got %v", got)
	}
	if got := initialStagger(0, 100, time.Minute); got != 0 {
		t.Fatalf("the first monitor must run immediately, got %v", got)
	}

	prev := time.Duration(-1)
	for i := 0; i < 100; i++ {
		got := initialStagger(i, 100, time.Minute)
		if got < prev {
			t.Fatalf("stagger went backwards at %d: %v after %v", i, got, prev)
		}
		if got >= 100*time.Second {
			t.Fatalf("stagger at %d = %v, want far below the minute interval", i, got)
		}
		prev = got
	}
	if prev == 0 {
		t.Fatal("later monitors must be spread, not all immediate")
	}

	// The window is capped: even hourly monitors do not wait an hour for
	// their first result.
	if got := initialStagger(999, 1000, time.Hour); got > maxInitialStagger {
		t.Fatalf("hourly stagger = %v, want <= %v", got, maxInitialStagger)
	}
	// A short interval spreads within itself rather than the cap.
	if got := initialStagger(9, 10, 10*time.Second); got >= 10*time.Second {
		t.Fatalf("10s-interval stagger = %v, want < 10s", got)
	}
}

// fakeRunner stands in for plugin checks and measures how many run at once.
type fakeRunner struct {
	delay   time.Duration
	current atomic.Int32
	max     atomic.Int32
	calls   atomic.Int32
}

func (f *fakeRunner) Check(ctx context.Context, pluginID, target string, cfg json.RawMessage) (model.CheckOutcome, error) {
	n := f.current.Add(1)
	defer f.current.Add(-1)
	for {
		old := f.max.Load()
		if n <= old || f.max.CompareAndSwap(old, n) {
			break
		}
	}
	f.calls.Add(1)
	select {
	case <-ctx.Done():
		return model.CheckOutcome{}, ctx.Err()
	case <-time.After(f.delay):
	}
	return model.CheckOutcome{OK: true, LatencyMs: 1}, nil
}

// The concurrency cap must bound simultaneous executions while still running
// monitors in parallel up to it.
func TestAgentConcurrencyCap(t *testing.T) {
	runner := &fakeRunner{delay: 60 * time.Millisecond}
	agent, err := NewAgent(AgentOptions{
		ServerURL:           "http://127.0.0.1:1",
		Token:               "test",
		DataDir:             filepath.Join(t.TempDir(), "probe"),
		Plugins:             runner,
		MaxConcurrentChecks: 2,
	})
	if err != nil {
		t.Fatalf("NewAgent: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(id int64) {
			defer wg.Done()
			agent.runMonitor(ctx, MonitorSpec{
				ID:          id,
				Kind:        string(model.KindPlugin),
				PluginID:    "fake",
				Target:      "127.0.0.1:9",
				IntervalSec: 10,
				TimeoutSec:  5,
			}, 0)
		}(int64(i + 1))
	}

	deadline := time.Now().Add(10 * time.Second)
	for agent.buffer.Len() < 6 {
		if time.Now().After(deadline) {
			cancel()
			wg.Wait()
			t.Fatalf("only %d results buffered, want all 6 monitors to run", agent.buffer.Len())
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	wg.Wait()

	if got := runner.max.Load(); got > 2 {
		t.Fatalf("max concurrent checks = %d, want <= cap of 2", got)
	} else if got < 2 {
		t.Fatalf("max concurrent checks = %d, want the cap to actually parallelise to 2", got)
	}
}

// A refresh that returns the already-applied revision must be a no-op: the
// post-assignment hook (which re-records every plugin) must not run again,
// and the running monitors must not be restarted.
func TestRefreshSkipsUnchangedRevision(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	if _, err := h.store.CreateMonitor(ctx, model.Monitor{
		Name: "tcp", Kind: model.KindTCP, Target: "127.0.0.1:9",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		ProbeIDs: []string{h.probe.ID}, Enabled: true,
	}); err != nil {
		t.Fatalf("CreateMonitor: %v", err)
	}

	var applied atomic.Int32
	agent, err := NewAgent(AgentOptions{
		ServerURL: h.server.URL,
		Token:     h.token,
		DataDir:   filepath.Join(t.TempDir(), "probe"),
		OnConfigApplied: func(ctx context.Context) error {
			applied.Add(1)
			return nil
		},
	})
	if err != nil {
		t.Fatalf("NewAgent: %v", err)
	}
	defer agent.stopAll()

	if err := agent.refresh(ctx); err != nil {
		t.Fatalf("first refresh: %v", err)
	}
	if err := agent.refresh(ctx); err != nil {
		t.Fatalf("second refresh: %v", err)
	}
	if got := applied.Load(); got != 1 {
		t.Fatalf("post-assignment hook ran %d times for one revision, want 1", got)
	}
}

// A revision is only marked applied once the whole refresh succeeded. If
// the post-assignment hook fails, the next refresh must retry the same
// revision instead of skipping it forever.
func TestRefreshRetriesRevisionWhenHookFails(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	if _, err := h.store.CreateMonitor(ctx, model.Monitor{
		Name: "tcp", Kind: model.KindTCP, Target: "127.0.0.1:9",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		ProbeIDs: []string{h.probe.ID}, Enabled: true,
	}); err != nil {
		t.Fatalf("CreateMonitor: %v", err)
	}

	var hookFail atomic.Bool
	hookFail.Store(true)
	var hookRuns atomic.Int32
	agent, err := NewAgent(AgentOptions{
		ServerURL: h.server.URL,
		Token:     h.token,
		DataDir:   filepath.Join(t.TempDir(), "probe"),
		OnConfigApplied: func(ctx context.Context) error {
			hookRuns.Add(1)
			if hookFail.Load() {
				return errors.New("transient record failure")
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("NewAgent: %v", err)
	}
	defer agent.stopAll()

	for i := 0; i < 2; i++ {
		if err := agent.refresh(ctx); err != nil {
			t.Fatalf("refresh %d: %v", i, err)
		}
	}
	if got := hookRuns.Load(); got != 2 {
		t.Fatalf("hook ran %d times while failing, want a retry per refresh (2)", got)
	}

	hookFail.Store(false)
	if err := agent.refresh(ctx); err != nil {
		t.Fatalf("refresh after recovery: %v", err)
	}
	if err := agent.refresh(ctx); err != nil {
		t.Fatalf("refresh after applied: %v", err)
	}
	if got := hookRuns.Load(); got != 3 {
		t.Fatalf("hook ran %d times, want 3 (2 failures + 1 success, then skipped)", got)
	}
}

// blockingRunner holds its (single) call open until released, for tests that
// need a check provably in flight.
type blockingRunner struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
	calls   atomic.Int32
}

func (r *blockingRunner) Check(ctx context.Context, pluginID, target string, cfg json.RawMessage) (model.CheckOutcome, error) {
	r.calls.Add(1)
	r.once.Do(func() { close(r.entered) })
	select {
	case <-ctx.Done():
		return model.CheckOutcome{}, ctx.Err()
	case <-r.release:
		return model.CheckOutcome{OK: true}, nil
	}
}

// A monitor queued on the concurrency cap must abandon its check when its
// context dies instead of waiting for a slot and then running anyway.
func TestAgentQueuedCheckHonoursCancellation(t *testing.T) {
	runner := &blockingRunner{
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	agent, err := NewAgent(AgentOptions{
		ServerURL:           "http://127.0.0.1:1",
		Token:               "test",
		DataDir:             filepath.Join(t.TempDir(), "probe"),
		Plugins:             runner,
		MaxConcurrentChecks: 1,
	})
	if err != nil {
		t.Fatalf("NewAgent: %v", err)
	}
	spec := func(id int64) MonitorSpec {
		return MonitorSpec{
			ID: id, Kind: string(model.KindPlugin), PluginID: "fake",
			Target: "127.0.0.1:9", IntervalSec: 10, TimeoutSec: 5,
		}
	}

	ctxA, cancelA := context.WithCancel(context.Background())
	doneA := make(chan struct{})
	go func() { defer close(doneA); agent.runMonitor(ctxA, spec(1), 0) }()
	select {
	case <-runner.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("first check never started")
	}

	ctxB, cancelB := context.WithCancel(context.Background())
	doneB := make(chan struct{})
	go func() { defer close(doneB); agent.runMonitor(ctxB, spec(2), 0) }()
	// Give B its chance to queue on the semaphore, then cancel it there.
	time.Sleep(100 * time.Millisecond)
	cancelB()
	select {
	case <-doneB:
	case <-time.After(10 * time.Second):
		t.Fatal("queued monitor did not exit when its context was cancelled")
	}
	if got := runner.calls.Load(); got != 1 {
		t.Fatalf("runner calls = %d, want 1 (the cancelled queued check never ran)", got)
	}

	close(runner.release)
	cancelA()
	<-doneA
}

// The event stream announces the current revision the moment it connects.
// Since Run refreshes before connecting, that announcement must not trigger
// a second fetch of the same assignment.
func TestAgentRunDoesNotRefetchAssignmentOnStreamConnect(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	h := newHarness(t)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()

	monitorID, err := h.store.CreateMonitor(ctx, model.Monitor{
		Name: "tcp", Kind: model.KindTCP, Target: listener.Addr().String(),
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		ProbeIDs: []string{h.probe.ID}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateMonitor: %v", err)
	}

	var configHits atomic.Int32
	counting := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == PathConfig {
			configHits.Add(1)
		}
		h.server.Config.Handler.ServeHTTP(w, r)
	})
	srv := httptest.NewServer(counting)
	defer srv.Close()

	agent, err := NewAgent(AgentOptions{
		ServerURL:     srv.URL,
		Token:         h.token,
		Name:          "Shanghai",
		Location:      "上海",
		Version:       "test",
		DataDir:       filepath.Join(t.TempDir(), "probe"),
		FlushInterval: 100 * time.Millisecond,
		PollInterval:  200 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewAgent: %v", err)
	}

	agentCtx, stopAgent := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- agent.Run(agentCtx) }()

	deadline := time.Now().Add(15 * time.Second)
	for {
		state, err := h.store.GetMonitorState(ctx, monitorID, h.probe.ID)
		if err == nil && state.Status == model.StatusUp {
			break
		}
		if time.Now().After(deadline) {
			stopAgent()
			t.Fatalf("probe never reported (state err %v)", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	// The stream connects immediately after the first fetch and announces its
	// revision at once; give that announcement its moment to (not) land.
	time.Sleep(750 * time.Millisecond)
	stopAgent()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("agent did not stop")
	}

	if got := configHits.Load(); got != 1 {
		t.Fatalf("assignment fetched %d times, want exactly 1 (stream-connect announcement must be dropped)", got)
	}
}
