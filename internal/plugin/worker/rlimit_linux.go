//go:build linux

package worker

import "syscall"

// osMemoryHeadroom keeps the address space limit above the virtual memory the Go runtime reserves.
const osMemoryHeadroom = 4

// applyOSMemoryLimit caps the address space before any plugin code is evaluated.
func applyOSMemoryLimit(heapBytes uint64) error {
	limit := heapBytes * osMemoryHeadroom
	r := &syscall.Rlimit{Cur: limit, Max: limit}
	return syscall.Setrlimit(syscall.RLIMIT_AS, r)
}
