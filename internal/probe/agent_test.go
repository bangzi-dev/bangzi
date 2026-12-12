package probe

import (
	"context"
	"encoding/json"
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
