package server

import (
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
		writeStoreError(w, err, "monitor")
		return
	}
	w.WriteHeader(http.StatusAccepted)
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
