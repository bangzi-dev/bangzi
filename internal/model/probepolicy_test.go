package model

import "testing"

func TestParseProbePolicy(t *testing.T) {
	cases := []struct {
		in     string
		policy ProbePolicy
		quorum int
		bad    bool
	}{
		{"", PolicyAny, 0, false},
		{"any", PolicyAny, 0, false},
		{" all ", PolicyAll, 0, false},
		{"quorum:2", "quorum", 2, false},
		{"quorum:3", "quorum", 3, false},
		{"quorum:1", "", 0, true},
		{"quorum:x", "", 0, true},
		{"most", "", 0, true},
	}
	for _, tc := range cases {
		policy, quorum, err := ParseProbePolicy(tc.in)
		if tc.bad {
			if err == nil {
				t.Errorf("%q should be rejected", tc.in)
			}
			continue
		}
		if err != nil || policy != tc.policy || quorum != tc.quorum {
			t.Errorf("%q = %q,%d,%v; want %q,%d", tc.in, policy, quorum, err, tc.policy, tc.quorum)
		}
	}
}

func TestVerdictCombinesLocations(t *testing.T) {
	probes := []string{"a", "b", "c"}
	down := func(ids ...string) []MonitorState {
		var out []MonitorState
		for _, id := range ids {
			out = append(out, MonitorState{ProbeID: id, Status: StatusDown})
		}
		return out
	}
	up := func(ids ...string) []MonitorState {
		var out []MonitorState
		for _, id := range ids {
			out = append(out, MonitorState{ProbeID: id, Status: StatusUp})
		}
		return out
	}
	states := func(groups ...[]MonitorState) []MonitorState {
		var out []MonitorState
		for _, g := range groups {
			out = append(out, g...)
		}
		return out
	}

	cases := []struct {
		name   string
		states []MonitorState
		policy ProbePolicy
		quorum int
		want   MonitorStatus
	}{
		{"any with one failure", down("a"), PolicyAny, 0, StatusDown},
		{"any with silence", states(up("a")), PolicyAny, 0, StatusPending},
		{"all down", down("a", "b", "c"), PolicyAll, 0, StatusDown},
		{"all with one up", states(down("a", "b"), up("c")), PolicyAll, 0, StatusUp},
		{"all with silence is pending", states(up("a")), PolicyAll, 0, StatusPending},
		{"quorum met", down("a", "b"), "quorum", 2, StatusDown},
		{"quorum not met", states(down("a"), up("b")), "quorum", 2, StatusUp},
		{"quorum with silence is pending", states(down("a")), "quorum", 2, StatusPending},
	}
	for _, tc := range cases {
		if got := Verdict(tc.states, probes, tc.policy, tc.quorum); got != tc.want {
			t.Errorf("%s: Verdict = %s, want %s", tc.name, got, tc.want)
		}
	}
	if got := Verdict(nil, nil, PolicyAny, 0); got != StatusPending {
		t.Errorf("a monitor with no locations is pending, got %s", got)
	}
	// A quorum larger than the number of locations cannot be reached, so it means
	// all of them; with one location that is the same as any policy.
	if got := Verdict(down("a"), []string{"a"}, "quorum", 3); got != StatusDown {
		t.Errorf("one location under quorum:3 = %s, want down", got)
	}
}
