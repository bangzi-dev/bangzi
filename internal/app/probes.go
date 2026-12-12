package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/probe"
	"github.com/bangzi-dev/bangzi/internal/server"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// ProbeService manages remote probe registrations.
type ProbeService struct {
	store *store.Store
	// serverVersion is the running server's build version, compared against
	// each probe's reported version to flag pending upgrades. Empty disables
	// the comparison (everyone reads as current).
	serverVersion string
}

// NewProbeService builds the service.
func NewProbeService(st *store.Store, serverVersion string) *ProbeService {
	return &ProbeService{store: st, serverVersion: serverVersion}
}

// probeWindow is one named look-back for probe check aggregates. Longer
// windows reach past the raw check_results retention into the daily rollup;
// summaries combine both so the number does not cliff-drop at retention.
type probeWindow struct {
	name string
	dur  time.Duration
}

func parseProbeWindow(value string) (probeWindow, error) {
	switch value {
	case "", "24h":
		return probeWindow{name: "24h", dur: 24 * time.Hour}, nil
	case "7d":
		return probeWindow{name: "7d", dur: 7 * 24 * time.Hour}, nil
	case "30d":
		return probeWindow{name: "30d", dur: 30 * 24 * time.Hour}, nil
	default:
		return probeWindow{}, fmt.Errorf("window %q must be 24h, 7d or 30d", value)
	}
}

// List returns every registered probe with its observation summary over the
// requested window ("24h" by default).
func (s *ProbeService) List(ctx context.Context, window string) ([]model.ProbeSummary, error) {
	win, err := parseProbeWindow(window)
	if err != nil {
		return nil, err
	}
	probes, err := s.store.ListProbes(ctx)
	if err != nil {
		return nil, err
	}
	return s.summaries(ctx, probes, win)
}

// summaries enriches probes with assigned-monitor counts, current per-probe
// states and the checks they reported in the window. States left behind by a
// monitor that no longer names the probe are ignored, matching the verdict
// and dashboard reads.
func (s *ProbeService) summaries(ctx context.Context, probes []model.Probe, win probeWindow) ([]model.ProbeSummary, error) {
	monitors, err := s.store.ListMonitors(ctx)
	if err != nil {
		return nil, err
	}
	states, err := s.store.ListMonitorStates(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	from := now.Add(-win.dur)
	rawTotals, err := s.store.ProbeRawTotals(ctx, from, now)
	if err != nil {
		return nil, err
	}
	rollupTotals, err := s.store.ProbeRollupTotals(ctx, from, now)
	if err != nil {
		return nil, err
	}

	stateByProbe := make(map[string]map[int64]model.MonitorState, len(probes))
	for _, state := range states {
		byMonitor := stateByProbe[state.ProbeID]
		if byMonitor == nil {
			byMonitor = map[int64]model.MonitorState{}
			stateByProbe[state.ProbeID] = byMonitor
		}
		byMonitor[state.MonitorID] = state
	}
	// Averages carry no latency denominator once rolled up, so segments
	// re-weight by their totals. Close enough for a fleet overview; the
	// monitor detail page keeps exact series.
	type windowAgg struct {
		total, ok       int
		latencyWeighted float64
		latencyChecks   int
	}
	byProbe := map[string]*windowAgg{}
	addTotals := func(totals []store.ProbeWindowTotal) {
		for _, total := range totals {
			agg := byProbe[total.ProbeID]
			if agg == nil {
				agg = &windowAgg{}
				byProbe[total.ProbeID] = agg
			}
			agg.total += total.Total
			agg.ok += total.OK
			if total.AvgLatencyMs != nil && total.Total > 0 {
				agg.latencyWeighted += *total.AvgLatencyMs * float64(total.Total)
				agg.latencyChecks += total.Total
			}
		}
	}
	addTotals(rawTotals)
	addTotals(rollupTotals)

	out := make([]model.ProbeSummary, 0, len(probes))
	for _, probe := range probes {
		summary := model.ProbeSummary{
			Probe:    probe,
			Window:   win.name,
			Outdated: s.serverVersion != "" && probe.Version != "" && probe.Version != s.serverVersion,
		}
		for _, monitor := range monitors {
			if !slices.Contains(monitor.ProbeIDs, probe.ID) {
				continue
			}
			summary.AssignedMonitors++
			state, ok := stateByProbe[probe.ID][monitor.ID]
			if !ok {
				continue
			}
			switch state.Status {
			case model.StatusUp:
				summary.UpMonitors++
			case model.StatusDown:
				summary.DownMonitors++
			}
			if state.LastCheckAt != nil && (summary.LastResultAt == nil || state.LastCheckAt.After(*summary.LastResultAt)) {
				at := *state.LastCheckAt
				summary.LastResultAt = &at
			}
		}
		if agg := byProbe[probe.ID]; agg != nil {
			summary.Checks = agg.total
			summary.OK = agg.ok
			if agg.total > 0 {
				rate := float64(agg.ok) / float64(agg.total)
				summary.SuccessRate = &rate
			}
			if agg.latencyChecks > 0 {
				avg := agg.latencyWeighted / float64(agg.latencyChecks)
				summary.AvgLatencyMs = &avg
			}
		}
		out = append(out, summary)
	}
	return out, nil
}

// Detail returns one probe summary over the requested window plus every
// monitor assigned to it, with the state this probe last reported for each.
func (s *ProbeService) Detail(ctx context.Context, id string, window string) (model.ProbeDetail, error) {
	win, err := parseProbeWindow(window)
	if err != nil {
		return model.ProbeDetail{}, err
	}
	record, err := s.store.GetProbe(ctx, id)
	if err != nil {
		return model.ProbeDetail{}, err
	}
	summaries, err := s.summaries(ctx, []model.Probe{record.Probe}, win)
	if err != nil {
		return model.ProbeDetail{}, err
	}
	monitors, err := s.store.ListMonitors(ctx)
	if err != nil {
		return model.ProbeDetail{}, err
	}
	states, err := s.store.ListMonitorStatesForMonitors(ctx, monitorIDs(monitors))
	if err != nil {
		return model.ProbeDetail{}, err
	}
	stateByMonitor := make(map[int64]model.MonitorState, len(states))
	for _, state := range states {
		if state.ProbeID == id {
			stateByMonitor[state.MonitorID] = state
		}
	}
	detail := model.ProbeDetail{ProbeSummary: summaries[0], Monitors: []model.ProbeMonitor{}}
	for _, monitor := range monitors {
		if !slices.Contains(monitor.ProbeIDs, id) {
			continue
		}
		entry := model.ProbeMonitor{
			MonitorID: monitor.ID,
			Name:      monitor.Name,
			Enabled:   monitor.Enabled,
			Status:    model.StatusPending,
		}
		if state, ok := stateByMonitor[monitor.ID]; ok {
			entry.Status = state.Status
			entry.LastCheckAt = state.LastCheckAt
			entry.LastLatencyMs = state.LastLatencyMs
			entry.LastMessage = state.LastMessage
			if state.Status == model.StatusDown {
				// How long this outage has already lasted lives on the open
				// incident, not the rolling state. A down state without one
				// (seeded or legacy rows) simply has no start to show.
				incident, err := s.store.GetOpenIncident(ctx, monitor.ID, id)
				switch {
				case err == nil:
					started := incident.StartedAt
					entry.DownSince = &started
				case errors.Is(err, store.ErrNotFound):
				default:
					return model.ProbeDetail{}, err
				}
			}
		}
		detail.Monitors = append(detail.Monitors, entry)
	}
	return detail, nil
}

// Trend returns one probe's check volume over the window: hourly buckets
// for 24h, daily buckets (raw merged with rolled-up days) for longer
// windows. Points are contiguous and zero-filled so chart gaps read as
// silence, not missing data.
func (s *ProbeService) Trend(ctx context.Context, id string, window string) (model.ProbeTrend, error) {
	win, err := parseProbeWindow(window)
	if err != nil {
		return model.ProbeTrend{}, err
	}
	if _, err := s.store.GetProbe(ctx, id); err != nil {
		return model.ProbeTrend{}, err
	}

	now := time.Now().UTC()
	from := now.Add(-win.dur)
	if win.dur <= 24*time.Hour {
		const bucketSec = 3600
		points, err := s.store.ProbeCheckBuckets(ctx, id, from, now, bucketSec)
		if err != nil {
			return model.ProbeTrend{}, err
		}
		byStart := make(map[int64]model.ProbeTrendPoint, len(points))
		for _, point := range points {
			byStart[point.Start.Unix()] = point
		}
		filled := make([]model.ProbeTrendPoint, 0, int(win.dur.Hours())+1)
		first := floorToBucket(from.Unix(), bucketSec)
		for start := first; start < now.Unix(); start += bucketSec {
			if point, ok := byStart[start]; ok {
				filled = append(filled, point)
			} else {
				filled = append(filled, model.ProbeTrendPoint{Start: time.Unix(start, 0).UTC()})
			}
		}
		return model.ProbeTrend{ProbeID: id, Window: win.name, Bucket: "hour", Points: filled}, nil
	}

	points, err := s.store.ProbeDailyPoints(ctx, id, from, now)
	if err != nil {
		return model.ProbeTrend{}, err
	}
	byDay := make(map[string]model.ProbeTrendPoint, len(points))
	for _, point := range points {
		byDay[point.Start.Format("2006-01-02")] = point
	}
	// A 7d window touches 8 calendar days (both ends are partial), so fill
	// from the window's first day through today rather than a fixed count.
	filled := make([]model.ProbeTrendPoint, 0, int(win.dur.Hours())/24+1)
	startDay := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	for day := startDay; !day.After(today); day = day.AddDate(0, 0, 1) {
		if point, ok := byDay[day.Format("2006-01-02")]; ok {
			filled = append(filled, point)
		} else {
			filled = append(filled, model.ProbeTrendPoint{Start: day})
		}
	}
	return model.ProbeTrend{ProbeID: id, Window: win.name, Bucket: "day", Points: filled}, nil
}

func floorToBucket(unixSec, bucketSec int64) int64 {
	rem := unixSec % bucketSec
	if rem < 0 {
		rem += bucketSec
	}
	return unixSec - rem
}

func monitorIDs(monitors []model.Monitor) []int64 {
	ids := make([]int64, 0, len(monitors))
	for _, monitor := range monitors {
		ids = append(ids, monitor.ID)
	}
	return ids
}

// Update changes the editable fields of a probe. A nil field leaves the
// stored value alone; the token, id and reported version are never touched,
// so an edit cannot strand a deployed probe.
func (s *ProbeService) Update(ctx context.Context, id string, name, location *string, enabled *bool) (model.Probe, error) {
	current, err := s.store.GetProbe(ctx, id)
	if err != nil {
		return model.Probe{}, err
	}
	updated := current.Probe
	if name != nil {
		updated.Name = *name
	}
	if location != nil {
		updated.Location = *location
	}
	if enabled != nil {
		updated.Enabled = *enabled
	}
	if err := s.store.UpdateProbe(ctx, updated); err != nil {
		return model.Probe{}, err
	}
	record, err := s.store.GetProbe(ctx, id)
	if err != nil {
		return model.Probe{}, err
	}
	return record.Probe, nil
}

// Register creates a probe and returns its token exactly once. Only the hash
// is stored, so a lost token means registering the probe again.
func (s *ProbeService) Register(ctx context.Context, name, location string) (model.Probe, string, error) {
	token, err := newToken()
	if err != nil {
		return model.Probe{}, "", err
	}
	id, err := newProbeID()
	if err != nil {
		return model.Probe{}, "", err
	}

	record := store.Probe{
		Probe: model.Probe{
			ID:              id,
			Name:            name,
			Location:        location,
			ProtocolVersion: probe.ProtocolVersion,
			Enabled:         true,
		},
		TokenHash: probe.HashToken(token),
	}
	if err := s.store.CreateProbe(ctx, record); err != nil {
		return model.Probe{}, "", err
	}

	created, err := s.store.GetProbe(ctx, id)
	if err != nil {
		return model.Probe{}, "", err
	}
	return created.Probe, token, nil
}

// Remove deletes a probe registration.
func (s *ProbeService) Remove(ctx context.Context, id string) error {
	if _, err := s.store.GetProbe(ctx, id); err != nil {
		return err
	}
	return s.store.DeleteProbe(ctx, id)
}

func newToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate probe token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func newProbeID() (string, error) {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate probe id: %w", err)
	}
	return "probe-" + hex.EncodeToString(buf), nil
}

var _ server.ProbeService = (*ProbeService)(nil)
