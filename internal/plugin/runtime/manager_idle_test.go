package runtime

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/config"
	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// An idle worker is reaped once its last call is older than the configured
// timeout, but never while a call is in flight.
func TestManagerReapsIdleWorker(t *testing.T) {
	f := newFixture(t)
	f.install(t, "idle-notifier", model.PluginNotifier, notifierManifest("idle-notifier", []string{"allowed.test"}, 5000), `
module.exports = { notify: function () { return true; } };`)

	if err := f.m.Notify(context.Background(), "idle-notifier", testEvent(), json.RawMessage(`{}`)); err != nil {
		t.Fatalf("Notify: %v", err)
	}

	f.m.mu.Lock()
	proc := f.m.workers["idle-notifier"]
	f.m.mu.Unlock()
	if proc == nil {
		t.Fatal("Notify did not leave a live worker")
	}
	// Backdate the worker an hour; the fixture timeout is the 5m default.
	proc.lastUsedNano.Store(time.Now().Add(-time.Hour).UnixNano())

	proc.busy.Store(1)
	f.m.reapIdleWorkers(time.Now())
	f.m.mu.Lock()
	_, stillThere := f.m.workers["idle-notifier"]
	f.m.mu.Unlock()
	if !stillThere {
		t.Fatal("reaper dropped a worker with a call in flight")
	}

	proc.busy.Store(0)
	f.m.reapIdleWorkers(time.Now())
	f.m.mu.Lock()
	_, stillThere = f.m.workers["idle-notifier"]
	f.m.mu.Unlock()
	if stillThere {
		t.Fatal("reaper kept an expired idle worker")
	}
	if proc.alive() {
		t.Fatal("reaped worker process is still alive")
	}
}

func newFixtureWithWorkerIdleTimeout(t *testing.T, timeout time.Duration) *fixture {
	t.Helper()
	cfg := config.Defaults()
	cfg.DataDir = t.TempDir()
	cfg.WorkerBin = workerBin
	cfg.MaxWorkerMemoryMB = 256
	cfg.WorkerIdleTimeout = timeout
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatalf("ensure dirs: %v", err)
	}
	handle, err := db.Open(context.Background(), cfg.DBPath())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { handle.Close() })

	st := store.New(handle)
	logger := slog.New(slog.NewTextHandler(tLogWriter{t}, nil))
	m, err := NewManager(cfg, st, logger)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(m.Close)
	return &fixture{m: m, st: st, cfg: cfg}
}

// A call resets the idle clock: a worker used again after backdating must
// survive the reaper.
func TestManagerKeepsRecentlyUsedWorker(t *testing.T) {
	f := newFixture(t)
	f.install(t, "recent-notifier", model.PluginNotifier, notifierManifest("recent-notifier", []string{"allowed.test"}, 5000), `
module.exports = { notify: function () { return true; } };`)

	ctx := context.Background()
	if err := f.m.Notify(ctx, "recent-notifier", testEvent(), json.RawMessage(`{}`)); err != nil {
		t.Fatalf("Notify: %v", err)
	}

	// Just used: the reaper must leave it alone.
	f.m.reapIdleWorkers(time.Now())
	f.m.mu.Lock()
	_, there := f.m.workers["recent-notifier"]
	f.m.mu.Unlock()
	if !there {
		t.Fatal("reaper dropped a just-used worker")
	}

	// Backdate it, then use it again: the new call touches it.
	f.m.mu.Lock()
	proc := f.m.workers["recent-notifier"]
	f.m.mu.Unlock()
	proc.lastUsedNano.Store(time.Now().Add(-time.Hour).UnixNano())
	if err := f.m.Notify(ctx, "recent-notifier", testEvent(), json.RawMessage(`{}`)); err != nil {
		t.Fatalf("second Notify: %v", err)
	}
	f.m.reapIdleWorkers(time.Now())
	f.m.mu.Lock()
	_, there = f.m.workers["recent-notifier"]
	f.m.mu.Unlock()
	if !there || !proc.alive() {
		t.Fatal("reaper dropped a worker renewed by a new call")
	}
}

// A zero idle timeout disables reaping entirely, however old the worker is.
func TestManagerNeverReapsWithZeroIdleTimeout(t *testing.T) {
	f := newFixtureWithWorkerIdleTimeout(t, 0)
	f.install(t, "forever-notifier", model.PluginNotifier, notifierManifest("forever-notifier", []string{"allowed.test"}, 5000), `
module.exports = { notify: function () { return true; } };`)

	if err := f.m.Notify(context.Background(), "forever-notifier", testEvent(), json.RawMessage(`{}`)); err != nil {
		t.Fatalf("Notify: %v", err)
	}
	f.m.mu.Lock()
	proc := f.m.workers["forever-notifier"]
	f.m.mu.Unlock()
	proc.lastUsedNano.Store(time.Now().Add(-24 * time.Hour).UnixNano())

	f.m.reapIdleWorkers(time.Now())
	f.m.mu.Lock()
	_, there := f.m.workers["forever-notifier"]
	f.m.mu.Unlock()
	if !there || !proc.alive() {
		t.Fatal("worker reaped despite a zero idle timeout")
	}
}

// Close stops the reaper goroutine and is safe to call more than once
// (the test fixture's cleanup calls it again).
func TestManagerCloseStopsReaperAndIsIdempotent(t *testing.T) {
	f := newFixture(t)
	f.install(t, "closer-notifier", model.PluginNotifier, notifierManifest("closer-notifier", []string{"allowed.test"}, 5000), `
module.exports = { notify: function () { return true; } };`)

	if err := f.m.Notify(context.Background(), "closer-notifier", testEvent(), json.RawMessage(`{}`)); err != nil {
		t.Fatalf("Notify: %v", err)
	}
	f.m.mu.Lock()
	proc := f.m.workers["closer-notifier"]
	f.m.mu.Unlock()

	f.m.Close()
	if proc.alive() {
		t.Fatal("worker still alive after Close")
	}
	f.m.Close() // a second Close must not panic on the closed stop channel
}

// Reaping is invisible to callers: the next call after a reap respawns the
// worker and succeeds. Uses the real reap path with a backdated clock
// rather than the janitor's ticker.
func TestManagerRespawnsWorkerAfterReap(t *testing.T) {
	f := newFixture(t)
	f.install(t, "respawn-notifier", model.PluginNotifier, notifierManifest("respawn-notifier", []string{"allowed.test"}, 5000), `
module.exports = { notify: function () { return true; } };`)

	ctx := context.Background()
	if err := f.m.Notify(ctx, "respawn-notifier", testEvent(), json.RawMessage(`{}`)); err != nil {
		t.Fatalf("first Notify: %v", err)
	}
	f.m.reapIdleWorkers(time.Now().Add(2 * time.Hour))
	f.m.mu.Lock()
	_, registered := f.m.workers["respawn-notifier"]
	f.m.mu.Unlock()
	if registered {
		t.Fatal("worker still registered after the reap")
	}

	if err := f.m.Notify(ctx, "respawn-notifier", testEvent(), json.RawMessage(`{}`)); err != nil {
		t.Fatalf("Notify after reap (respawn): %v", err)
	}
	f.m.mu.Lock()
	_, registered = f.m.workers["respawn-notifier"]
	f.m.mu.Unlock()
	if !registered {
		t.Fatal("no worker registered after the respawned call")
	}
}
