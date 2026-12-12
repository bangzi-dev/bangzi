package probe

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bangzi-dev/bangzi/internal/config"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// ResultSink applies a probe result through the host state machine.
type ResultSink interface {
	ProcessResultAt(ctx context.Context, m model.Monitor, probeID string, outcome model.CheckOutcome, at time.Time) error
}

// SecretResolver merges a monitor's stored secrets back into the
// configuration a probe receives.
type SecretResolver interface {
	Monitor(ctx context.Context, m model.Monitor) (json.RawMessage, error)
}

// Server serves the probe-facing endpoints. Probes authenticate with a bearer
// token rather than a session, so these routes never see an administrator
// cookie.
type Server struct {
	cfg           config.Config
	store         *store.Store
	sink          ResultSink
	secrets       SecretResolver
	logger        *slog.Logger
	serverVersion string

	mu      sync.Mutex
	streams map[string]chan struct{}
	// keepAliveInterval is the idle-stream comment cadence; a field so tests
	// can shorten it instead of waiting out the production value.
	keepAliveInterval time.Duration
}

// NewServer builds the probe-facing HTTP handler. secrets may be nil, in which
// case monitors are sent without their stored secrets.
func NewServer(cfg config.Config, st *store.Store, sink ResultSink, secrets SecretResolver, serverVersion string, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{
		cfg:               cfg,
		store:             st,
		sink:              sink,
		secrets:           secrets,
		logger:            logger,
		serverVersion:     serverVersion,
		streams:           map[string]chan struct{}{},
		keepAliveInterval: 20 * time.Second,
	}
}

// Handler routes the probe endpoints.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+PathHandshake, s.authenticated(s.handleHandshake))
	mux.HandleFunc("GET "+PathConfig, s.authenticated(s.handleConfig))
	mux.HandleFunc("GET "+PathStream, s.authenticated(s.handleStream))
	mux.HandleFunc("POST "+PathResults, s.authenticated(s.handleResults))
	mux.HandleFunc("GET "+PathPlugin+"{id}", s.authenticated(s.handlePlugin))
	return mux
}

// authenticated resolves the bearer token to a probe and records that it is
// alive.
func (s *Server) authenticated(next func(http.ResponseWriter, *http.Request, store.Probe)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := bearerToken(r)
		if token == "" {
			writeError(w, http.StatusUnauthorized, "a probe token is required")
			return
		}
		probe, err := s.store.GetProbeByTokenHash(r.Context(), HashToken(token))
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unknown probe token")
			return
		}
		if !probe.Enabled {
			writeError(w, http.StatusForbidden, "this probe is disabled")
			return
		}
		if err := s.store.UpdateProbeHeartbeat(r.Context(), probe.ID, probe.Version, probe.ProtocolVersion, time.Now().UTC()); err != nil {
			s.logger.Warn("record probe heartbeat", "probe", probe.ID, "error", err)
		}
		next(w, r, probe)
	}
}

func (s *Server) handleHandshake(w http.ResponseWriter, r *http.Request, probe store.Probe) {
	var body HandshakeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid handshake")
		return
	}

	response := HandshakeResponse{
		ProbeID:         probe.ID,
		Name:            probe.Name,
		Location:        probe.Location,
		ProtocolVersion: ProtocolVersion,
		ServerVersion:   s.serverVersion,
		HeartbeatSec:    30,
	}
	if body.ProtocolVersion < MinSupportedProtocolVersion {
		response.UpgradeRequired = true
		response.Message = fmt.Sprintf(
			"this server speaks probe protocol %d; the probe speaks %d and must be upgraded",
			MinSupportedProtocolVersion, body.ProtocolVersion)
		writeJSON(w, http.StatusUpgradeRequired, response)
		return
	}

	// The operator names the probe in the UI; a probe that reports its own
	// name only fills in a registration that has none yet.
	if probe.Name == "" || probe.Location == "" {
		if err := s.store.UpdateProbe(r.Context(), model.Probe{
			ID: probe.ID, Name: firstNonEmpty(probe.Name, body.Name, probe.ID),
			Location: firstNonEmpty(probe.Location, body.Location), Enabled: true,
		}); err != nil {
			s.logger.Warn("update probe details", "probe", probe.ID, "error", err)
		}
		response.Name = firstNonEmpty(probe.Name, body.Name, probe.ID)
		response.Location = firstNonEmpty(probe.Location, body.Location)
	}

	// The probe reports its own version at handshake; the heartbeat written by
	// authenticated used the stored values, so without this the console would
	// show the registration-time version forever. Only the reported facts are
	// recorded here — name/location/enabled keep their stored values.
	if body.Version != "" || body.ProtocolVersion != 0 {
		if err := s.store.UpdateProbeHeartbeat(r.Context(), probe.ID, firstNonEmpty(body.Version, probe.Version), firstNonZero(body.ProtocolVersion, probe.ProtocolVersion), time.Now().UTC()); err != nil {
			s.logger.Warn("record probe version", "probe", probe.ID, "error", err)
		}
	}

	writeJSON(w, http.StatusOK, response)
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request, probe store.Probe) {
	cfg, revision, err := s.assignment(r.Context(), probe.ID)
	if err != nil {
		s.logger.Error("build probe assignment", "probe", probe.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "could not build the assignment")
		return
	}
	cfg.Revision = revision
	writeJSON(w, http.StatusOK, cfg)
}

// handleStream pushes a notification whenever the assignment changes. A probe
// that cannot hold the stream open falls back to polling PathConfig.
func (s *Server) handleStream(w http.ResponseWriter, r *http.Request, probe store.Probe) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusNotImplemented, "streaming is not supported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	notify := s.subscribe(probe.ID)
	defer s.unsubscribe(probe.ID, notify)

	_, revision, err := s.assignment(r.Context(), probe.ID)
	if err != nil {
		return
	}
	fmt.Fprintf(w, "event: config\ndata: %q\n\n", revision)
	flusher.Flush()

	keepAlive := s.keepAliveInterval
	if keepAlive <= 0 {
		keepAlive = 20 * time.Second
	}
	ticker := time.NewTicker(keepAlive)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-notify:
			_, next, err := s.assignment(r.Context(), probe.ID)
			if err != nil {
				continue
			}
			if next == revision {
				continue
			}
			revision = next
			fmt.Fprintf(w, "event: config\ndata: %q\n\n", revision)
			flusher.Flush()
		case <-ticker.C:
			// A comment frame keeps intermediaries from closing an idle stream.
			// The heartbeat matters as much as the frame: while the stream is
			// open the probe polls nothing, so without this its last-seen time
			// would freeze at connect and read as offline.
			if err := s.store.UpdateProbeHeartbeat(r.Context(), probe.ID, probe.Version, probe.ProtocolVersion, time.Now().UTC()); err != nil {
				s.logger.Warn("record probe heartbeat", "probe", probe.ID, "error", err)
			}
			fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}

func (s *Server) handleResults(w http.ResponseWriter, r *http.Request, probe store.Probe) {
	var body ResultsRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid results payload")
		return
	}

	accepted := 0
	for _, result := range body.Results {
		monitor, err := s.store.GetMonitor(r.Context(), result.MonitorID)
		if err != nil {
			continue
		}
		if !slices.Contains(monitor.ProbeIDs, probe.ID) {
			// A probe must not be able to report on monitors it was not given.
			continue
		}
		outcome := model.CheckOutcome{
			OK:               result.OK,
			LatencyMs:        result.LatencyMs,
			StatusCode:       result.StatusCode,
			Message:          result.Message,
			Phases:           result.Phases,
			CertNotAfter:     result.CertNotAfter,
			DomainNotAfter:   result.DomainNotAfter,
			Warning:          result.Warning,
			WarningKind:      result.WarningKind,
			WarningExpiresAt: result.WarningExpiresAt,
			WarningBand:      result.WarningBand,
		}
		at := result.At
		if at.IsZero() {
			at = time.Now().UTC()
		}
		if err := s.sink.ProcessResultAt(r.Context(), monitor, probe.ID, outcome, at); err != nil {
			s.logger.Error("record probe result",
				"probe", probe.ID, "monitor", monitor.ID, "error", err)
			continue
		}
		accepted++
	}
	writeJSON(w, http.StatusOK, ResultsResponse{Accepted: accepted})
}

func (s *Server) handlePlugin(w http.ResponseWriter, r *http.Request, probe store.Probe) {
	id := r.PathValue("id")
	if !manifest.ValidID(id) {
		writeError(w, http.StatusBadRequest, "invalid plugin id")
		return
	}

	record, err := s.store.GetPlugin(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "plugin is not installed")
		return
	}
	dir := filepath.Join(s.cfg.PluginsDir(), id)
	archive, err := packDirectory(dir)
	if err != nil {
		s.logger.Error("pack plugin for probe", "plugin", id, "error", err)
		writeError(w, http.StatusInternalServerError, "could not pack the plugin")
		return
	}

	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("X-Plugin-Version", record.Version)
	w.Header().Set("X-Plugin-Integrity", "sha256-"+hex.EncodeToString(sha256Sum(archive)))
	w.Write(archive)
}

// assignment builds the probe's monitor list and the plugins it needs.
func (s *Server) assignment(ctx context.Context, probeID string) (ConfigResponse, string, error) {
	monitors, err := s.store.ListEnabledMonitors(ctx)
	if err != nil {
		return ConfigResponse{}, "", err
	}

	response := ConfigResponse{Monitors: []MonitorSpec{}, Plugins: []PluginSpec{}}
	needed := map[string]struct{}{}

	for _, m := range monitors {
		if !slices.Contains(m.ProbeIDs, probeID) {
			continue
		}
		cfg := m.Config
		if s.secrets != nil && m.Kind == model.KindPlugin {
			merged, err := s.secrets.Monitor(ctx, m)
			if err != nil {
				return ConfigResponse{}, "", err
			}
			cfg = merged
		}
		response.Monitors = append(response.Monitors, MonitorSpec{
			ID:          m.ID,
			Name:        m.Name,
			Kind:        string(m.Kind),
			PluginID:    m.PluginID,
			Target:      m.Target,
			Config:      cfg,
			IntervalSec: m.IntervalSec,
			TimeoutSec:  m.TimeoutSec,
		})
		if m.Kind == model.KindPlugin && m.PluginID != "" {
			needed[m.PluginID] = struct{}{}
		}
	}

	for id := range needed {
		record, err := s.store.GetPlugin(ctx, id)
		if err != nil {
			continue
		}
		response.Plugins = append(response.Plugins, PluginSpec{
			ID:      id,
			Version: record.Version,
			URL:     PathPlugin + id,
		})
	}

	encoded, err := json.Marshal(response)
	if err != nil {
		return ConfigResponse{}, "", err
	}
	return response, hex.EncodeToString(sha256Sum(encoded)), nil
}

// NotifyConfigChanged wakes every open stream so a monitor edit reaches the
// probes without waiting for their next poll.
func (s *Server) NotifyConfigChanged() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ch := range s.streams {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (s *Server) subscribe(probeID string) chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := make(chan struct{}, 1)
	s.streams[probeID] = ch
	return ch
}

func (s *Server) unsubscribe(probeID string, ch chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if current, ok := s.streams[probeID]; ok && current == ch {
		delete(s.streams, probeID)
	}
}

// HashToken derives the stored form of a probe token.
func HashToken(token string) string {
	return hex.EncodeToString(sha256Sum([]byte(token)))
}

func sha256Sum(payload []byte) []byte {
	sum := sha256.Sum256(payload)
	return sum[:]
}

func firstNonZero(values ...int) int {
	for _, value := range values {
		if value != 0 {
			return value
		}
	}
	return 0
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// packDirectory produces a gzipped tar of a plugin directory.
func packDirectory(root string) ([]byte, error) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	archive := tar.NewWriter(gz)

	err := filepath.Walk(root, func(current string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, current)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		name := filepath.ToSlash(rel)
		if info.IsDir() {
			return archive.WriteHeader(&tar.Header{
				Name: name + "/", Mode: 0o750, Typeflag: tar.TypeDir, ModTime: info.ModTime().UTC(),
			})
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("refusing to pack non-regular file %s", current)
		}
		payload, err := os.ReadFile(current)
		if err != nil {
			return err
		}
		if err := archive.WriteHeader(&tar.Header{
			Name: name, Mode: 0o640, Size: int64(len(payload)),
			Typeflag: tar.TypeReg, ModTime: info.ModTime().UTC(),
		}); err != nil {
			return err
		}
		_, err = archive.Write(payload)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func bearerToken(r *http.Request) string {
	header := r.Header.Get("Authorization")
	token, ok := strings.CutPrefix(header, "Bearer ")
	if !ok {
		return ""
	}
	return strings.TrimSpace(token)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
