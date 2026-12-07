//go:build darwin

package worker

import "syscall"

// applyOSMemoryLimit is best effort on darwin: XNU rejects RLIMIT_AS with EINVAL.
func applyOSMemoryLimit(heapBytes uint64) error {
	limit := heapBytes * 4
	r := &syscall.Rlimit{Cur: limit, Max: limit}
	return syscall.Setrlimit(syscall.RLIMIT_AS, r)
}
