package probe

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/bangzi-dev/bangzi/internal/checker"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
	"github.com/bangzi-dev/bangzi/internal/plugin/market"
)

// CheckRunner executes a check plugin locally on the probe.
type CheckRunner interface {
	Check(ctx context.Context, pluginID, target string, cfg json.RawMessage) (model.CheckOutcome, error)
}

// AgentOptions configures a probe agent.
type AgentOptions struct {
	ServerURL string
	Token     string
	Name      string
	Location  string
	Version   string
	DataDir   string
	Logger    *slog.Logger
	// Plugins runs check plugins; nil disables plugin-backed monitors.
	Plugins CheckRunner
	// Registry resolves built-in check kinds.
	Registry *checker.Registry
	// PollInterval is used when the event stream is unavailable.
	PollInterval time.Duration
	// FlushInterval is how often buffered results are uploaded.
	FlushInterval time.Duration
	// MaxConcurrentChecks caps how many checks execute at once across all
	// monitors. Zero means defaultMaxConcurrentChecks. Without a cap a probe
	// that restarts with hundreds of monitors would fire them all in the same
	// instant — sockets, TLS handshakes and response bodies included.
	MaxConcurrentChecks int
	// OnConfigApplied runs after the assignment has been applied, which is
	// where the host records newly installed plugins.
	OnConfigApplied func(ctx context.Context) error
}

// Agent runs checks for one probe and reports the results.
type Agent struct {
	opts    AgentOptions
	client  *Client
	buffer  *Buffer
	logger  *slog.Logger
	mu      sync.Mutex
	running map[int64]context.CancelFunc
	specs   map[int64]MonitorSpec
	wg      sync.WaitGroup
	// sem bounds concurrent check execution; nil disables the cap (only
	// reachable for an Agent built without NewAgent).
	sem chan struct{}
	// revision is the last assignment revision fully applied, guarded by
	// revMu because the stream goroutine reads it while Run writes it.
	revMu    sync.Mutex
	revision string
}

const (
	defaultMaxConcurrentChecks = 32
	// maxInitialStagger caps how long the first execution of a newly assigned
	// monitor is spread out, so a bulk assignment does not start every check
	// in the same instant while a long-interval monitor still gets its first
	// result promptly.
	maxInitialStagger = 5 * time.Second
)

// NewAgent builds an agent and opens its result buffer.
func NewAgent(opts AgentOptions) (*Agent, error) {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Registry == nil {
		opts.Registry = checker.NewRegistry()
	}
	if opts.PollInterval <= 0 {
		opts.PollInterval = 30 * time.Second
	}
	if opts.FlushInterval <= 0 {
		opts.FlushInterval = 5 * time.Second
	}
	if opts.MaxConcurrentChecks <= 0 {
		opts.MaxConcurrentChecks = defaultMaxConcurrentChecks
	}
	if err := os.MkdirAll(filepath.Join(opts.DataDir, "plugins"), 0o750); err != nil {
		return nil, fmt.Errorf("create probe data directory: %w", err)
	}

	buffer, err := OpenBuffer(filepath.Join(opts.DataDir, "results.jsonl"))
	if err != nil {
		return nil, err
	}
	return &Agent{
		opts:    opts,
		client:  NewClient(opts.ServerURL, opts.Token, opts.Logger),
		buffer:  buffer,
		logger:  opts.Logger,
		running: map[int64]context.CancelFunc{},
		specs:   map[int64]MonitorSpec{},
		sem:     make(chan struct{}, opts.MaxConcurrentChecks),
	}, nil
}

// Run keeps the probe connected until ctx is cancelled.
func (a *Agent) Run(ctx context.Context) error {
	handshake, err := a.handshakeWithRetry(ctx)
	if err != nil {
		return err
	}
	a.logger.Info("registered with the server",
		"probe", handshake.ProbeID, "location", handshake.Location, "server", handshake.ServerVersion)

	if handshake.HeartbeatSec > 0 {
		a.opts.PollInterval = time.Duration(handshake.HeartbeatSec) * time.Second
	}

	a.wg.Add(1)
	go a.flushLoop(ctx)

	// The stream is preferred; whenever it breaks the loop falls back to
	// polling, so a proxy that buffers responses cannot stop the probe.
	for ctx.Err() == nil {
		if err := a.refresh(ctx); err != nil {
			a.logger.Warn("could not refresh the assignment", "error", err)
		}

		streamCtx, cancelStream := context.WithCancel(ctx)
		changed := make(chan struct{}, 1)
		streamDone := make(chan struct{})
		go func() {
			defer close(streamDone)
			if err := a.client.Stream(streamCtx, func(revision string) {
				// The stream announces the current revision on every connect,
				// including the reconnect right after the refresh at the top
				// of this loop. Re-fetching an assignment already applied
				// would only re-read plugin manifests and rewrite plugin
				// records, so an unchanged revision is dropped here.
				if revision != "" && revision == a.appliedRevision() {
					return
				}
				select {
				case changed <- struct{}{}:
				default:
				}
			}); err != nil && streamCtx.Err() == nil {
				a.logger.Debug("event stream closed", "error", err)
			}
		}()

		select {
		case <-ctx.Done():
		case <-changed:
		case <-streamDone:
		}
		cancelStream()
		<-streamDone

		if ctx.Err() != nil {
			break
		}
		select {
		case <-ctx.Done():
		case <-time.After(a.opts.PollInterval):
		}
	}

	a.stopAll()
	a.wg.Wait()
	return nil
}

func (a *Agent) handshakeWithRetry(ctx context.Context) (HandshakeResponse, error) {
	backoff := time.Second
	for {
		response, err := a.client.Handshake(ctx, HandshakeRequest{
			Name:            a.opts.Name,
			Location:        a.opts.Location,
			Version:         a.opts.Version,
			ProtocolVersion: ProtocolVersion,
		})
		if err == nil {
			return response, nil
		}
		if ctx.Err() != nil {
			return HandshakeResponse{}, ctx.Err()
		}
		a.logger.Warn("handshake failed, retrying", "error", err, "retryIn", backoff)
		select {
		case <-ctx.Done():
			return HandshakeResponse{}, ctx.Err()
		case <-time.After(backoff):
		}
		if backoff < 30*time.Second {
			backoff *= 2
		}
	}
}

// refresh pulls the assignment and reconciles the running checks with it.
// An assignment whose revision matches the last fully applied one is
// skipped wholesale: re-applying it would re-read every plugin manifest and
// re-record every plugin without changing anything.
func (a *Agent) refresh(ctx context.Context) error {
	cfg, err := a.client.Config(ctx)
	if err != nil {
		return err
	}
	if cfg.Revision != "" && cfg.Revision == a.appliedRevision() {
		return nil
	}

	applied := true
	for _, spec := range cfg.Plugins {
		if err := a.ensurePlugin(ctx, spec); err != nil {
			applied = false
			a.logger.Error("could not install a check plugin", "plugin", spec.ID, "error", err)
		}
	}
	a.reconcile(ctx, cfg.Monitors)

	if a.opts.OnConfigApplied != nil {
		if err := a.opts.OnConfigApplied(ctx); err != nil {
			applied = false
			a.logger.Error("post-assignment hook failed", "error", err)
		}
	}
	// Only a fully applied assignment earns the revision. A plugin that failed
	// to install must be retried by the next refresh instead of being marked
	// done until the assignment happens to change.
	if applied && cfg.Revision != "" {
		a.revMu.Lock()
		a.revision = cfg.Revision
		a.revMu.Unlock()
	}
	return nil
}

func (a *Agent) appliedRevision() string {
	a.revMu.Lock()
	defer a.revMu.Unlock()
	return a.revision
}

func (a *Agent) reconcile(ctx context.Context, monitors []MonitorSpec) {
	wanted := make(map[int64]MonitorSpec, len(monitors))
	// order remembers each monitor's place in the assignment so first runs
	// can be staggered deterministically instead of by map iteration luck.
	order := make(map[int64]int, len(monitors))
	for i, spec := range monitors {
		wanted[spec.ID] = spec
		order[spec.ID] = i
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	for id, cancel := range a.running {
		if _, ok := wanted[id]; !ok {
			cancel()
			delete(a.running, id)
			delete(a.specs, id)
		}
	}
	for id, spec := range wanted {
		if current, ok := a.specs[id]; ok && sameSpec(current, spec) {
			continue
		}
		if cancel, ok := a.running[id]; ok {
			cancel()
		}
		loopCtx, cancel := context.WithCancel(ctx)
		a.running[id] = cancel
		a.specs[id] = spec
		delay := initialStagger(order[id], len(monitors), monitorInterval(spec))
		a.wg.Add(1)
		go func(spec MonitorSpec, delay time.Duration) {
			defer a.wg.Done()
			a.runMonitor(loopCtx, spec, delay)
		}(spec, delay)
	}
}

// sameSpec reports whether a monitor assignment is unchanged, so a poll that
// returns the same list does not restart every check loop.
func sameSpec(a, b MonitorSpec) bool {
	return a.ID == b.ID &&
		a.Kind == b.Kind &&
		a.PluginID == b.PluginID &&
		a.Target == b.Target &&
		a.IntervalSec == b.IntervalSec &&
		a.TimeoutSec == b.TimeoutSec &&
		string(a.Config) == string(b.Config)
}

func (a *Agent) stopAll() {
	a.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(a.running))
	for _, cancel := range a.running {
		cancels = append(cancels, cancel)
	}
	a.running = map[int64]context.CancelFunc{}
	a.specs = map[int64]MonitorSpec{}
	a.mu.Unlock()

	for _, cancel := range cancels {
		cancel()
	}
}

// monitorInterval is the effective period for a spec; the 10s floor matches
// the server's minimum check interval.
func monitorInterval(spec MonitorSpec) time.Duration {
	interval := time.Duration(spec.IntervalSec) * time.Second
	if interval < 10*time.Second {
		interval = 10 * time.Second
	}
	return interval
}

// initialStagger spreads the first execution of jointly assigned monitors
// across a short window at the head of their interval: the first monitor
// runs immediately, the last up to maxInitialStagger later. A lone monitor
// never waits, which keeps single-monitor probes (and tests) prompt.
func initialStagger(index, total int, interval time.Duration) time.Duration {
	if total <= 1 || index <= 0 {
		return 0
	}
	window := interval
	if window > maxInitialStagger {
		window = maxInitialStagger
	}
	if window <= 0 {
		return 0
	}
	return time.Duration(int64(window) * int64(index) / int64(total))
}

func (a *Agent) runMonitor(ctx context.Context, spec MonitorSpec, delay time.Duration) {
	interval := monitorInterval(spec)
	timer := time.NewTimer(delay)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}

		if a.sem != nil {
			select {
			case <-ctx.Done():
				return
			case a.sem <- struct{}{}:
			}
		}
		outcome := a.execute(ctx, spec)
		if a.sem != nil {
			<-a.sem
		}
		result := Result{
			MonitorID:        spec.ID,
			At:               time.Now().UTC(),
			OK:               outcome.OK,
			LatencyMs:        outcome.LatencyMs,
			StatusCode:       outcome.StatusCode,
			Message:          outcome.Message,
			Phases:           outcome.Phases,
			CertNotAfter:     outcome.CertNotAfter,
			DomainNotAfter:   outcome.DomainNotAfter,
			Warning:          outcome.Warning,
			WarningKind:      outcome.WarningKind,
			WarningExpiresAt: outcome.WarningExpiresAt,
			WarningBand:      outcome.WarningBand,
		}
		if err := a.buffer.Add(result); err != nil {
			a.logger.Error("could not buffer a result", "monitor", spec.ID, "error", err)
		}
		timer.Reset(interval)
	}
}

func (a *Agent) execute(ctx context.Context, spec MonitorSpec) model.CheckOutcome {
	timeout := time.Duration(spec.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	if model.MonitorKind(spec.Kind) == model.KindPlugin {
		if a.opts.Plugins == nil {
			return model.CheckOutcome{OK: false, Message: "check plugins are not available on this probe"}
		}
		checkCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		outcome, err := a.opts.Plugins.Check(checkCtx, spec.PluginID, spec.Target, spec.Config)
		if err != nil {
			return model.CheckOutcome{OK: false, Message: err.Error()}
		}
		return outcome
	}

	impl, ok := a.opts.Registry.Get(model.MonitorKind(spec.Kind))
	if !ok {
		return model.CheckOutcome{OK: false, Message: fmt.Sprintf("this probe cannot run checks of kind %q", spec.Kind)}
	}
	checkCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	result := impl.Check(checkCtx, checker.Request{
		MonitorID: spec.ID,
		Kind:      model.MonitorKind(spec.Kind),
		Address:   spec.Target,
		Options:   spec.Config,
		Timeout:   timeout,
	})
	return model.CheckOutcome{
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
}

func (a *Agent) flushLoop(ctx context.Context) {
	defer a.wg.Done()
	ticker := time.NewTicker(a.opts.FlushInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		a.flush(ctx)
	}
}

// flush uploads buffered results, oldest first, and only drops the ones the
// server accepted.
func (a *Agent) flush(ctx context.Context) {
	for {
		batch := a.buffer.Peek(500)
		if len(batch) == 0 {
			return
		}
		accepted, err := a.client.SubmitResults(ctx, batch)
		if err != nil {
			a.logger.Debug("could not upload results", "error", err, "buffered", a.buffer.Len())
			return
		}
		if accepted <= 0 {
			// The server refused every result in this batch; retrying forever
			// would stall the queue behind something it will never take.
			if err := a.buffer.Commit(len(batch)); err != nil {
				a.logger.Error("could not discard rejected results", "error", err)
			}
			a.logger.Warn("server rejected a batch of results", "count", len(batch))
			return
		}
		if err := a.buffer.Commit(accepted); err != nil {
			a.logger.Error("could not commit uploaded results", "error", err)
			return
		}
	}
}

// ensurePlugin downloads and installs a check plugin the server assigned.
func (a *Agent) ensurePlugin(ctx context.Context, spec PluginSpec) error {
	if !manifestIDPattern(spec.ID) {
		return fmt.Errorf("invalid plugin id %q", spec.ID)
	}
	dir := filepath.Join(a.opts.DataDir, "plugins", spec.ID)
	if installed, err := manifest.Load(dir); err == nil && installed.Version == spec.Version {
		return nil
	}

	payload, version, integrity, err := a.client.FetchPlugin(ctx, spec.ID)
	if err != nil {
		return err
	}
	if err := verifyPluginIntegrity(payload, integrity); err != nil {
		return err
	}

	staged := dir + ".staging"
	if err := os.RemoveAll(staged); err != nil {
		return fmt.Errorf("clear staging: %w", err)
	}
	if err := market.UnpackFlat(payload, staged); err != nil {
		os.RemoveAll(staged)
		return err
	}

	if err := os.RemoveAll(dir); err != nil {
		os.RemoveAll(staged)
		return fmt.Errorf("remove previous plugin: %w", err)
	}
	if err := os.Rename(staged, dir); err != nil {
		os.RemoveAll(staged)
		return fmt.Errorf("activate plugin: %w", err)
	}
	a.logger.Info("installed check plugin", "plugin", spec.ID, "version", version)
	return nil
}

func verifyPluginIntegrity(payload []byte, integrity string) error {
	digest, ok := strings.CutPrefix(integrity, "sha256-")
	if !ok {
		return fmt.Errorf("server sent no usable integrity hash for the plugin")
	}
	sum := sha256.Sum256(payload)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), digest) {
		return fmt.Errorf("downloaded plugin does not match its integrity hash")
	}
	return nil
}

func manifestIDPattern(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for i, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
		case r == '-' && i > 0:
		default:
			return false
		}
	}
	return true
}
