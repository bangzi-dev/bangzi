package model

import "testing"

// A warning is announced once per band it crosses, and the bands come from the
// threshold the operator configured, not from a fixed list.
func TestWarningBand(t *testing.T) {
	cases := []struct {
		name      string
		daysLeft  int
		threshold int
		want      int
	}{
		{"just inside the threshold", 29, 30, 30},
		{"at the threshold", 30, 30, 30},
		{"below the next band", 13, 30, 14},
		{"on a band", 14, 30, 14},
		{"below seven", 6, 30, 7},
		{"below three", 2, 30, 3},
		{"last day", 0, 30, 1},
		{"a threshold narrower than the first band skips it", 20, 20, 20},
		{"a threshold of one day only", 0, 1, 1},
		{"a wide threshold has its own band", 200, 365, 365},
		{"outside every band", 40, 30, 0},
		{"no threshold", 10, 0, 0},
	}
	for _, tc := range cases {
		if got := WarningBand(tc.daysLeft, tc.threshold); got != tc.want {
			t.Errorf("%s: WarningBand(%d, %d) = %d, want %d", tc.name, tc.daysLeft, tc.threshold, got, tc.want)
		}
	}
}
