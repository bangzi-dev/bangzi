package runtime

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/config"
	"github.com/bangzi-dev/bangzi/internal/model"
)

// fakeWorkerProc is a workerProc whose process already exited, so kill()
// returns immediately after closing its stdin.
func fakeWorkerProc(t *testing.T) *workerProc {
	t.Helper()
	readEnd, writeEnd, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	t.Cleanup(func() { readEnd.Close() })
	exited := make(chan struct{})
	close(exited)
	return &workerProc{
		stdin:  writeEnd,
		cmd:    &exec.Cmd{},
		exited: exited,
	}
}

func setLastUsed(p *workerProc, at time.Time) {
	p.mu.Lock()
	p.lastUsed = at
	p.mu.Unlock()
}

func isKilled(p *workerProc) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.killed
}

// The reaper must drop workers nobody has called in longer than the TTL,
// leave fresh ones alone, and never touch a worker mid-call — however long
// ago it started.
func TestReapIdleDropsExpiredWorkersOnly(t *testing.T) {
	now := time.Now()
	expired := fakeWorkerProc(t)
	setLastUsed(expired, now.Add(-2*time.Hour))

	busy := fakeWorkerProc(t)
	busy.beginCall()
	setLastUsed(busy, now.Add(-2*time.Hour))

	fresh := fakeWorkerProc(t)
	setLastUsed(fresh, now)

	m := &Manager{
		workers: map[string]*workerProc{
			"expired": expired,
			"busy":    busy,
			"fresh":   fresh,
		},
		idleTTL: time.Hour,
	}

	m.reapIdle(now)
	if _, ok := m.workers["expired"]; ok {
		t.Fatal("expired worker is still registered")
	}
	if !isKilled(expired) {
		t.Fatal("expired worker was removed but not killed")
	}
	if _, ok := m.workers["busy"]; !ok {
		t.Fatal("a worker mid-call was reaped")
	}
	if _, ok := m.workers["fresh"]; !ok {
		t.Fatal("a freshly used worker was reaped")
	}

	// Once the busy worker's call ends, its idle clock runs from then; back
	// that stamp beyond the TTL and it becomes reapable too.
	busy.endCall()
	setLastUsed(busy, now.Add(-2*time.Hour))
	m.reapIdle(now)
	if _, ok := m.workers["busy"]; ok {
		t.Fatal("worker idle past the TTL after its call ended was not reaped")
	}
	if !isKilled(busy) {
		t.Fatal("ended worker was removed but not killed")
	}
}

// A disabled TTL (zero after resolution) must never reap.
func TestReapIdleDisabledNeverDrops(t *testing.T) {
	now := time.Now()
	proc := fakeWorkerProc(t)
	setLastUsed(proc, now.Add(-24*time.Hour))
	m := &Manager{
		workers: map[string]*workerProc{"old": proc},
		idleTTL: 0,
	}
	m.reapIdle(now)
	if _, ok := m.workers["old"]; !ok {
		t.Fatal("worker reaped with reaping disabled")
	}
}

// End to end with a real worker process: after a call finishes, the worker
// is registered and reapable once its idle clock passes the TTL — this only
// works if endCall stamps lastUsed (a zero stamp would look forever busy to
// the reaper) and reapIdle really kills the process. The next call must
// transparently respawn.
func TestReapIdleRealWorkerThenRespawn(t *testing.T) {
	f := newFixture(t)
	f.install(t, "idle-check", model.PluginCheck, checkManifest("idle-check", 5000, `{"type": "object"}`),
		`module.exports = { check: function () { return { ok: true }; } };`)

	ctx := context.Background()
	if _, err := f.m.Check(ctx, "idle-check", "127.0.0.1:9", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("first Check: %v", err)
	}
	f.m.mu.Lock()
	_, registered := f.m.workers["idle-check"]
	f.m.mu.Unlock()
	if !registered {
		t.Fatal("worker not registered after a successful call")
	}

	f.m.reapIdle(time.Now().Add(2 * time.Hour))
	f.m.mu.Lock()
	_, registered = f.m.workers["idle-check"]
	f.m.mu.Unlock()
	if registered {
		t.Fatal("idle real worker was not reaped")
	}

	if _, err := f.m.Check(ctx, "idle-check", "127.0.0.1:9", json.RawMessage(`{}`)); err != nil {
		t.Fatalf("Check after reap (respawn): %v", err)
	}
}

// NewManager resolves cfg.WorkerIdleTTL: zero selects the default, a
// negative value disables reaping, a positive value is kept verbatim.
func TestManagerIdleTTLResolution(t *testing.T) {
	cases := []struct {
		name string
		cfg  time.Duration
		want time.Duration
	}{
		{"zero selects default", 0, defaultWorkerIdleTTL},
		{"negative disables", -time.Second, -time.Second},
		{"positive kept", 90 * time.Second, 90 * time.Second},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Defaults()
			cfg.DataDir = t.TempDir()
			cfg.WorkerIdleTTL = tc.cfg
			m, err := NewManager(cfg, nil, nil)
			if err != nil {
				t.Fatalf("NewManager: %v", err)
			}
			defer m.Close()
			if m.idleTTL != tc.want {
				t.Fatalf("idleTTL = %v, want %v", m.idleTTL, tc.want)
			}
		})
	}
}

// Close is called by fixtures and by shutdown paths; closing twice must not
// panic on closing the reaper's stop channel a second time.
func TestManagerCloseTwice(t *testing.T) {
	cfg := config.Defaults()
	cfg.DataDir = t.TempDir()
	m, err := NewManager(cfg, nil, nil)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	m.Close()
	m.Close()
}
