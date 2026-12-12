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

// MemoryLimitEnv carries the host-configured worker heap budget.
const MemoryLimitEnv = "BANGZI_WORKER_MEMORY_MB"

// DefaultMemoryLimitMB applies when the host did not set the environment.
const DefaultMemoryLimitMB = 256

const memorySampleInterval = 50 * time.Millisecond

// memoryGuard turns a runaway allocation into a plugin error.
type memoryGuard struct {
	limit uint64
	done  chan struct{}

	mu      sync.Mutex
	vm      *goja.Runtime
	tripped bool
	once    sync.Once
}

func newMemoryGuard(heapBytes uint64) *memoryGuard {
	return &memoryGuard{limit: heapBytes, done: make(chan struct{})}
}

func startMemoryGuard() *memoryGuard {
	mb := DefaultMemoryLimitMB
	if raw := os.Getenv(MemoryLimitEnv); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			mb = v
		}
	}
	heapBytes := int64(mb) << 20
	// GOMEMLIMIT is a target for everything the runtime holds, stacks included,
	// so aim it below the heap budget the guard measures; aimed at the same
	// number it thrashes before HeapAlloc ever crosses the line.
	debug.SetMemoryLimit(heapBytes - heapBytes/8)

	g := newMemoryGuard(uint64(heapBytes))
	go g.loop()
	return g
}

// stop ends the sampler, which otherwise holds the worker's runtime alive and
// stops the world for every tick.
func (g *memoryGuard) stop() { g.once.Do(func() { close(g.done) }) }

func (g *memoryGuard) loop() {
	ticker := time.NewTicker(memorySampleInterval)
	defer ticker.Stop()

	var stats runtime.MemStats
	for {
		select {
		case <-g.done:
			return
		case <-ticker.C:
			// ReadMemStats stops the world, so an idle worker must not pay
			// it twenty times a second for nothing: sampling only matters
			// while a call is actually running on a watched VM, and the
			// memory limit remains as the always-on backstop.
			if !g.active() {
				continue
			}
			runtime.ReadMemStats(&stats)
			if stats.HeapAlloc > g.limit {
				g.trip()
			}
		}
	}
}

func (g *memoryGuard) active() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.vm != nil
}

// unwatch releases a finished call's VM. Without it the guard (and the
// worker) would pin the last call's runtime alive until the next call,
// and the sampler would keep treating an idle worker as busy.
func (g *memoryGuard) unwatch(vm *goja.Runtime) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.vm == vm {
		g.vm = nil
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
