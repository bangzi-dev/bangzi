//go:build !linux && !darwin

package worker

// applyOSMemoryLimit is a no-op where no address space limit exists.
func applyOSMemoryLimit(uint64) error { return nil }
