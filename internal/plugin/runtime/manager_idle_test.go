package runtime

import (
	"os"
	"os/exec"
	"testing"
	"time"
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
