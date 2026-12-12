// Package runtime supervises the plugin worker subprocesses on the host side.
package runtime

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bangzi-dev/bangzi/internal/config"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/plugin/host"
	"github.com/bangzi-dev/bangzi/internal/plugin/ipc"
	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
	"github.com/bangzi-dev/bangzi/internal/plugin/worker"
	"github.com/bangzi-dev/bangzi/internal/secrets"
	"github.com/bangzi-dev/bangzi/internal/store"
	"github.com/bangzi-dev/bangzi/internal/textutil"
)

const (
	// MaxConsecutiveFailures disables a plugin once reached.
	MaxConsecutiveFailures = 5
	// defaultWorkerIdleTTL bounds how long an unused worker process is kept
	// resident. Every distinct plugin otherwise accumulates a whole spare Go
	// process for the life of the host, long after its last check rotated
	// away; respawning on the next call costs one worker start and compile.
	defaultWorkerIdleTTL = 10 * time.Minute
	// workerGrace is the extra time the host grants a worker to answer after its own interrupt fired.
	workerGrace = 5 * time.Second
	// defaultSleepMaxMs caps host.sleep when the caller passes nothing.
	defaultSleepMaxMs = 5000
	// maxLastErrorBytes keeps the stored error readable.
	maxLastErrorBytes = 2000
)

// ErrPluginDisabled is returned for a plugin that is installed but not enabled.
var ErrPluginDisabled = errors.New("runtime: plugin is disabled")

// VerdictError carries a failure the plugin itself reported. The plugin ran far
// enough to answer "I could not reach or authenticate to the target", which is a
// statement about the service, so the scheduler must still treat it as a failed
// check.
//
// Every other error leaving the runtime is a harness fault — the worker never
// started, the answer was unparseable, the call was cut off — and says nothing
// about the target.
type VerdictError struct{ msg string }

func (e *VerdictError) Error() string { return e.msg }

func verdictError(message string) error { return &VerdictError{msg: "plugin error: " + message} }

func isVerdict(err error) bool {
	var verdict *VerdictError
	return errors.As(err, &verdict)
}

// notMeasured marks everything except a plugin verdict as "no check happened".
// The cause stays in the chain: ErrPluginDisabled and the store sentinels mean
// something to the callers, and marking the check unmeasured must not erase them.
func notMeasured(err error) error {
	if err == nil || isVerdict(err) {
		return err
	}
	return fmt.Errorf("%w: %w", model.ErrCheckNotPerformed, err)
}

// Manager owns at most one live worker per plugin id.
type Manager struct {
	cfg    config.Config
	st     *store.Store
	logger *slog.Logger
	bin    string
	http   *http.Client

	mu      sync.Mutex
	workers map[string]*workerProc
	// callLocks serializes the calls of one plugin; see callLock.
	callLocks map[string]*sync.Mutex
	// accountMu serializes the read-modify-write of a plugin's failure state.
	accountMu sync.Mutex
	closed    bool
	// idleTTL is WorkerIdleTTL resolved at construction: zero after
	// resolution means reaping is disabled.
	idleTTL time.Duration
	stopCh  chan struct{}
}

// NewManager resolves the worker executable and prepares the pool.
func NewManager(cfg config.Config, st *store.Store, logger *slog.Logger) (*Manager, error) {
	bin := cfg.WorkerBin
	if bin == "" {
		self, err := os.Executable()
		if err != nil {
			return nil, fmt.Errorf("runtime: resolve worker binary: %w", err)
		}
		bin = self
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	idleTTL := cfg.WorkerIdleTTL
	if idleTTL == 0 {
		idleTTL = defaultWorkerIdleTTL
	}
	m := &Manager{
		cfg:       cfg,
		st:        st,
		logger:    logger,
		bin:       bin,
		http:      &http.Client{},
		workers:   map[string]*workerProc{},
		callLocks: map[string]*sync.Mutex{},
		idleTTL:   idleTTL,
		stopCh:    make(chan struct{}),
	}
	if idleTTL > 0 {
		go m.idleReaper()
	}
	return m, nil
}

// idleReaper periodically drops workers past their idle TTL. It outlives
// individual calls, so a plugin whose monitors were unassigned still gets
// its process back instead of squatting until the host exits.
func (m *Manager) idleReaper() {
	interval := m.idleTTL / 4
	if interval > time.Minute {
		interval = time.Minute
	}
	if interval < 10*time.Millisecond {
		interval = 10 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			m.reapIdle(time.Now())
		}
	}
}

// reapIdle kills every worker that is not mid-call and has been idle longer
// than the TTL. Workers in a call are never touched: their lastUsed only
// counts once the call ends.
func (m *Manager) reapIdle(now time.Time) {
	if m.idleTTL <= 0 {
		return
	}
	m.mu.Lock()
	var dead []*workerProc
	for id, proc := range m.workers {
		if proc.idleExpired(now, m.idleTTL) {
			delete(m.workers, id)
			dead = append(dead, proc)
		}
	}
	m.mu.Unlock()
	for _, proc := range dead {
		proc.kill()
	}
}

// SetHTTPClient replaces the client used for host.http calls, which is how an
// operator behind a proxy and a test that needs to intercept outbound requests
// both get there.
func (m *Manager) SetHTTPClient(client *http.Client) {
	if client == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.http = client
}

// Close kills every worker. The manager is unusable afterwards.
func (m *Manager) Close() {
	m.mu.Lock()
	alreadyClosed := m.closed
	m.closed = true
	procs := make([]*workerProc, 0, len(m.workers))
	for id, p := range m.workers {
		procs = append(procs, p)
		delete(m.workers, id)
	}
	stopCh := m.stopCh
	m.mu.Unlock()

	if !alreadyClosed && stopCh != nil {
		close(stopCh)
	}

	for _, p := range procs {
		p.kill()
	}
}

// TrialRun proves in a throwaway worker that a plugin compiles, initialises and exports what its kind needs.
func (m *Manager) TrialRun(ctx context.Context, dir string) error {
	man, err := manifest.Load(dir)
	if err != nil {
		return err
	}
	if err := man.Validate(); err != nil {
		return err
	}
	if man.Kind == model.PluginTheme {
		// A theme has no code to run.
		return nil
	}

	proc, err := m.spawn(ctx, man.ID)
	if err != nil {
		return err
	}
	defer proc.kill()

	exports, err := m.load(ctx, proc, dir, man)
	if err != nil {
		return err
	}
	for _, need := range requiredExports(man.Kind) {
		if !slices.Contains(exports, need) {
			return fmt.Errorf("runtime: plugin %s does not export %q", man.ID, need)
		}
	}
	return nil
}

// Notify invokes the notifier plugin's notify(event, config).
func (m *Manager) Notify(ctx context.Context, pluginID string, event model.Event, cfg json.RawMessage) error {
	_, err := m.run(ctx, pluginID, model.PluginNotifier, "notify", netTarget{}, cfg, func(man manifest.Manifest) (map[string]any, error) {
		if err := man.ValidateConfig(cfg); err != nil {
			return nil, err
		}
		return map[string]any{"event": event, "config": rawOrEmpty(cfg)}, nil
	})
	return err
}

// Test invokes the notifier plugin's test(config) and returns its message.
func (m *Manager) Test(ctx context.Context, pluginID string, cfg json.RawMessage) (string, error) {
	value, err := m.run(ctx, pluginID, model.PluginNotifier, "test", netTarget{}, cfg, func(man manifest.Manifest) (map[string]any, error) {
		if err := man.ValidateConfig(cfg); err != nil {
			return nil, err
		}
		return map[string]any{"config": rawOrEmpty(cfg)}, nil
	})
	if err != nil {
		return "", err
	}
	var out string
	if err := decodeInto(value, &out); err != nil {
		return "", m.fail(pluginID, err)
	}
	return out, nil
}

// Check invokes a check plugin's check(ctx) and decodes its outcome.
//
// An error that is not a plugin verdict carries model.ErrCheckNotPerformed: the
// plugin machinery failed, so the caller must not read the outcome as a
// statement about the monitored service.
func (m *Manager) Check(ctx context.Context, pluginID string, target string, cfg json.RawMessage) (model.CheckOutcome, error) {
	value, err := m.run(ctx, pluginID, model.PluginCheck, "check", parseNetTarget(target), cfg, func(man manifest.Manifest) (map[string]any, error) {
		if err := man.ValidateConfig(cfg); err != nil {
			return nil, err
		}
		return map[string]any{"ctx": map[string]any{"target": target, "config": rawOrEmpty(cfg)}}, nil
	})
	if err != nil {
		return model.CheckOutcome{}, notMeasured(err)
	}
	var out model.CheckOutcome
	if err := decodeInto(value, &out); err != nil {
		return model.CheckOutcome{}, notMeasured(m.fail(pluginID, err))
	}
	return out, nil
}

// Reload drops the live worker so the next call respawns it from a revalidated manifest.
func (m *Manager) Reload(ctx context.Context, pluginID string) error {
	dir, err := m.pluginDir(pluginID)
	if err != nil {
		return err
	}
	man, err := manifest.Load(dir)
	if err != nil {
		return err
	}
	if err := man.Validate(); err != nil {
		return err
	}
	m.dropWorker(pluginID)
	return nil
}

// Enable toggles a plugin and clears its failure state when enabling it.
func (m *Manager) Enable(ctx context.Context, pluginID string, enabled bool) error {
	if _, err := m.pluginDir(pluginID); err != nil {
		return err
	}
	if err := m.st.SetPluginEnabled(ctx, pluginID, enabled); err != nil {
		return fmt.Errorf("runtime: enable plugin: %w", err)
	}
	if !enabled {
		m.dropWorker(pluginID)
		return nil
	}
	if err := m.st.SetPluginStatus(ctx, pluginID, true, 0, ""); err != nil {
		return fmt.Errorf("runtime: reset plugin status: %w", err)
	}
	return nil
}

// callLock returns the mutex that serializes the calls of one plugin. A worker
// answers one call at a time on a single stream, so two callers sharing it
// would read each other's replies and hostcalls.
func (m *Manager) callLock(pluginID string) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	lock := m.callLocks[pluginID]
	if lock == nil {
		lock = &sync.Mutex{}
		m.callLocks[pluginID] = lock
	}
	return lock
}

// run performs one plugin call with failure accounting around it.
func (m *Manager) run(ctx context.Context, pluginID string, kind model.PluginKind, fn string, netAllowed netTarget, cfg json.RawMessage, build func(manifest.Manifest) (map[string]any, error)) (json.RawMessage, error) {
	lock := m.callLock(pluginID)
	lock.Lock()
	defer lock.Unlock()

	record, err := m.st.GetPlugin(ctx, pluginID)
	if err != nil {
		return nil, fmt.Errorf("runtime: plugin %s: %w", pluginID, err)
	}
	if record.Kind != kind {
		return nil, fmt.Errorf("runtime: plugin %s is a %s, not a %s", pluginID, record.Kind, kind)
	}
	if !record.Enabled {
		return nil, fmt.Errorf("%w: %s", ErrPluginDisabled, pluginID)
	}

	dir, err := m.pluginDir(pluginID)
	if err != nil {
		return nil, err
	}
	man, err := manifest.Load(dir)
	if err != nil {
		return nil, m.report(pluginID, err)
	}
	if err := man.Validate(); err != nil {
		return nil, m.report(pluginID, err)
	}
	if man.ID != pluginID {
		return nil, m.report(pluginID, fmt.Errorf("manifest id %q does not match plugin %q", man.ID, pluginID))
	}

	// A plugin error can echo the configuration it was given, so everything
	// that leaves this call is masked before it is stored or returned.
	redactor := secrets.NewRedactor()
	redactor.Add(secrets.ConfigValues(man.ConfigSchema, cfg)...)

	args, err := build(man)
	if err != nil {
		return nil, m.report(pluginID, redactError(redactor, err))
	}

	// Resolve the endpoint once, here, so a mistyped configuration is
	// reported without counting against the plugin and the invocation below
	// cannot re-derive a different answer.
	endpointHost, endpointPort := "", 0
	if man.Permissions.EndpointFields != nil {
		var err error
		endpointHost, endpointPort, err = man.Permissions.EndpointFields.Resolve(cfg)
		if err != nil {
			return nil, m.report(pluginID, err)
		}
	}

	value, err := m.invoke(ctx, pluginID, dir, man, fn, args, netAllowed, cfg, endpointHost, endpointPort, redactor)
	if err != nil {
		redacted := redactError(redactor, err)
		if isVerdict(err) {
			// The plugin did its job and reported a target that is unreachable
			// or refusing us. Fusing it off for an outage it did not cause
			// would silence every monitor that shares it.
			return nil, m.report(pluginID, redacted)
		}
		return nil, m.fail(pluginID, redacted)
	}
	m.succeed(pluginID)
	return value, nil
}

// invoke sends one call to the plugin worker and services its hostcalls.
func (m *Manager) invoke(ctx context.Context, pluginID, dir string, man manifest.Manifest, fn string, args map[string]any, netAllowed netTarget, cfg json.RawMessage, endpointHost string, endpointPort int, redactor *secrets.Redactor) (json.RawMessage, error) {
	proc, err := m.worker(ctx, pluginID, dir, man)
	if err != nil {
		return nil, err
	}
	// worker() marked the call active; clearing it here restarts the idle
	// clock the reaper measures from when this call actually finished.
	defer proc.endCall()

	// The worker outlives the call, so its redactor keeps every secret it has
	// ever seen; the per-call logger only needs the secrets of this config.
	proc.redactor.Add(secrets.ConfigValues(man.ConfigSchema, cfg)...)

	caps := &host.Capabilities{
		PluginID:       pluginID,
		Network:        man.Permissions.Network,
		NetAllowed:     netAllowed.host,
		NetAllowedPort: netAllowed.port,
		Store:          m.st,
		HTTPClient:     m.http,
		Logger:         slog.New(redactor.Handler(m.logger.Handler())),
		Deadline:       time.Now().Add(man.Timeout()),
		SleepMaxMs:     defaultSleepMaxMs,
	}
	caps.EndpointFields = man.Permissions.EndpointFields
	caps.EndpointHost = endpointHost
	caps.EndpointPort = endpointPort

	// A connection the plugin forgot to close must not outlive the call.
	defer caps.Close()

	deadline := caps.Deadline.Add(workerGrace)
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()

	id := proc.nextID()
	if err := proc.conn.SendCall(id, fn, args); err != nil {
		m.dropWorker(pluginID)
		return nil, fmt.Errorf("runtime: send call: %w", err)
	}

	for {
		env, err := proc.wait(ctx)
		if err != nil {
			m.dropWorker(pluginID)
			return nil, err
		}
		switch env.Type {
		case ipc.TypeResult:
			if env.ID != id {
				// The stream no longer lines up with this call, so the worker
				// cannot be trusted for the next one either.
				m.dropWorker(pluginID)
				return nil, fmt.Errorf("runtime: unexpected reply id %d", env.ID)
			}
			return env.Value, nil
		case ipc.TypeError:
			if env.ID != id {
				m.dropWorker(pluginID)
				return nil, fmt.Errorf("runtime: unexpected error id %d", env.ID)
			}
			return nil, verdictError(env.Message)
		case ipc.TypeHostCall:
			value, err := host.Dispatch(ctx, caps, env.API, env.Args)
			if err != nil {
				if sendErr := proc.conn.SendHostError(env.ID, err.Error()); sendErr != nil {
					m.dropWorker(pluginID)
					return nil, fmt.Errorf("runtime: send hosterror: %w", sendErr)
				}
				continue
			}
			if err := proc.conn.SendHostResult(env.ID, value); err != nil {
				m.dropWorker(pluginID)
				return nil, fmt.Errorf("runtime: send hostresult: %w", err)
			}
		default:
			m.dropWorker(pluginID)
			return nil, fmt.Errorf("runtime: unexpected envelope type %q", env.Type)
		}
	}
}

// worker returns a loaded worker for the plugin, spawning one if needed.
// A returned worker has its active-call count raised; the caller must pair
// it with endCall so the idle reaper can tell a serving worker from a
// squatting one.
func (m *Manager) worker(ctx context.Context, pluginID, dir string, man manifest.Manifest) (*workerProc, error) {
	m.mu.Lock()
	proc := m.workers[pluginID]
	if proc != nil && proc.alive() {
		proc.beginCall()
		m.mu.Unlock()
		return proc, nil
	}
	m.mu.Unlock()

	proc, err := m.spawn(ctx, pluginID)
	if err != nil {
		return nil, err
	}
	if _, err := m.load(ctx, proc, dir, man); err != nil {
		proc.kill()
		return nil, err
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		proc.kill()
		return nil, errors.New("runtime: manager is closed")
	}
	// Another goroutine may have won the race; keep a single live worker.
	if existing := m.workers[pluginID]; existing != nil && existing.alive() {
		m.mu.Unlock()
		proc.kill()
		existing.beginCall()
		return existing, nil
	}
	m.workers[pluginID] = proc
	proc.beginCall()
	m.mu.Unlock()
	return proc, nil
}

func (m *Manager) load(ctx context.Context, proc *workerProc, dir string, man manifest.Manifest) ([]string, error) {
	entry := filepath.Join(dir, manifest.EntryFile)
	id := proc.nextID()
	if err := proc.conn.SendLoad(id, man, entry); err != nil {
		return nil, fmt.Errorf("runtime: send load: %w", err)
	}

	loadCtx, cancel := context.WithTimeout(ctx, man.Timeout()+workerGrace)
	defer cancel()

	env, err := proc.wait(loadCtx)
	if err != nil {
		return nil, fmt.Errorf("runtime: load plugin: %w", err)
	}
	switch env.Type {
	case ipc.TypeResult:
		var res struct {
			Exports []string `json:"exports"`
		}
		if err := json.Unmarshal(env.Value, &res); err != nil {
			return nil, fmt.Errorf("runtime: load result: %w", err)
		}
		return res.Exports, nil
	case ipc.TypeError:
		return nil, fmt.Errorf("runtime: load plugin: %s", env.Message)
	default:
		return nil, fmt.Errorf("runtime: unexpected envelope type %q during load", env.Type)
	}
}

// spawn starts a worker subprocess and starts its reader goroutines.
func (m *Manager) spawn(ctx context.Context, pluginID string) (*workerProc, error) {
	if _, err := os.Stat(m.bin); err != nil {
		return nil, fmt.Errorf("runtime: worker binary %s: %w", m.bin, err)
	}

	cmd := exec.Command(m.bin, "plugin-worker")
	cmd.Env = worker.Env(m.cfg.MaxWorkerMemoryMB)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("runtime: worker stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("runtime: worker stdout: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, fmt.Errorf("runtime: worker stderr: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("runtime: start worker: %w", err)
	}

	proc := &workerProc{
		pluginID: pluginID,
		redactor: secrets.NewRedactor(),
		cmd:      cmd,
		stdin:    stdin,
		conn:     ipc.NewConn(stdout, stdin),
		recv:     make(chan recvResult, 8),
		exited:   make(chan struct{}),
	}
	go proc.readLoop()
	go proc.stderrLoop(stderr, slog.New(proc.redactor.Handler(m.logger.Handler())))
	go func() {
		err := cmd.Wait()
		proc.mu.Lock()
		proc.exitErr = err
		proc.mu.Unlock()
		close(proc.exited)
	}()
	return proc, nil
}

func (m *Manager) pluginDir(pluginID string) (string, error) {
	if !manifest.ValidID(pluginID) {
		return "", fmt.Errorf("runtime: invalid plugin id %q", pluginID)
	}
	base := m.cfg.PluginsDir()
	dir := filepath.Join(base, pluginID)
	// The id pattern already forbids separators; this is the belt to that brace.
	if filepath.Dir(dir) != filepath.Clean(base) {
		return "", fmt.Errorf("runtime: plugin id %q escapes the plugins directory", pluginID)
	}
	return dir, nil
}

func (m *Manager) dropWorker(pluginID string) {
	m.mu.Lock()
	proc := m.workers[pluginID]
	delete(m.workers, pluginID)
	m.mu.Unlock()
	if proc != nil {
		proc.kill()
	}
}

// report records why a call was refused without counting it as a plugin
// fault. A mistyped config or an unreadable manifest is something the operator
// has to fix, and disabling the plugin would only hide it.
func (m *Manager) report(pluginID string, cause error) error {
	m.accountMu.Lock()
	defer m.accountMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	record, err := m.st.GetPlugin(ctx, pluginID)
	if err != nil {
		m.logger.Error("plugin status update failed", "plugin", pluginID, "error", err)
		return cause
	}
	if err := m.st.SetPluginStatus(ctx, pluginID, record.Enabled, record.FailureCount, textutil.Truncate(cause.Error(), maxLastErrorBytes)); err != nil {
		m.logger.Error("plugin status update failed", "plugin", pluginID, "error", err)
	}
	return cause
}

func (m *Manager) fail(pluginID string, cause error) error {
	m.accountMu.Lock()
	defer m.accountMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	record, err := m.st.GetPlugin(ctx, pluginID)
	if err != nil {
		m.logger.Error("plugin failure accounting failed", "plugin", pluginID, "error", err)
		return cause
	}
	count := record.FailureCount + 1
	enabled := record.Enabled
	if count >= MaxConsecutiveFailures {
		enabled = false
		m.dropWorker(pluginID)
		m.logger.Error("plugin disabled after repeated failures", "plugin", pluginID, "failures", count, "error", cause)
	}
	if err := m.st.SetPluginStatus(ctx, pluginID, enabled, count, textutil.Truncate(cause.Error(), maxLastErrorBytes)); err != nil {
		m.logger.Error("plugin failure accounting failed", "plugin", pluginID, "error", err)
	}
	return cause
}

func (m *Manager) succeed(pluginID string) {
	m.accountMu.Lock()
	defer m.accountMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	record, err := m.st.GetPlugin(ctx, pluginID)
	if err != nil || (record.FailureCount == 0 && record.LastError == "") {
		return
	}
	if err := m.st.SetPluginStatus(ctx, pluginID, record.Enabled, 0, ""); err != nil {
		m.logger.Warn("plugin success accounting failed", "plugin", pluginID, "error", err)
	}
}

func requiredExports(kind model.PluginKind) []string {
	switch kind {
	case model.PluginNotifier:
		return []string{"notify"}
	case model.PluginCheck:
		return []string{"check"}
	default:
		return nil
	}
}

func decodeInto(value json.RawMessage, out any) error {
	if len(value) == 0 || string(value) == "null" {
		return nil
	}
	switch target := out.(type) {
	case *string:
		var s string
		if err := json.Unmarshal(value, &s); err != nil {
			// A plugin may answer with an object; keep the raw document rather than losing the information.
			*target = string(value)
			return nil
		}
		*target = s
		return nil
	default:
		if err := json.Unmarshal(value, out); err != nil {
			return fmt.Errorf("runtime: decode plugin result: %w", err)
		}
		return nil
	}
}

func rawOrEmpty(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage("{}")
	}
	return raw
}

// netTarget is the endpoint a check plugin is pinned to.
type netTarget struct {
	host string
	port int
}

// parseNetTarget splits a monitor target into the host and port a check plugin
// may reach. A target without a port pins only the host.
func parseNetTarget(target string) netTarget {
	host, portText, err := net.SplitHostPort(target)
	if err != nil {
		return netTarget{host: target}
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		return netTarget{host: host}
	}
	return netTarget{host: host, port: port}
}

// redactedError replaces the message while keeping the original reachable, so
// errors.Is still works for callers that look for a sentinel.
type redactedError struct {
	err  error
	text string
}

func (e *redactedError) Error() string { return e.text }

func (e *redactedError) Unwrap() error { return e.err }

func redactError(redactor *secrets.Redactor, err error) error {
	if err == nil {
		return nil
	}
	text := redactor.String(err.Error())
	if text == err.Error() {
		return err
	}
	return &redactedError{err: err, text: text}
}

type recvResult struct {
	env ipc.Envelope
	err error
}

type workerProc struct {
	pluginID string
	redactor *secrets.Redactor
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	conn     *ipc.Conn
	recv     chan recvResult
	exited   chan struct{}

	mu      sync.Mutex
	ids     uint64
	killed  bool
	exitErr error
	// calls counts invocations currently running on this worker and
	// lastUsed stamps the last begin/end of one; both are guarded by mu and
	// together tell the idle reaper what may be dropped.
	calls    int
	lastUsed time.Time
}

// beginCall marks a worker active. It is called under the manager mutex when
// the worker is handed out, so the reaper (which also takes that mutex to
// collect victims) cannot kill it in the hand-out window.
func (p *workerProc) beginCall() {
	p.mu.Lock()
	p.calls++
	p.lastUsed = time.Now()
	p.mu.Unlock()
}

// endCall marks an invocation finished and restarts its idle clock.
func (p *workerProc) endCall() {
	p.mu.Lock()
	if p.calls > 0 {
		p.calls--
	}
	p.lastUsed = time.Now()
	p.mu.Unlock()
}

func (p *workerProc) idleExpired(now time.Time, ttl time.Duration) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls == 0 && !p.lastUsed.IsZero() && now.Sub(p.lastUsed) > ttl
}

func (p *workerProc) nextID() uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ids++
	return p.ids
}

func (p *workerProc) readLoop() {
	for {
		env, err := p.conn.Recv()
		res := recvResult{env: env, err: err}
		select {
		case p.recv <- res:
		case <-p.exited:
			return
		}
		if err != nil {
			return
		}
	}
}

func (p *workerProc) stderrLoop(r io.Reader, logger *slog.Logger) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 8<<10), 64<<10)
	for sc.Scan() {
		logger.Warn("plugin worker stderr", "plugin", p.pluginID, "line", strings.TrimSpace(sc.Text()))
	}
}

// wait returns the next envelope or fails when the worker dies or the deadline passes.
func (p *workerProc) wait(ctx context.Context) (ipc.Envelope, error) {
	select {
	case res := <-p.recv:
		if res.err != nil {
			return ipc.Envelope{}, p.deadErr()
		}
		return res.env, nil
	case <-p.exited:
		// Drain whatever the reader already buffered before reporting death.
		select {
		case res := <-p.recv:
			if res.err == nil {
				return res.env, nil
			}
		default:
		}
		return ipc.Envelope{}, p.deadErr()
	case <-ctx.Done():
		p.kill()
		return ipc.Envelope{}, fmt.Errorf("runtime: worker did not answer: %w", ctx.Err())
	}
}

func (p *workerProc) deadErr() error {
	p.mu.Lock()
	err := p.exitErr
	p.mu.Unlock()
	if err != nil {
		return fmt.Errorf("runtime: worker exited: %w", err)
	}
	return errors.New("runtime: worker connection closed")
}

func (p *workerProc) alive() bool {
	select {
	case <-p.exited:
		return false
	default:
		return true
	}
}

// kill terminates the worker; it is safe to call more than once.
func (p *workerProc) kill() {
	p.mu.Lock()
	already := p.killed
	p.killed = true
	p.mu.Unlock()
	if already {
		return
	}
	p.stdin.Close()
	if p.cmd.Process != nil {
		p.cmd.Process.Kill()
	}
	<-p.exited
}
