package update

import "testing"

// HasUpdate is the one decision the console acts on, so the cases that matter
// are the ones where "newer" is not the same as "different".
func TestHasUpdate(t *testing.T) {
	cases := []struct {
		name    string
		current string
		latest  string
		want    bool
	}{
		{"newer patch", "0.0.1", "0.0.2", true},
		{"newer minor", "0.0.1", "0.1.0", true},
		{"newer major", "0.9.9", "1.0.0", true},
		{"same", "0.0.1", "0.0.1", false},
		{"older upstream", "1.0.0", "0.9.9", false},
		{"pre-release of the same version", "0.1.0", "0.1.0-rc.1", false},
		{"release beats its own pre-release", "0.1.0-rc.1", "0.1.0", true},
		// A source build has no comparable version: reporting an update from
		// "dev" to some release would nag every developer forever.
		{"source build", "dev", "9.9.9", false},
		{"empty current", "", "9.9.9", false},
		{"unparsable current", "2026-01-02-gitabc", "9.9.9", false},
		{"unparsable latest", "0.0.1", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := HasUpdate(tc.current, tc.latest); got != tc.want {
				t.Errorf("HasUpdate(%q, %q) = %v, want %v", tc.current, tc.latest, got, tc.want)
			}
		})
	}
}
