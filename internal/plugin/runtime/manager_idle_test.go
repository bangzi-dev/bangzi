package runtime

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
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
