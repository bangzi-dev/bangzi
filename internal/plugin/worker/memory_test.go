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
