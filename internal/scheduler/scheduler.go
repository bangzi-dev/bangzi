// Package scheduler runs monitor checks on their intervals and turns the
// results into state transitions, incidents and notifications.
//
// The local checker is modelled as one probe among several: results arriving
// from remote probes are processed by the same code path, which is what keeps
// the multi-location extension a configuration change rather than a rewrite.
package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/bangzi-dev/bangzi/internal/checker"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// CheckRunner executes a check plugin. The plugin runtime implements it.
type CheckRunner interface {
	Check(ctx context.Context, pluginID, target string, cfg json.RawMessage) (model.CheckOutcome, error)
}

// CheckerRegistry resolves a monitor kind to its checker.
type CheckerRegistry interface {
	Get(kind model.MonitorKind) (checker.Checker, bool)
}

// SecretResolver merges a monitor's stored secrets back into its
// configuration document before a plugin runs.
type SecretResolver interface {
	Monitor(ctx context.Context, m model.Monitor) (json.RawMessage, error)
}

// EventSink receives the events produced by state transitions.
type EventSink interface {
	Dispatch(ctx context.Context, channelIDs []int64, event model.Event)
}

// MaintenanceLookup reports whether a monitor is inside a planned window, in
// which case a failure is expected and must not wake anybody up.
type MaintenanceLookup interface {
	MonitorUnderMaintenance(ctx context.Context, monitorID int64, at time.Time) (bool, error)
}

// ProbeLabeller resolves a probe id to the location label shown to users.
type ProbeLabeller func(ctx context.Context, probeID string) string

// Options configures a Scheduler.
type Options struct {
	Logger   *slog.Logger
	Labeller ProbeLabeller
	// Secrets is optional; without it a check plugin receives the stored
	// configuration without its secrets.
	Secrets SecretResolver
	// Maintenance is optional; without it every transition is notified.
	Maintenance MaintenanceLookup
	// Now is overridable for tests.
	Now func() time.Time
	// MinInterval and MaxInterval bound what a monitor may configure.
	MinInterval time.Duration
	MaxInterval time.Duration
}

// Scheduler owns the per-monitor check loops.
type Scheduler struct {
	store       *store.Store
	registry    CheckerRegistry
	dispatcher  EventSink
	plugins     CheckRunner
	secrets     SecretResolver
	maintenance MaintenanceLookup
	logger      *slog.Logger
	labeller    ProbeLabeller
	now         func() time.Time
	minGap      time.Duration
	maxGap      time.Duration

	mu   sync.Mutex
	jobs map[int64]context.CancelFunc
	wg   sync.WaitGroup
}

// New builds a Scheduler. plugins may be nil when check plugins are not
// installed; a monitor using one then fails with a clear message.
func New(st *store.Store, registry CheckerRegistry, dispatcher EventSink, plugins CheckRunner, opts Options) *Scheduler {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.MinInterval <= 0 {
		opts.MinInterval = 10 * time.Second
	}
	if opts.MaxInterval <= 0 {
		opts.MaxInterval = 24 * time.Hour
	}
	return &Scheduler{
		store:       st,
		registry:    registry,
		dispatcher:  dispatcher,
		plugins:     plugins,
		secrets:     opts.Secrets,
		maintenance: opts.Maintenance,
		logger:      opts.Logger,
		labeller:    opts.Labeller,
		now:         opts.Now,
		minGap:      opts.MinInterval,
		maxGap:      opts.MaxInterval,
		jobs:        make(map[int64]context.CancelFunc),
	}
}

// Start launches a loop for every enabled monitor.
func (s *Scheduler) Start(ctx context.Context) error {
	return s.Reload(ctx)
}

// Stop cancels every loop and waits for the in-flight checks to finish.
func (s *Scheduler) Stop() {
	s.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(s.jobs))
	for _, cancel := range s.jobs {
		cancels = append(cancels, cancel)
	}
	s.jobs = make(map[int64]context.CancelFunc)
	s.mu.Unlock()

	for _, cancel := range cancels {
		cancel()
	}
	s.wg.Wait()
}

// Reload reconciles the running loops with the monitors currently stored.
// It is safe to call after any monitor create, update, delete or enable.
func (s *Scheduler) Reload(ctx context.Context) error {
	monitors, err := s.store.ListEnabledMonitors(ctx)
	if err != nil {
		return fmt.Errorf("load monitors: %w", err)
	}
	// The local checker is one probe among several: a monitor assigned only to
	// remote locations must not also be checked from the host.
	wanted := make(map[int64]model.Monitor, len(monitors))
	for _, m := range monitors {
		if !assignedToLocal(m) {
			continue
		}
		wanted[m.ID] = m
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for id, cancel := range s.jobs {
		if _, ok := wanted[id]; !ok {
			cancel()
			delete(s.jobs, id)
		}
	}
	for id := range wanted {
		if _, running := s.jobs[id]; running {
			continue
		}
		loopCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
		s.jobs[id] = cancel
		s.wg.Add(1)
		go func(monitorID int64) {
			defer s.wg.Done()
			s.loop(loopCtx, monitorID)
		}(id)
	}
	return nil
}

// TriggerNow runs one immediate check from the local probe.
func (s *Scheduler) TriggerNow(ctx context.Context, monitorID int64) error {
	m, err := s.store.GetMonitor(ctx, monitorID)
	if err != nil {
		return err
	}
	if !assignedToLocal(m) {
		return fmt.Errorf("%w: monitor %d is not checked from the local probe", ErrNotAssignedLocally, monitorID)
	}
	return s.runLocal(ctx, m)
}

// TestCheck runs one check of the given monitor from the local probe and
// returns the outcome without recording it or notifying anyone. It backs
// the edit form's test action, where the configuration may not be saved yet.
func (s *Scheduler) TestCheck(ctx context.Context, m model.Monitor) (model.CheckOutcome, error) {
	return s.execute(ctx, m)
}

// runLocal performs one local check and records it.
func (s *Scheduler) runLocal(ctx context.Context, m model.Monitor) error {
	outcome, err := s.execute(ctx, m)
	now := s.now().UTC()
	if err != nil {
		if recordErr := s.recordSkipped(ctx, m, model.LocalProbeID, err, now); recordErr != nil {
			s.logger.Error("record skipped check", "monitor", m.ID, "error", recordErr)
		}
		return err
	}
	return s.process(ctx, m, model.LocalProbeID, outcome, now)
}

// maxStillDownReminders caps the reminders one incident sends, so an outage
// that lasts a week is not a message a minute. The count resets with the
// incident.
const maxStillDownReminders = 6

// remindStillDown repeats an outage that is still running. The schedule lives on
// the incident — started_at, reminders_sent, last_reminder_at — so a restart
// resumes it instead of starting over, and no timer per monitor is needed.
func (s *Scheduler) remindStillDown(ctx context.Context, m model.Monitor, probeID string, incident model.Incident, outcome model.CheckOutcome, now time.Time) {
	if m.RemindAfterMin <= 0 || incident.RemindersSent >= maxStillDownReminders {
		return
	}
	// Nothing to announce to: do not spend a reminder on a monitor with no
	// channels, because adding one later should still produce the first.
	if s.dispatcher == nil || len(m.ChannelIDs) == 0 {
		return
	}
	every := time.Duration(m.RemindAfterMin) * time.Minute
	due := incident.StartedAt.Add(every)
	if incident.LastReminderAt != nil {
		due = incident.LastReminderAt.Add(every)
	}
	if now.Before(due) {
		return
	}
	if err := s.store.RecordIncidentReminder(ctx, incident.ID, now); err != nil {
		s.logger.Error("record incident reminder", "monitor", m.ID, "error", err)
		return
	}
	s.emit(ctx, m, probeID, model.EventStillDown, outcome, &incident, now)
}

// announceWarning tells the operator about a standing condition the first time
// it is seen and each time it gets worse. The claim is on the condition — a
// certificate's expiry instant — not on the probe that reported it, so three
// locations seeing the same certificate announce it once.
func (s *Scheduler) announceWarning(ctx context.Context, m model.Monitor, probeID string, outcome model.CheckOutcome, now time.Time) error {
	if !outcome.OK || outcome.Warning == "" || outcome.WarningExpiresAt == nil || outcome.WarningBand <= 0 {
		return nil
	}
	// A window suppresses the announcement, so it must not consume the band:
	// the next check after the window still has something to say.
	if s.maintenance != nil && s.dispatcher != nil && len(m.ChannelIDs) > 0 {
		under, err := s.maintenance.MonitorUnderMaintenance(ctx, m.ID, now)
		if err != nil {
			s.logger.Error("check maintenance window", "monitor", m.ID, "error", err)
		} else if under {
			s.logger.Debug("warning suppressed by a maintenance window", "monitor", m.ID, "kind", outcome.WarningKind)
			return nil
		}
	}
	claimed, err := s.store.ClaimMonitorNotice(ctx, m.ID, outcome.WarningKind, *outcome.WarningExpiresAt, outcome.WarningBand, now)
	if err != nil {
		return fmt.Errorf("record warning notice: %w", err)
	}
	if !claimed {
		return nil
	}
	eventType := model.EventCertExpiring
	if outcome.WarningKind == model.WarningDomain {
		eventType = model.EventDomainExpiring
	}
	s.emit(ctx, m, probeID, eventType, outcome, nil, now)
	return nil
}

// ErrNotAssignedLocally is returned when a local check is requested for a
// monitor whose detection locations do not include the local probe.
var ErrNotAssignedLocally = errors.New("scheduler: monitor is not assigned to the local probe")

func assignedToLocal(m model.Monitor) bool {
	for _, id := range m.ProbeIDs {
		if id == model.LocalProbeID {
			return true
		}
	}
	return false
}

func (s *Scheduler) loop(ctx context.Context, monitorID int64) {
	timer := time.NewTimer(s.initialDelay(ctx, monitorID))
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}

		m, err := s.store.GetMonitor(ctx, monitorID)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) {
				s.logger.Error("load monitor for check", "monitor", monitorID, "error", err)
			}
			return
		}
		if !m.Enabled {
			return
		}

		if err := s.runLocal(ctx, m); err != nil {
			s.logger.Error("run check", "monitor", monitorID, "error", err)
		}

		timer.Reset(s.nextDelay(ctx, m))
	}
}

// maxInitialStagger caps how long a monitor loop waits before its first
// check after a (re)start.
const maxInitialStagger = 10 * time.Second

// initialDelay spreads first checks after a restart: every loop used to
// fire at t=0, so N monitors meant N simultaneous checks (and N plugin
// worker spawns) in the same instant. The delay is deterministic per
// monitor, bounded by the monitor's own interval.
func (s *Scheduler) initialDelay(ctx context.Context, monitorID int64) time.Duration {
	m, err := s.store.GetMonitor(ctx, monitorID)
	if err != nil {
		return 0
	}
	interval := clampDuration(time.Duration(m.IntervalSec)*time.Second, s.minGap, s.maxGap)
	return staggerDelay(monitorID, interval)
}

func staggerDelay(monitorID int64, interval time.Duration) time.Duration {
	bound := interval
	if bound > maxInitialStagger {
		bound = maxInitialStagger
	}
	if bound <= 0 {
		return 0
	}
	// SplitMix64-style finalizer over the id: cheap, and consecutive ids
	// land far apart instead of in adjacent slots.
	h := uint64(monitorID) * 0x9E3779B97F4A7C15
	h ^= h >> 29
	h *= 0xBF58476D1CE4E5B9
	h ^= h >> 32
	return time.Duration(h % uint64(bound))
}

// nextDelay shortens the gap while a monitor is failing so that both the
// retry threshold and recovery are detected sooner than the normal interval.
func (s *Scheduler) nextDelay(ctx context.Context, m model.Monitor) time.Duration {
	interval := clampDuration(time.Duration(m.IntervalSec)*time.Second, s.minGap, s.maxGap)
	retry := clampDuration(time.Duration(m.RetryIntervalSec)*time.Second, s.minGap, interval)

	state, err := s.store.GetMonitorState(ctx, m.ID, model.LocalProbeID)
	if err != nil || state.ConsecutiveFailures == 0 {
		return interval
	}
	return retry
}

// execute runs one check. A non-nil error means no measurement happened, which
// is not the same as a failed one: the caller must leave monitor health alone.
func (s *Scheduler) execute(ctx context.Context, m model.Monitor) (model.CheckOutcome, error) {
	timeout := time.Duration(m.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	switch m.Kind {
	case model.KindPush:
		return s.evaluatePush(ctx, m), nil
	case model.KindPlugin:
		if s.plugins == nil {
			return model.CheckOutcome{}, fmt.Errorf("%w: check plugins are not available", model.ErrCheckNotPerformed)
		}
		cfg := m.Config
		if s.secrets != nil {
			merged, err := s.secrets.Monitor(ctx, m)
			if err != nil {
				return model.CheckOutcome{}, fmt.Errorf("%w: resolve monitor secrets: %v", model.ErrCheckNotPerformed, err)
			}
			cfg = merged
		}
		checkCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		outcome, err := s.plugins.Check(checkCtx, m.PluginID, m.Target, cfg)
		if err != nil {
			if errors.Is(err, model.ErrCheckNotPerformed) {
				return model.CheckOutcome{}, err
			}
			// The plugin ran and reported a failure to reach or authenticate at
			// the target, which is a verdict about the service.
			return model.CheckOutcome{OK: false, Message: err.Error()}, nil
		}
		return outcome, nil
	default:
		impl, ok := s.registry.Get(m.Kind)
		if !ok {
			return model.CheckOutcome{OK: false, Message: fmt.Sprintf("no checker for kind %q", m.Kind)}, nil
		}
		checkCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		result := impl.Check(checkCtx, checker.Request{
			MonitorID: m.ID,
			Kind:      m.Kind,
			Address:   m.Target,
			Options:   m.Config,
			Timeout:   timeout,
		})
		return model.CheckOutcome{
			OK:               result.OK,
			LatencyMs:        result.LatencyMs,
			StatusCode:       result.StatusCode,
			Message:          result.Message,
			Phases:           result.Phases,
			CertNotAfter:     result.CertNotAfter,
			Warning:          result.Warning,
			WarningKind:      result.WarningKind,
			WarningExpiresAt: result.WarningExpiresAt,
			WarningBand:      result.WarningBand,
		}, nil
	}
}

// evaluatePush treats an external heartbeat as the check: a push monitor is
// down when no ping arrived within its grace period, which defaults to the
// monitor interval.
func (s *Scheduler) evaluatePush(ctx context.Context, m model.Monitor) model.CheckOutcome {
	interval := clampDuration(time.Duration(m.IntervalSec)*time.Second, s.minGap, s.maxGap)
	if grace := pushGraceSec(m.Config); grace > 0 {
		interval = clampDuration(time.Duration(grace)*time.Second, s.minGap, s.maxGap)
	}
	lastPing, _, err := s.store.GetPushPing(ctx, m.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return model.CheckOutcome{OK: false, Message: "no heartbeat received yet"}
		}
		return model.CheckOutcome{OK: false, Message: err.Error()}
	}
	age := s.now().Sub(lastPing)
	if age > interval {
		return model.CheckOutcome{
			OK:      false,
			Message: fmt.Sprintf("last heartbeat %s ago, expected one every %s", age.Round(time.Second), interval),
		}
	}
	return model.CheckOutcome{OK: true, Message: fmt.Sprintf("last heartbeat %s ago", age.Round(time.Second))}
}

// ProcessResult records an outcome produced elsewhere — a remote probe, or a
// caller that already ran the check — and applies the same state machine.
func (s *Scheduler) ProcessResult(ctx context.Context, m model.Monitor, probeID string, outcome model.CheckOutcome) error {
	return s.process(ctx, m, probeID, outcome, s.now().UTC())
}

// ProcessResultAt is ProcessResult with an explicit timestamp, which is what a
// probe needs when it backfills results it buffered while offline.
func (s *Scheduler) ProcessResultAt(ctx context.Context, m model.Monitor, probeID string, outcome model.CheckOutcome, at time.Time) error {
	return s.process(ctx, m, probeID, outcome, at.UTC())
}

// recordSkipped notes a check that never ran. The last verdict stands — the
// plugin host breaking says nothing about the target — but the reason is kept so
// the monitor does not look silently stale, and no result row is written since
// there is nothing to plot.
func (s *Scheduler) recordSkipped(ctx context.Context, m model.Monitor, probeID string, cause error, now time.Time) error {
	previous, err := s.store.GetMonitorState(ctx, m.ID, probeID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("load monitor state: %w", err)
	}
	next := previous
	next.MonitorID = m.ID
	next.ProbeID = probeID
	if next.Status == "" {
		next.Status = model.StatusPending
	}
	next.LastCheckAt = &now
	next.LastMessage = "check not performed: " + cause.Error()
	if err := s.store.UpsertMonitorState(ctx, next); err != nil {
		return fmt.Errorf("save monitor state: %w", err)
	}
	return nil
}

func (s *Scheduler) process(ctx context.Context, m model.Monitor, probeID string, outcome model.CheckOutcome, now time.Time) error {
	result := model.CheckResult{
		MonitorID:      m.ID,
		ProbeID:        probeID,
		At:             now,
		OK:             outcome.OK,
		StatusCode:     outcome.StatusCode,
		Message:        outcome.Message,
		Phases:         outcome.Phases,
		CertNotAfter:   outcome.CertNotAfter,
		DomainNotAfter: outcome.DomainNotAfter,
	}
	// A warning is part of the history: it is why a monitor reads "up" while
	// the operator still has something to do about it.
	if outcome.Warning != "" && outcome.Message == "" {
		result.Message = outcome.Warning
	}
	// A sub-millisecond check is still a measurement, so the value is kept
	// rather than dropped for being zero.
	latency := outcome.LatencyMs
	result.LatencyMs = &latency
	if err := s.store.InsertCheckResult(ctx, result); err != nil {
		return fmt.Errorf("record check result: %w", err)
	}

	previous, err := s.store.GetMonitorState(ctx, m.ID, probeID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("load monitor state: %w", err)
	}

	next := model.MonitorState{
		MonitorID:   m.ID,
		ProbeID:     probeID,
		LastCheckAt: &now,
		LastMessage: outcome.Message,
	}
	next.LastLatencyMs = result.LatencyMs

	if outcome.OK {
		next.Status = model.StatusUp
		next.ConsecutiveFailures = 0
	} else {
		next.ConsecutiveFailures = previous.ConsecutiveFailures + 1
		next.Status = previous.Status
		if next.Status == model.StatusPending {
			next.Status = model.StatusUp
		}
		retries := m.Retries
		if retries < 1 {
			retries = 1
		}
		if next.ConsecutiveFailures >= retries {
			next.Status = model.StatusDown
		}
	}

	// UpSince anchors "currently up for": it moves only when the status does,
	// so a run of failing checks that has not yet tripped the retry threshold
	// keeps the streak it already had.
	switch next.Status {
	case model.StatusUp:
		if previous.Status == model.StatusUp && previous.UpSince != nil {
			next.UpSince = previous.UpSince
		} else {
			next.UpSince = &now
		}
	case model.StatusDown:
		next.UpSince = nil
	default:
		next.UpSince = previous.UpSince
	}

	// An expiring certificate or domain is a standing condition: it explains
	// why a green monitor still needs attention, and it is announced once per
	// band it crosses rather than on every check.
	if outcome.OK && outcome.Warning != "" {
		next.LastMessage = outcome.Warning
	}

	if err := s.store.UpsertMonitorState(ctx, next); err != nil {
		return fmt.Errorf("save monitor state: %w", err)
	}
	if err := s.announceWarning(ctx, m, probeID, outcome, now); err != nil {
		return err
	}

	// "any" keeps every location independent, which is what the per-probe
	// incidents and events have always been. The other policies combine the
	// locations into one verdict, so the per-probe path stays silent and the
	// aggregate speaks once.
	policy, quorum, err := model.ParseProbePolicy(m.ProbePolicy)
	if err != nil {
		s.logger.Error("invalid probe policy", "monitor", m.ID, "error", err)
		policy = model.PolicyAny
	}
	if err := s.reconcileIncident(ctx, m, probeID, previous, next, outcome, now, policy == model.PolicyAny); err != nil {
		return err
	}
	if policy == model.PolicyAny {
		return nil
	}
	return s.updateVerdict(ctx, m, outcome, policy, quorum, now)
}

// updateVerdict combines the locations into one status and announces a change.
// The per-probe states and incidents are untouched: the page still shows which
// location saw what, and the history stays per location.
func (s *Scheduler) updateVerdict(ctx context.Context, m model.Monitor, outcome model.CheckOutcome, policy model.ProbePolicy, quorum int, now time.Time) error {
	states, err := s.store.ListMonitorStatesForMonitor(ctx, m.ID)
	if err != nil {
		return fmt.Errorf("load monitor states: %w", err)
	}
	status := model.Verdict(states, m.ProbeIDs, policy, quorum)

	byProbe := make(map[string]model.MonitorState, len(states))
	for _, st := range states {
		byProbe[st.ProbeID] = st
	}
	downProbes := make([]string, 0, len(m.ProbeIDs))
	for _, id := range m.ProbeIDs {
		if st, ok := byProbe[id]; ok && st.Status == model.StatusDown {
			downProbes = append(downProbes, s.probeLabel(ctx, id))
		}
	}

	previous, err := s.store.GetMonitorVerdict(ctx, m.ID)
	first := errors.Is(err, store.ErrNotFound)
	if err != nil && !first {
		return fmt.Errorf("load monitor verdict: %w", err)
	}
	next := model.MonitorVerdict{MonitorID: m.ID, Status: status, Since: now, DownProbes: downProbes}
	if !first && previous.Status == status {
		next.Since = previous.Since
	}
	if err := s.store.SaveMonitorVerdict(ctx, next); err != nil {
		return err
	}

	switch {
	case status == model.StatusDown && (first || previous.Status != model.StatusDown):
		s.emitVerdict(ctx, m, model.EventDown, outcome, next.Since, downProbes, now)
	case status == model.StatusUp && !first && previous.Status == model.StatusDown:
		s.emitVerdict(ctx, m, model.EventRecovered, outcome, previous.Since, previous.DownProbes, now)
	}
	return nil
}

// probeLabel is the name a location is announced under.
func (s *Scheduler) probeLabel(ctx context.Context, probeID string) string {
	if probeID == model.LocalProbeID || s.labeller == nil {
		return probeID
	}
	if label := s.labeller(ctx, probeID); label != "" {
		return label
	}
	return probeID
}

// emitVerdict announces an aggregate change: one message for the monitor, naming
// the locations it is about.
func (s *Scheduler) emitVerdict(ctx context.Context, m model.Monitor, eventType model.EventType, outcome model.CheckOutcome, since time.Time, probes []string, now time.Time) {
	if s.dispatcher == nil || len(m.ChannelIDs) == 0 {
		return
	}
	if s.suppressForMaintenance(ctx, m, eventType, now) {
		return
	}
	event := model.Event{
		Type: eventType,
		Monitor: model.EventMonitor{
			ID:   m.ID,
			Name: m.Name,
			URL:  m.Target,
			Kind: m.Kind,
		},
		Check:      model.EventCheck{Status: string(model.StatusUp), Error: outcome.Message},
		Probes:     probes,
		OccurredAt: now,
		Incident: &model.EventIncident{
			StartedAt:       since,
			DurationSeconds: int64(now.Sub(since).Seconds()),
		},
	}
	if eventType == model.EventDown {
		event.Check.Status = string(model.StatusDown)
	}
	s.dispatcher.Dispatch(ctx, m.ChannelIDs, event)
}

// suppressForMaintenance reports whether a planned window should swallow this
// event, which is the same rule for per-probe and aggregate notifications.
func (s *Scheduler) suppressForMaintenance(ctx context.Context, m model.Monitor, eventType model.EventType, now time.Time) bool {
	if s.maintenance == nil {
		return false
	}
	under, err := s.maintenance.MonitorUnderMaintenance(ctx, m.ID, now)
	if err != nil {
		s.logger.Error("check maintenance window", "monitor", m.ID, "error", err)
		return false
	}
	if under {
		s.logger.Debug("notification suppressed by a maintenance window", "monitor", m.ID, "event", eventType)
	}
	return under
}

func (s *Scheduler) reconcileIncident(
	ctx context.Context,
	m model.Monitor,
	probeID string,
	previous, next model.MonitorState,
	outcome model.CheckOutcome,
	now time.Time,
	notify bool,
) error {
	switch {
	case next.Status == model.StatusDown && previous.Status != model.StatusDown:
		incident := model.Incident{
			MonitorID:           m.ID,
			ProbeID:             probeID,
			StartedAt:           now,
			ConsecutiveFailures: next.ConsecutiveFailures,
			LastError:           outcome.Message,
		}
		if _, err := s.store.CreateIncident(ctx, incident); err != nil {
			return fmt.Errorf("open incident: %w", err)
		}
		if notify {
			s.emit(ctx, m, probeID, model.EventDown, outcome, &incident, now)
		}

	case next.Status == model.StatusDown:
		open, err := s.store.GetOpenIncident(ctx, m.ID, probeID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return nil
			}
			return fmt.Errorf("load open incident: %w", err)
		}
		if err := s.store.UpdateIncidentFailures(ctx, open.ID, next.ConsecutiveFailures, outcome.Message); err != nil {
			return fmt.Errorf("update incident: %w", err)
		}
		s.remindStillDown(ctx, m, probeID, open, outcome, now)

	case next.Status == model.StatusUp && previous.Status == model.StatusDown:
		open, err := s.store.GetOpenIncident(ctx, m.ID, probeID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("load open incident: %w", err)
		}
		if err == nil {
			if err := s.store.ResolveIncident(ctx, open.ID, now); err != nil {
				return fmt.Errorf("resolve incident: %w", err)
			}
			if notify {
				s.emit(ctx, m, probeID, model.EventRecovered, outcome, &open, now)
			}
		}
	}
	return nil
}

func (s *Scheduler) emit(
	ctx context.Context,
	m model.Monitor,
	probeID string,
	eventType model.EventType,
	outcome model.CheckOutcome,
	incident *model.Incident,
	now time.Time,
) {
	if s.dispatcher == nil || len(m.ChannelIDs) == 0 {
		return
	}
	if s.suppressForMaintenance(ctx, m, eventType, now) {
		return
	}

	event := model.Event{
		Type: eventType,
		Monitor: model.EventMonitor{
			ID:   m.ID,
			Name: m.Name,
			URL:  m.Target,
			Kind: m.Kind,
		},
		Check: model.EventCheck{
			Status:     string(model.StatusUp),
			StatusCode: outcome.StatusCode,
			Error:      outcome.Message,
		},
		OccurredAt: now,
	}
	if eventType == model.EventDown || eventType == model.EventStillDown {
		event.Check.Status = string(model.StatusDown)
	}
	if outcome.LatencyMs > 0 {
		latency := outcome.LatencyMs
		event.Check.LatencyMs = &latency
	}
	if outcome.Warning != "" {
		event.Check.Warning = outcome.Warning
		event.Check.CertNotAfter = outcome.CertNotAfter
	}
	if incident != nil {
		event.Incident = &model.EventIncident{
			StartedAt:           incident.StartedAt,
			ConsecutiveFailures: incident.ConsecutiveFailures,
			DurationSeconds:     int64(now.Sub(incident.StartedAt).Seconds()),
		}
	}
	if probeID != model.LocalProbeID && s.labeller != nil {
		event.Probe = s.labeller(ctx, probeID)
	}

	s.dispatcher.Dispatch(ctx, m.ChannelIDs, event)
}

// pushGraceSec reads the optional grace period a push monitor may configure.
func pushGraceSec(raw json.RawMessage) int {
	if len(raw) == 0 {
		return 0
	}
	var cfg struct {
		GraceSec int `json:"graceSec"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return 0
	}
	return cfg.GraceSec
}

func clampDuration(value, low, high time.Duration) time.Duration {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}
