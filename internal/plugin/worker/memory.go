package worker

import (
	"errors"
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
	"sync"
	"time"

	"github.com/dop251/goja"
)

// MemoryLimitEnv carries the host-configured worker memory cap.
const MemoryLimitEnv = "BANGZI_WORKER_MEMORY_MB"

// DefaultMemoryLimitMB applies when the host did not set the environment.
const DefaultMemoryLimitMB = 256

const memorySampleInterval = 200 * time.Millisecond

// memoryGuard turns a runaway allocation into a plugin error where no OS limit is enforceable.
type memoryGuard struct {
	limit uint64

	mu      sync.Mutex
	vm      *goja.Runtime
	tripped bool
}

func startMemoryGuard() *memoryGuard {
	mb := DefaultMemoryLimitMB
	if raw := os.Getenv(MemoryLimitEnv); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			mb = v
		}
	}
	// A soft limit makes the collector reclaim aggressively before the hard cap is reached.
	debug.SetMemoryLimit(int64(mb) << 20)
	// A platform that refuses the OS limit still gets the guard below.
	_ = applyOSMemoryLimit(uint64(mb) << 20)

	g := &memoryGuard{limit: uint64(mb) << 20}
	go g.loop()
	return g
}

func (g *memoryGuard) loop() {
	ticker := time.NewTicker(memorySampleInterval)
	defer ticker.Stop()

	var stats runtime.MemStats
	for range ticker.C {
		runtime.ReadMemStats(&stats)
		if stats.HeapAlloc > g.limit {
			g.trip()
		}
	}
}

func (g *memoryGuard) trip() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.tripped = true
	if g.vm != nil {
		g.vm.Interrupt("worker memory limit exceeded")
	}
}

func (g *memoryGuard) watch(vm *goja.Runtime) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.vm = vm
	if g.tripped {
		vm.Interrupt("worker memory limit exceeded")
	}
}

func (g *memoryGuard) exceeded() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.tripped {
		return errors.New("worker memory limit exceeded")
	}
	return nil
}
