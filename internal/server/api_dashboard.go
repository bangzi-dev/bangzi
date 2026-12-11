package server

import (
	"net/http"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
)

// monitorCard is a monitor plus the derived figures the overview needs.
type monitorCard struct {
	monitorView
	States        []model.MonitorState `json:"states"`
	Uptime24h     float64              `json:"uptime24h"`
	AvgLatency24h *float64             `json:"avgLatency24h,omitempty"`
}

type dashboardResponse struct {
	Monitors []monitorCard `json:"monitors"`
	// Incidents are the most recent ones, open or resolved, so the overview can
	// show what just recovered as well as what is still down.
	Incidents []model.Incident `json:"incidents"`
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	monitors, err := s.deps.Store.ListMonitors(ctx)
	if err != nil {
		writeStoreError(w, err, "monitors")
		return
	}
	states, err := s.deps.Store.ListMonitorStates(ctx)
	if err != nil {
		writeStoreError(w, err, "monitor states")
		return
	}
	to := time.Now().UTC()
	from := to.Add(-24 * time.Hour)
	points, err := s.deps.Store.UptimeSummary(ctx, from, to)
	if err != nil {
		writeStoreError(w, err, "uptime")
		return
	}
	incidents, err := s.deps.Store.ListRecentIncidents(ctx, 50)
	if err != nil {
		writeStoreError(w, err, "incidents")
		return
	}

	statesByMonitor := make(map[int64][]model.MonitorState, len(monitors))
	for _, st := range states {
		statesByMonitor[st.MonitorID] = append(statesByMonitor[st.MonitorID], st)
	}

	type uptimeKey struct {
		monitorID int64
		probeID   string
	}
	uptime := make(map[uptimeKey]struct {
		total int
		ok    int
		avg   *float64
	}, len(points))
	for _, p := range points {
		uptime[uptimeKey{p.MonitorID, p.ProbeID}] = struct {
			total int
			ok    int
			avg   *float64
		}{p.Total, p.OK, p.AvgLatencyMs}
	}

	cards := make([]monitorCard, 0, len(monitors))
	for _, m := range monitors {
		// Only the locations the monitor is attached to count — the same set
		// the uptime sums below (and the backend verdict) use. A state left
		// behind by a location that was detached or deleted must not hold the
		// card down or degraded forever.
		bound := make(map[string]struct{}, len(m.ProbeIDs))
		for _, probeID := range m.ProbeIDs {
			bound[probeID] = struct{}{}
		}
		states := make([]model.MonitorState, 0, len(statesByMonitor[m.ID]))
		for _, st := range statesByMonitor[m.ID] {
			if _, ok := bound[st.ProbeID]; ok {
				states = append(states, st)
			}
		}
		card := monitorCard{
			monitorView: s.monitorView(ctx, m),
			States:      states,
		}
		var total, ok int
		var latencySum float64
		var latencyCount int
		for _, probeID := range m.ProbeIDs {
			point, present := uptime[uptimeKey{m.ID, probeID}]
			if !present {
				continue
			}
			total += point.total
			ok += point.ok
			if point.avg != nil {
				latencySum += *point.avg * float64(point.total)
				latencyCount += point.total
			}
		}
		if total > 0 {
			card.Uptime24h = float64(ok) / float64(total)
			if latencyCount > 0 {
				avg := latencySum / float64(latencyCount)
				card.AvgLatency24h = &avg
			}
		}
		cards = append(cards, card)
	}

	if incidents == nil {
		incidents = []model.Incident{}
	}
	writeJSON(w, http.StatusOK, dashboardResponse{Monitors: cards, Incidents: incidents})
}
