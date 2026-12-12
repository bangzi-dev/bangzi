package worker

import (
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/dop251/goja"
)

// The guard is the only in-process enforcement now that no OS limit backs it, so
// an overrun has to surface as an error instead of a worker that keeps growing.
func TestMemoryGuardTripsOnceHeapPassesBudget(t *testing.T) {
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	// Budgeted above wherever the process heap already stands, so tripping means
	// this test caused it.
	g := newMemoryGuard(stats.HeapAlloc + 4<<20)
	defer g.stop()
	go g.loop()

	vm := goja.New()
	g.watch(vm)

	if err := g.exceeded(); err != nil {
		t.Fatalf("guard tripped on an untouched budget: %v", err)
	}

	// Held so the collector cannot walk the heap back under the budget.
	var held [][]byte
	deadline := time.Now().Add(10 * time.Second)
	for g.exceeded() == nil && time.Now().Before(deadline) {
		held = append(held, make([]byte, 1<<20))
		time.Sleep(time.Millisecond)
	}
	_ = held

	err := g.exceeded()
	if err == nil {
		t.Fatal("guard did not trip after outgrowing its budget")
	}
	if !strings.Contains(err.Error(), "memory limit exceeded") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestMemoryGuardStopsSampling(t *testing.T) {
	g := newMemoryGuard(1 << 30)
	g.stop()
	g.stop()

	done := make(chan struct{})
	go func() {
		g.loop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("loop kept sampling after stop")
	}
}

// While no call is running the guard watches no VM, so even a heap far past
// the budget must not trip it: ReadMemStats stops the world, and an idle
// worker should not pay that twenty times a second.
func TestMemoryGuardDoesNotSampleWhileIdle(t *testing.T) {
	g := newMemoryGuard(1 << 20)
	defer g.stop()
	go g.loop()

	var held [][]byte
	for i := 0; i < 4; i++ {
		held = append(held, make([]byte, 1<<20))
	}
	_ = held

	time.Sleep(300 * time.Millisecond)
	if err := g.exceeded(); err != nil {
		t.Fatalf("guard tripped with no watched VM: %v", err)
	}
	if g.active() {
		t.Fatal("guard reports active with no watched VM")
	}
}

// unwatch releases only the VM it is given: a stale release from an earlier
// call must not disarm the guard while a later call is running.
func TestMemoryGuardUnwatchOnlyReleasesWatchedVM(t *testing.T) {
	g := newMemoryGuard(1 << 30)
	vm, other := goja.New(), goja.New()

	g.watch(vm)
	g.unwatch(other)
	if !g.active() {
		t.Fatal("unwatching a different VM disarmed the guard")
	}

	g.unwatch(vm)
	if g.active() {
		t.Fatal("guard still active after unwatching its VM")
	}
}
