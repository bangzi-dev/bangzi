package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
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
}

// NewProbeService builds the service.
func NewProbeService(st *store.Store) *ProbeService {
	return &ProbeService{store: st}
}

// probeStatsWindow is the look-back for the per-probe check aggregates in a
// summary. 24h matches the monitor cards and stays inside the raw
// check_results retention for any sane retention setting; days retention
// already rolled up are not folded in (see store.AvailabilityForMonitor).
const probeStatsWindow = 24 * time.Hour

// List returns every registered probe with its observation summary.
func (s *ProbeService) List(ctx context.Context) ([]model.ProbeSummary, error) {
	probes, err := s.store.ListProbes(ctx)
	if err != nil {
		return nil, err
	}
	return s.summaries(ctx, probes)
}

// summaries enriches probes with assigned-monitor counts, current per-probe
// states and the last window of reported checks. States left behind by a
// monitor that no longer names the probe are ignored, matching the verdict
// and dashboard reads.
func (s *ProbeService) summaries(ctx context.Context, probes []model.Probe) ([]model.ProbeSummary, error) {
	monitors, err := s.store.ListMonitors(ctx)
	if err != nil {
		return nil, err
	}
	states, err := s.store.ListMonitorStates(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	points, err := s.store.UptimeSummary(ctx, now.Add(-probeStatsWindow), now)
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
	type windowAgg struct {
		total, ok       int
		latencyWeighted float64
		latencyChecks   int
	}
	byProbe := map[string]*windowAgg{}
	for _, point := range points {
		agg := byProbe[point.ProbeID]
		if agg == nil {
			agg = &windowAgg{}
			byProbe[point.ProbeID] = agg
		}
		agg.total += point.Total
		agg.ok += point.OK
		if point.AvgLatencyMs != nil && point.Total > 0 {
			// The per-monitor average has no latency denominator of its own,
			// so checks are the only weight available. Close enough for a
			// fleet overview; the monitor detail page keeps exact series.
			agg.latencyWeighted += *point.AvgLatencyMs * float64(point.Total)
			agg.latencyChecks += point.Total
		}
	}

	out := make([]model.ProbeSummary, 0, len(probes))
	for _, probe := range probes {
		summary := model.ProbeSummary{Probe: probe}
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
			summary.Checks24h = agg.total
			summary.OK24h = agg.ok
			if agg.total > 0 {
				rate := float64(agg.ok) / float64(agg.total)
				summary.SuccessRate24h = &rate
			}
			if agg.latencyChecks > 0 {
				avg := agg.latencyWeighted / float64(agg.latencyChecks)
				summary.AvgLatencyMs24h = &avg
			}
		}
		out = append(out, summary)
	}
	return out, nil
}

// Detail returns one probe summary plus every monitor assigned to it, with
// the state this probe last reported for each.
func (s *ProbeService) Detail(ctx context.Context, id string) (model.ProbeDetail, error) {
	record, err := s.store.GetProbe(ctx, id)
	if err != nil {
		return model.ProbeDetail{}, err
	}
	summaries, err := s.summaries(ctx, []model.Probe{record.Probe})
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
		}
		detail.Monitors = append(detail.Monitors, entry)
	}
	return detail, nil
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
