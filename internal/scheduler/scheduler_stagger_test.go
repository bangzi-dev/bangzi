package scheduler

import (
	"testing"
	"time"
)

// The first check of each monitor loop is staggered deterministically by
// monitor id so a (re)start does not fire every monitor in the same instant.
func TestStaggerDelayIsBoundedAndSpread(t *testing.T) {
	distinct := make(map[time.Duration]struct{})
	for id := int64(1); id <= 100; id++ {
		d := staggerDelay(id, time.Minute)
		if d < 0 || d >= 10*time.Second {
			t.Fatalf("staggerDelay(%d, 1m) = %v, want within [0, 10s)", id, d)
		}
		distinct[d] = struct{}{}
	}
	if len(distinct) < 90 {
		t.Fatalf("stagger delays collide: %d distinct values over 100 monitors", len(distinct))
	}

	// A short interval caps the stagger below the interval itself.
	for id := int64(1); id <= 100; id++ {
		if d := staggerDelay(id, 3*time.Second); d < 0 || d >= 3*time.Second {
			t.Fatalf("staggerDelay(%d, 3s) = %v, want within [0, 3s)", id, d)
		}
	}

	if d := staggerDelay(7, 0); d != 0 {
		t.Fatalf("staggerDelay with zero interval = %v, want 0", d)
	}
	if d := staggerDelay(7, -time.Second); d != 0 {
		t.Fatalf("staggerDelay with negative interval = %v, want 0", d)
	}

	// Stable across calls: the same monitor staggers the same way every restart.
	if staggerDelay(42, time.Minute) != staggerDelay(42, time.Minute) {
		t.Fatal("staggerDelay is not deterministic")
	}
}
