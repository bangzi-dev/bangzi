package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/scheduler"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// monitorInput is the writable part of a monitor.
type monitorInput struct {
	Name             string            `json:"name"`
	Kind             model.MonitorKind `json:"kind"`
	PluginID         string            `json:"pluginId"`
	Target           string            `json:"target"`
	Config           json.RawMessage   `json:"config"`
	IntervalSec      int               `json:"intervalSec"`
	TimeoutSec       int               `json:"timeoutSec"`
	Retries          int               `json:"retries"`
	RetryIntervalSec int               `json:"retryIntervalSec"`
	RemindAfterMin   int               `json:"remindAfterMin"`
	ProbePolicy      string            `json:"probePolicy"`
	ChannelIDs       []int64           `json:"channelIds"`
	ProbeIDs         []string          `json:"probeIds"`
	Tags             []string          `json:"tags"`
	Enabled          *bool             `json:"enabled"`
}

func (in monitorInput) toModel() model.Monitor {
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	probeIDs := in.ProbeIDs
	if len(probeIDs) == 0 {
		probeIDs = []string{model.LocalProbeID}
	}
	return model.Monitor{
		Name:             strings.TrimSpace(in.Name),
		Kind:             in.Kind,
		PluginID:         in.PluginID,
		Target:           strings.TrimSpace(in.Target),
		Config:           in.Config,
		IntervalSec:      in.IntervalSec,
		TimeoutSec:       in.TimeoutSec,
		Retries:          in.Retries,
		RetryIntervalSec: in.RetryIntervalSec,
		RemindAfterMin:   in.RemindAfterMin,
		ProbePolicy:      normalizeProbePolicy(in.ProbePolicy),
		ChannelIDs:       in.ChannelIDs,
		ProbeIDs:         probeIDs,
		Tags:             in.Tags,
		Enabled:          enabled,
	}
}

func (s *Server) handleListMonitors(w http.ResponseWriter, r *http.Request) {
	monitors, err := s.deps.Store.ListMonitors(r.Context())
	if err != nil {
		writeStoreError(w, err, "monitors")
		return
	}
	out := make([]monitorView, 0, len(monitors))
	for _, m := range monitors {
		out = append(out, s.monitorView(r.Context(), m))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetMonitor(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	monitor, err := s.deps.Store.GetMonitor(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "monitor")
		return
	}
	writeJSON(w, http.StatusOK, s.monitorView(r.Context(), monitor))
}

func (s *Server) handleCreateMonitor(w http.ResponseWriter, r *http.Request) {
	var body monitorInput
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	monitor := body.toModel()
	if monitor.Kind == model.KindPush && monitor.Target == "" {
		monitor.Target = newPushToken()
	}

	public, write, err := splitSecrets(monitor.Config, s.secretPaths(r.Context(), monitor.PluginID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	full, err := s.fullConfig(r.Context(), store.SecretOwnerMonitor, 0, public, write)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	monitor.Config = full
	if err := s.validateMonitor(r, monitor); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	monitor.Config = public

	id, err := s.deps.Store.CreateMonitor(r.Context(), monitor)
	if err != nil {
		writeStoreError(w, err, "monitor")
		return
	}
	if err := s.applySecrets(r.Context(), store.SecretOwnerMonitor, id, write); err != nil {
		writeStoreError(w, err, "monitor")
		return
	}
	created, err := s.deps.Store.GetMonitor(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "monitor")
		return
	}
	s.reloadScheduler(r)
	writeJSON(w, http.StatusCreated, s.monitorView(r.Context(), created))
}

func (s *Server) handleUpdateMonitor(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	existing, err := s.deps.Store.GetMonitor(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "monitor")
		return
	}

	var body monitorInput
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	monitor := body.toModel()
	monitor.ID = id
	monitor.CreatedAt = existing.CreatedAt
	// A push token is the monitor's address; regenerating it on every save
	// would break callers already configured against it.
	if monitor.Kind == model.KindPush && monitor.Target == "" {
		monitor.Target = existing.Target
	}

	public, write, err := splitSecrets(monitor.Config, s.secretPaths(r.Context(), monitor.PluginID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	full, err := s.fullConfig(r.Context(), store.SecretOwnerMonitor, id, public, write)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	monitor.Config = full
	if err := s.validateMonitor(r, monitor); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	monitor.Config = public

	if err := s.deps.Store.UpdateMonitor(r.Context(), monitor); err != nil {
		writeStoreError(w, err, "monitor")
		return
	}
	if err := s.applySecrets(r.Context(), store.SecretOwnerMonitor, id, write); err != nil {
		writeStoreError(w, err, "monitor")
		return
	}
	updated, err := s.deps.Store.GetMonitor(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "monitor")
		return
	}
	s.reloadScheduler(r)
	writeJSON(w, http.StatusOK, s.monitorView(r.Context(), updated))
}

func (s *Server) handleSetMonitorEnabled(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.deps.Store.SetMonitorEnabled(r.Context(), id, body.Enabled); err != nil {
		writeStoreError(w, err, "monitor")
		return
	}
	monitor, err := s.deps.Store.GetMonitor(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "monitor")
		return
	}
	s.reloadScheduler(r)
	writeJSON(w, http.StatusOK, s.monitorView(r.Context(), monitor))
}

func (s *Server) handleDeleteMonitor(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.deps.Store.GetMonitor(r.Context(), id); err != nil {
		writeStoreError(w, err, "monitor")
		return
	}
	if err := s.deps.Store.DeleteMonitor(r.Context(), id); err != nil {
		writeStoreError(w, err, "monitor")
		return
	}
	s.reloadScheduler(r)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTriggerCheck(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.deps.Scheduler == nil {
		writeError(w, http.StatusNotImplemented, "scheduler is not available in this build")
		return
	}
	if err := s.deps.Scheduler.TriggerNow(r.Context(), id); err != nil {
		if errors.Is(err, scheduler.ErrNotAssignedLocally) {
			writeError(w, http.StatusConflict, "this monitor is not checked from the local location")
			return
		}
		if errors.Is(err, model.ErrCheckNotPerformed) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeStoreError(w, err, "monitor")
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// monitorTestInput is a monitor draft plus, when editing, the id whose
// stored secrets a blank secret field keeps.
type monitorTestInput struct {
	monitorInput
	ID int64 `json:"id"`
}

// handleTestMonitor runs one check against an unsaved monitor draft from
// this server and returns the outcome. Nothing is stored and no alert is
// sent; validation and secret handling mirror create/update so the result
// is the one saving the draft would produce.
func (s *Server) handleTestMonitor(w http.ResponseWriter, r *http.Request) {
	if s.deps.Scheduler == nil {
		writeError(w, http.StatusNotImplemented, "scheduler is not available in this build")
		return
	}
	var body monitorTestInput
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	monitor := body.toModel()
	monitor.ID = body.ID
	if monitor.Kind == model.KindPush {
		writeError(w, http.StatusBadRequest, "push monitors are checked by incoming heartbeats, not from the server")
		return
	}
	public, write, err := splitSecrets(monitor.Config, s.secretPaths(r.Context(), monitor.PluginID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	full, err := s.fullConfig(r.Context(), store.SecretOwnerMonitor, monitor.ID, public, write)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	monitor.Config = full
	if err := s.validateMonitor(r, monitor); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	outcome, err := s.deps.Scheduler.TestCheck(r.Context(), monitor)
	if err != nil {
		if errors.Is(err, model.ErrCheckNotPerformed) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, outcome)
}

func (s *Server) handleMonitorResults(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	from, to := timeWindow(r)
	probeID := queryString(r, "probeId", model.LocalProbeID)
	limit := queryInt(r, "limit", 500)

	results, err := s.deps.Store.ListCheckResults(r.Context(), id, probeID, from, to, int64(limit))
	if err != nil {
		writeStoreError(w, err, "check results")
		return
	}
	writeJSON(w, http.StatusOK, results)
}

func (s *Server) handleMonitorSeries(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	from, to := timeWindow(r)
	probeID := queryString(r, "probeId", model.LocalProbeID)
	bucketSec := int64(queryInt(r, "bucketSec", autoBucketSec(from, to)))

	buckets, err := s.deps.Store.LatencySeries(r.Context(), id, probeID, from, to, bucketSec)
	if err != nil {
		writeStoreError(w, err, "series")
		return
	}
	writeJSON(w, http.StatusOK, buckets)
}

func (s *Server) handleMonitorIncidents(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	limit := queryInt(r, "limit", 50)
	incidents, err := s.deps.Store.ListIncidents(r.Context(), id, int64(limit))
	if err != nil {
		writeStoreError(w, err, "incidents")
		return
	}
	writeJSON(w, http.StatusOK, incidents)
}

// availabilityRow is one line of the availability table.
type availabilityRow struct {
	Key                string    `json:"key"`
	From               time.Time `json:"from"`
	To                 time.Time `json:"to"`
	Total              int       `json:"total"`
	OK                 int       `json:"ok"`
	Availability       float64   `json:"availability"`
	DowntimeSec        int64     `json:"downtimeSec"`
	Incidents          int       `json:"incidents"`
	LongestIncidentSec *int64    `json:"longestIncidentSec,omitempty"`
	AvgIncidentSec     *int64    `json:"avgIncidentSec,omitempty"`
}

type availabilityResponse struct {
	GeneratedAt time.Time         `json:"generatedAt"`
	ProbeID     string            `json:"probeId"`
	Rows        []availabilityRow `json:"rows"`
	Custom      *availabilityRow  `json:"custom,omitempty"`
}

// handleMonitorAvailability answers every row of the availability table at
// once, so all of them share one "now".
func (s *Server) handleMonitorAvailability(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	monitor, err := s.deps.Store.GetMonitor(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "monitor")
		return
	}
	probeID := queryString(r, "probeId", model.LocalProbeID)
	now := time.Now().UTC()

	// The oldest stored result bounds "all time": retention prunes history, so
	// the creation date would claim a window that no longer has any data.
	allFrom, err := s.deps.Store.FirstCheckResultAt(r.Context(), id, probeID)
	if err != nil {
		writeStoreError(w, err, "check results")
		return
	}
	if allFrom.IsZero() {
		allFrom = monitor.CreatedAt
	}

	windows := []struct {
		key  string
		from time.Time
	}{
		{"today", now.Truncate(24 * time.Hour)},
		{"7d", now.AddDate(0, 0, -7)},
		{"30d", now.AddDate(0, 0, -30)},
		{"365d", now.AddDate(0, 0, -365)},
		{"all", allFrom},
	}

	response := availabilityResponse{GeneratedAt: now, ProbeID: probeID, Rows: make([]availabilityRow, 0, len(windows))}
	for _, window := range windows {
		row, err := s.availabilityRow(r.Context(), window.key, id, probeID, window.from, now)
		if err != nil {
			writeStoreError(w, err, "availability")
			return
		}
		response.Rows = append(response.Rows, row)
	}

	query := r.URL.Query()
	if query.Get("from") != "" || query.Get("to") != "" {
		from, err := time.Parse(time.RFC3339, query.Get("from"))
		if err != nil {
			writeError(w, http.StatusBadRequest, "from must be an RFC 3339 timestamp")
			return
		}
		to, err := time.Parse(time.RFC3339, query.Get("to"))
		if err != nil {
			writeError(w, http.StatusBadRequest, "to must be an RFC 3339 timestamp")
			return
		}
		if !from.Before(to) {
			writeError(w, http.StatusBadRequest, "from must be before to")
			return
		}
		row, err := s.availabilityRow(r.Context(), "custom", id, probeID, from.UTC(), to.UTC())
		if err != nil {
			writeStoreError(w, err, "availability")
			return
		}
		response.Custom = &row
	}

	writeJSON(w, http.StatusOK, response)
}

func (s *Server) availabilityRow(ctx context.Context, key string, monitorID int64, probeID string, from, to time.Time) (availabilityRow, error) {
	point, err := s.deps.Store.AvailabilityForMonitor(ctx, monitorID, probeID, from, to)
	if err != nil {
		return availabilityRow{}, err
	}
	incidents, err := s.deps.Store.ListIncidentsInWindow(ctx, monitorID, probeID, from, to)
	if err != nil {
		return availabilityRow{}, err
	}
	stats := store.SummarizeIncidents(incidents, from, to)
	return availabilityRow{
		Key:                key,
		From:               from,
		To:                 to,
		Total:              point.Total,
		OK:                 point.OK,
		Availability:       point.Ratio(),
		DowntimeSec:        stats.DowntimeSec,
		Incidents:          stats.Count,
		LongestIncidentSec: stats.LongestSec,
		AvgIncidentSec:     stats.AvgSec,
	}, nil
}

// handleTestMonitorAlert delivers a test event carrying the monitor's own
// details to every channel it subscribes to.
func (s *Server) handleTestMonitorAlert(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	monitor, err := s.deps.Store.GetMonitor(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "monitor")
		return
	}
	if s.deps.Dispatcher == nil {
		writeError(w, http.StatusNotImplemented, "notifications are not available in this build")
		return
	}
	if len(monitor.ChannelIDs) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "message": "this monitor has no notification channels"})
		return
	}
	event := model.Event{
		Type: model.EventTest,
		Monitor: model.EventMonitor{
			ID:   monitor.ID,
			Name: monitor.Name,
			URL:  monitor.Target,
			Kind: monitor.Kind,
		},
		Check:      model.EventCheck{Status: "test"},
		OccurredAt: time.Now().UTC(),
	}
	outcomes, err := s.deps.Dispatcher.SendTestEvent(r.Context(), monitor.ChannelIDs, event)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "message": err.Error()})
		return
	}
	delivered := 0
	for _, outcome := range outcomes {
		if outcome.OK {
			delivered++
		}
	}
	message := fmt.Sprintf("test alert delivered to %d of %d channels", delivered, len(outcomes))
	if delivered == 0 {
		message = "no channel accepted the test alert"
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": delivered == len(outcomes), "message": message, "results": outcomes})
}

func (s *Server) validateMonitor(r *http.Request, m model.Monitor) error {
	if m.Name == "" {
		return fmt.Errorf("name is required")
	}
	switch m.Kind {
	case model.KindHTTP, model.KindTCP, model.KindICMP, model.KindDNS, model.KindPush:
	case model.KindPlugin:
		if m.PluginID == "" {
			return fmt.Errorf("pluginId is required for plugin checks")
		}
		if s.deps.Plugins == nil {
			return fmt.Errorf("plugin checks are not available in this build")
		}
		detail, err := s.deps.Plugins.Get(r.Context(), m.PluginID)
		if err != nil {
			return fmt.Errorf("plugin %q is not installed", m.PluginID)
		}
		if detail.Kind != string(model.PluginCheck) {
			return fmt.Errorf("plugin %q is not a check plugin", m.PluginID)
		}
		if err := validateAgainstSchema(detail.ConfigSchema, m.Config); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unknown monitor kind %q", m.Kind)
	}
	if m.Target == "" {
		return fmt.Errorf("target is required")
	}
	if m.IntervalSec < 10 || m.IntervalSec > 86400 {
		return fmt.Errorf("intervalSec must be between 10 and 86400")
	}
	if m.TimeoutSec < 1 || m.TimeoutSec > 300 {
		return fmt.Errorf("timeoutSec must be between 1 and 300")
	}
	if m.Retries < 0 || m.Retries > 20 {
		return fmt.Errorf("retries must be between 0 and 20")
	}
	if m.RetryIntervalSec < 5 || m.RetryIntervalSec > m.IntervalSec {
		return fmt.Errorf("retryIntervalSec must be between 5 and intervalSec")
	}
	if m.RemindAfterMin < 0 || m.RemindAfterMin > 10080 {
		return fmt.Errorf("remindAfterMin must be between 0 and 10080")
	}
	if _, _, err := model.ParseProbePolicy(m.ProbePolicy); err != nil {
		return err
	}
	if len(m.ProbeIDs) == 0 {
		return fmt.Errorf("at least one probe is required")
	}

	if len(m.ChannelIDs) > 0 {
		channels, err := s.deps.Store.ListChannels(r.Context())
		if err != nil {
			return fmt.Errorf("validate channels: %w", err)
		}
		known := make(map[int64]struct{}, len(channels))
		for _, ch := range channels {
			known[ch.ID] = struct{}{}
		}
		for _, id := range m.ChannelIDs {
			if _, ok := known[id]; !ok {
				return fmt.Errorf("unknown notification channel %d", id)
			}
		}
	}
	return nil
}

func (s *Server) reloadScheduler(r *http.Request) {
	if s.deps.Scheduler != nil {
		if err := s.deps.Scheduler.Reload(r.Context()); err != nil {
			s.deps.Logger.Error("reload scheduler", "error", err)
		}
	}
	if s.deps.ConfigChanged != nil {
		s.deps.ConfigChanged()
	}
}

// timeWindow resolves the from/to query parameters, defaulting to the last
// 24 hours.
func timeWindow(r *http.Request) (time.Time, time.Time) {
	now := time.Now().UTC()
	to := queryTime(r, "to", now)
	from := queryTime(r, "from", to.Add(-24*time.Hour))
	if !from.Before(to) {
		from = to.Add(-24 * time.Hour)
	}
	return from, to
}

// autoBucketSec picks a bucket size that keeps a chart under a few hundred
// points for the requested window.
func autoBucketSec(from, to time.Time) int {
	span := to.Sub(from)
	switch {
	case span <= 2*time.Hour:
		return 60
	case span <= 24*time.Hour:
		return 300
	case span <= 7*24*time.Hour:
		return 1800
	default:
		return 3600
	}
}

func newPushToken() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		// crypto/rand failing is not recoverable in any useful way here.
		panic(err)
	}
	return hex.EncodeToString(buf)
}

// normalizeProbePolicy stores the trimmed form, defaulting to "any" so the
// column always says what the monitor does.
func normalizeProbePolicy(value string) string {
	trimmed := strings.ToLower(strings.TrimSpace(value))
	if trimmed == "" {
		return string(model.PolicyAny)
	}
	return trimmed
}
