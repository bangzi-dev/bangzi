package model

import (
	"fmt"
	"strconv"
	"strings"
)

// ProbePolicy is how the locations of one monitor combine into a verdict.
type ProbePolicy string

const (
	// PolicyAny keeps every location independent: one alert per location.
	PolicyAny ProbePolicy = "any"
	// PolicyAll opens when every enabled location is down.
	PolicyAll ProbePolicy = "all"
)

// ParseProbePolicy validates the stored form. "quorum:N" needs N to be at least
// two: a quorum of one is "any" with extra steps.
func ParseProbePolicy(value string) (ProbePolicy, int, error) {
	trimmed := strings.ToLower(strings.TrimSpace(value))
	switch trimmed {
	case "", string(PolicyAny):
		return PolicyAny, 0, nil
	case string(PolicyAll):
		return PolicyAll, 0, nil
	}
	if rest, ok := strings.CutPrefix(trimmed, "quorum:"); ok {
		n, err := strconv.Atoi(strings.TrimSpace(rest))
		if err != nil || n < 2 {
			return "", 0, fmt.Errorf("probePolicy %q must be quorum:N with N of at least 2", value)
		}
		return "quorum", n, nil
	}
	return "", 0, fmt.Errorf("probePolicy %q must be any, all or quorum:N", value)
}

// Verdict combines the states of the monitor's locations into one status.
// A location that has never reported makes the answer pending rather than down:
// silence is not a failure.
func Verdict(states []MonitorState, probes []string, policy ProbePolicy, quorum int) MonitorStatus {
	if len(probes) == 0 {
		return StatusPending
	}
	byProbe := make(map[string]MonitorState, len(states))
	for _, st := range states {
		byProbe[st.ProbeID] = st
	}

	down, up, pending := 0, 0, 0
	for _, id := range probes {
		st, ok := byProbe[id]
		switch {
		case !ok || st.Status == StatusPending:
			pending++
		case st.Status == StatusDown:
			down++
		default:
			up++
		}
	}

	switch policy {
	case PolicyAll:
		if pending > 0 {
			return StatusPending
		}
		if down == len(probes) {
			return StatusDown
		}
		return StatusUp
	case "quorum":
		// A quorum larger than the number of locations would never be reached;
		// it means "all of them", which is also what one location behaves like.
		if quorum > len(probes) {
			quorum = len(probes)
		}
		if quorum > 0 && down >= quorum {
			return StatusDown
		}
		// Not enough locations have failed: either the monitor is up, or there
		// is still not enough information to tell.
		if up > 0 {
			return StatusUp
		}
		return StatusPending
	default: // any
		if down > 0 {
			return StatusDown
		}
		if pending > 0 {
			return StatusPending
		}
		return StatusUp
	}
}
