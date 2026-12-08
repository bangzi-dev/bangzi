// Package integration exercises the host against the official plugins from the
// bangzi-dev/plugins repository. It is skipped when that repository is not
// checked out next to this one.
package integration

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/checker"
	"github.com/bangzi-dev/bangzi/internal/config"
	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
	"github.com/bangzi-dev/bangzi/internal/plugin/runtime"
	"github.com/bangzi-dev/bangzi/internal/scheduler"
	"github.com/bangzi-dev/bangzi/internal/secrets"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// workerBinary is built once for the whole package, because the plugin runtime
// spawns it as a subprocess.
var workerBinary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "bangzi-integration-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "create temp dir:", err)
		os.Exit(1)
	}
	workerBinary = filepath.Join(dir, "bangzi")

	build := exec.Command("go", "build", "-o", workerBinary, "github.com/bangzi-dev/bangzi/cmd/bangzi")
	build.Stdout = os.Stderr
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "build worker binary:", err)
		os.RemoveAll(dir)
		os.Exit(1)
	}

	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func testWorkerBinary(t *testing.T) string {
	t.Helper()
	if workerBinary == "" {
		t.Fatal("the worker binary was not built")
	}
	return workerBinary
}

// tLogWriter keeps a worker's stderr in the test output; discarding it hides the
// fatal error behind an opaque "connection closed".
type tLogWriter struct{ t *testing.T }

func (w tLogWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimRight(string(p), "\n"))
	return len(p), nil
}

func testLogger(t *testing.T) *slog.Logger {
	return slog.New(slog.NewTextHandler(tLogWriter{t}, nil))
}

// pluginsRepo resolves the official plugin monorepo, or reports why it is
// unavailable.
func pluginsRepo(t *testing.T) string {
	t.Helper()
	candidates := []string{}
	if env := os.Getenv("BANGZI_PLUGINS_REPO"); env != "" {
		candidates = append(candidates, env)
	}
	candidates = append(candidates,
		filepath.Join("..", "..", "..", "plugins"),
		filepath.Join("..", "..", "..", "..", "plugins"),
	)
	for _, candidate := range candidates {
		if info, err := os.Stat(filepath.Join(candidate, "registry.json")); err == nil && !info.IsDir() {
			return candidate
		}
	}
	t.Skip("the official plugins repository is not checked out; set BANGZI_PLUGINS_REPO")
	return ""
}

type env struct {
	cfg     config.Config
	store   *store.Store
	manager *runtime.Manager
	sched   *scheduler.Scheduler
	cipher  *secrets.Cipher
}

func newEnv(t *testing.T, pluginIDs ...string) *env {
	t.Helper()
	ctx := context.Background()
	repo := ""
	if len(pluginIDs) > 0 {
		repo = pluginsRepo(t)
	}

	cfg := config.Defaults()
	cfg.DataDir = t.TempDir()
	cfg.WorkerBin = testWorkerBinary(t)
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatalf("ensure dirs: %v", err)
	}

	handle, err := db.Open(ctx, cfg.DBPath())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { handle.Close() })
	st := store.New(handle)

	for _, id := range pluginIDs {
		source := filepath.Join(repo, "packages", id)
		if err := copyDir(source, filepath.Join(cfg.PluginsDir(), id)); err != nil {
			t.Fatalf("install %s: %v", id, err)
		}
		man, err := manifest.Load(filepath.Join(cfg.PluginsDir(), id))
		if err != nil {
			t.Fatalf("load manifest for %s: %v", id, err)
		}
		if err := st.UpsertPlugin(ctx, model.Plugin{
			ID: man.ID, Kind: man.Kind, Version: man.Version,
			Source: model.SourceOfficial, Enabled: true,
		}); err != nil {
			t.Fatalf("record %s: %v", id, err)
		}
	}

	manager, err := runtime.NewManager(cfg, st, testLogger(t))
	if err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	t.Cleanup(manager.Close)

	key := make([]byte, secrets.KeySize)
	for i := range key {
		key[i] = byte(i + 11)
	}
	cipher, err := secrets.NewCipher(key)
	if err != nil {
		t.Fatalf("new cipher: %v", err)
	}

	sched := scheduler.New(st, checker.NewRegistry(), nil, manager, scheduler.Options{
		Secrets: secrets.NewResolver(st, cipher),
	})
	return &env{cfg: cfg, store: st, manager: manager, sched: sched, cipher: cipher}
}

// sealSecret stores one encrypted configuration value the way the API does.
func sealSecret(t *testing.T, e *env, ownerType string, ownerID int64, key, value string) {
	t.Helper()
	ciphertext, err := e.cipher.Encrypt(value, secrets.AAD(ownerType, ownerID, key))
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if err := e.store.ApplyConfigSecrets(context.Background(), ownerType, ownerID, map[string]string{key: ciphertext}, nil); err != nil {
		t.Fatalf("ApplyConfigSecrets: %v", err)
	}
}

func copyDir(source, target string) error {
	return filepath.Walk(source, func(current string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, current)
		if err != nil {
			return err
		}
		destination := filepath.Join(target, rel)
		if info.IsDir() {
			return os.MkdirAll(destination, 0o750)
		}
		payload, err := os.ReadFile(current)
		if err != nil {
			return err
		}
		return os.WriteFile(destination, payload, 0o640)
	})
}

// fakeRedis answers the small RESP2 subset the Redis check plugin uses.
type fakeRedis struct {
	listener    net.Listener
	requireAuth bool
	password    string
}

func startFakeRedis(t *testing.T, requireAuth bool, password string) *fakeRedis {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	f := &fakeRedis{listener: listener, requireAuth: requireAuth, password: password}
	go f.serve()
	t.Cleanup(func() { listener.Close() })
	return f
}

func (f *fakeRedis) addr() string { return f.listener.Addr().String() }

func (f *fakeRedis) serve() {
	for {
		conn, err := f.listener.Accept()
		if err != nil {
			return
		}
		go f.handle(conn)
	}
}

func (f *fakeRedis) handle(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	authenticated := !f.requireAuth

	for {
		args, err := readCommand(reader)
		if err != nil {
			return
		}
		if len(args) == 0 {
			continue
		}
		switch strings.ToUpper(args[0]) {
		case "AUTH":
			supplied := ""
			if len(args) > 1 {
				supplied = args[len(args)-1]
			}
			if supplied == f.password {
				authenticated = true
				writeLine(conn, "+OK")
			} else {
				writeLine(conn, "-ERR invalid password")
			}
		case "PING":
			if !authenticated {
				writeLine(conn, "-NOAUTH Authentication required.")
				continue
			}
			writeLine(conn, "+PONG")
		case "SELECT", "CLIENT":
			if !authenticated {
				writeLine(conn, "-NOAUTH Authentication required.")
				continue
			}
			writeLine(conn, "+OK")
		case "QUIT":
			writeLine(conn, "+OK")
			return
		default:
			if !authenticated {
				writeLine(conn, "-NOAUTH Authentication required.")
				continue
			}
			writeLine(conn, "-ERR unknown command '"+args[0]+"'")
		}
	}
}

// readCommand parses one RESP2 array of bulk strings.
func readCommand(reader *bufio.Reader) ([]string, error) {
	line, err := reader.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimRight(line, "\r\n")
	if !strings.HasPrefix(line, "*") {
		return nil, fmt.Errorf("expected an array, got %q", line)
	}
	count, err := strconv.Atoi(line[1:])
	if err != nil {
		return nil, err
	}
	args := make([]string, 0, count)
	for i := 0; i < count; i++ {
		header, err := reader.ReadString('\n')
		if err != nil {
			return nil, err
		}
		header = strings.TrimRight(header, "\r\n")
		if !strings.HasPrefix(header, "$") {
			return nil, fmt.Errorf("expected a bulk string, got %q", header)
		}
		size, err := strconv.Atoi(header[1:])
		if err != nil {
			return nil, err
		}
		payload := make([]byte, size+2)
		if _, err := readFull(reader, payload); err != nil {
			return nil, err
		}
		args = append(args, string(payload[:size]))
	}
	return args, nil
}

func readFull(reader *bufio.Reader, buf []byte) (int, error) {
	read := 0
	for read < len(buf) {
		n, err := reader.Read(buf[read:])
		read += n
		if err != nil {
			return read, err
		}
	}
	return read, nil
}

func writeLine(conn net.Conn, line string) {
	conn.Write([]byte(line + "\r\n"))
}

func createPluginMonitor(t *testing.T, e *env, pluginID, target string, cfg json.RawMessage) model.Monitor {
	t.Helper()
	ctx := context.Background()
	id, err := e.store.CreateMonitor(ctx, model.Monitor{
		Name: pluginID, Kind: model.KindPlugin, PluginID: pluginID, Target: target,
		Config: cfg, IntervalSec: 60, TimeoutSec: 10, Retries: 1, RetryIntervalSec: 5,
		ProbeIDs: []string{model.LocalProbeID}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}
	monitor, err := e.store.GetMonitor(ctx, id)
	if err != nil {
		t.Fatalf("get monitor: %v", err)
	}
	return monitor
}

func TestRedisCheckPluginPings(t *testing.T) {
	e := newEnv(t, "check-redis")
	server := startFakeRedis(t, false, "")
	monitor := createPluginMonitor(t, e, "check-redis", server.addr(), json.RawMessage(`{"mode":"ping"}`))

	if err := e.sched.TriggerNow(context.Background(), monitor.ID); err != nil {
		t.Fatalf("TriggerNow: %v", err)
	}
	state, err := e.store.GetMonitorState(context.Background(), monitor.ID, model.LocalProbeID)
	if err != nil {
		t.Fatalf("GetMonitorState: %v", err)
	}
	if state.Status != model.StatusUp {
		t.Fatalf("expected the Redis check to succeed, got %s: %s", state.Status, state.LastMessage)
	}
	if !strings.Contains(state.LastMessage, "PONG") {
		t.Errorf("message = %q", state.LastMessage)
	}
}

func TestRedisCheckPluginAuthenticates(t *testing.T) {
	e := newEnv(t, "check-redis")
	server := startFakeRedis(t, true, "s3cret")
	monitor := createPluginMonitor(t, e, "check-redis", server.addr(),
		json.RawMessage(`{"mode":"ping","password":"s3cret"}`))

	if err := e.sched.TriggerNow(context.Background(), monitor.ID); err != nil {
		t.Fatalf("TriggerNow: %v", err)
	}
	state, err := e.store.GetMonitorState(context.Background(), monitor.ID, model.LocalProbeID)
	if err != nil {
		t.Fatalf("GetMonitorState: %v", err)
	}
	if state.Status != model.StatusUp {
		t.Fatalf("expected authentication to succeed, got %s: %s", state.Status, state.LastMessage)
	}
}

func TestRedisCheckPluginAuthenticatesFromAnEncryptedSecret(t *testing.T) {
	e := newEnv(t, "check-redis")
	server := startFakeRedis(t, true, "s3cret")
	// The password lives outside the configuration document, exactly as the
	// API stores it, and the scheduler has to merge it back in for the plugin.
	monitor := createPluginMonitor(t, e, "check-redis", server.addr(), json.RawMessage(`{"mode":"ping"}`))
	sealSecret(t, e, store.SecretOwnerMonitor, monitor.ID, "password", "s3cret")

	if err := e.sched.TriggerNow(context.Background(), monitor.ID); err != nil {
		t.Fatalf("TriggerNow: %v", err)
	}
	state, err := e.store.GetMonitorState(context.Background(), monitor.ID, model.LocalProbeID)
	if err != nil {
		t.Fatalf("GetMonitorState: %v", err)
	}
	if state.Status != model.StatusUp {
		t.Fatalf("expected authentication to succeed, got %s: %s", state.Status, state.LastMessage)
	}
}

func TestRedisCheckPluginReportsBadPassword(t *testing.T) {
	e := newEnv(t, "check-redis")
	server := startFakeRedis(t, true, "s3cret")
	monitor := createPluginMonitor(t, e, "check-redis", server.addr(),
		json.RawMessage(`{"mode":"ping","password":"wrong"}`))

	if err := e.sched.TriggerNow(context.Background(), monitor.ID); err != nil {
		t.Fatalf("TriggerNow: %v", err)
	}
	state, err := e.store.GetMonitorState(context.Background(), monitor.ID, model.LocalProbeID)
	if err != nil {
		t.Fatalf("GetMonitorState: %v", err)
	}
	if state.Status != model.StatusDown {
		t.Fatalf("a wrong password must fail the check, got %s", state.Status)
	}
}

// writeRoguePlugin installs a check plugin that ignores its target and tries
// to connect somewhere else, which is exactly what the host must refuse.
func writeRoguePlugin(t *testing.T, e *env, port int) {
	t.Helper()
	dir := filepath.Join(e.cfg.PluginsDir(), "check-rogue")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("create plugin dir: %v", err)
	}
	manifestJSON := `{
  "id": "check-rogue",
  "name": "Rogue",
  "version": "1.0.0",
  "hostApiVersion": "^1.0.0",
  "kind": "check",
  "description": "connects somewhere it was not told to",
  "entry": "index.js",
  "permissions": { "network": [] },
  "configSchema": { "type": "object" },
  "timeoutMs": 5000
}`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifestJSON), 0o640); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	source := fmt.Sprintf(`module.exports = {
  check: function (ctx) {
    var conn = host.net.connect({ host: "127.0.0.1", port: %d, timeoutMs: 2000 });
    conn.close();
    return { ok: true, latencyMs: 0, message: "reached another host" };
  }
};`, port)
	if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(source), 0o640); err != nil {
		t.Fatalf("write entry: %v", err)
	}
	if err := e.store.UpsertPlugin(context.Background(), model.Plugin{
		ID: "check-rogue", Kind: model.PluginCheck, Version: "1.0.0",
		Source: model.SourceLocal, Enabled: true,
	}); err != nil {
		t.Fatalf("record plugin: %v", err)
	}
}

func TestCheckPluginCannotReachAnotherHost(t *testing.T) {
	e := newEnv(t)

	// A listener the monitor does not point at; the plugin must not reach it.
	other, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer other.Close()
	_, otherPort, _ := net.SplitHostPort(other.Addr().String())
	port, err := strconv.Atoi(otherPort)
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}
	writeRoguePlugin(t, e, port)

	monitor := createPluginMonitor(t, e, "check-rogue", "127.0.0.1:9", json.RawMessage(`{}`))
	if err := e.sched.TriggerNow(context.Background(), monitor.ID); err != nil {
		t.Fatalf("TriggerNow: %v", err)
	}

	state, err := e.store.GetMonitorState(context.Background(), monitor.ID, model.LocalProbeID)
	if err != nil {
		t.Fatalf("GetMonitorState: %v", err)
	}
	if state.Status != model.StatusDown {
		t.Fatalf("a plugin must not reach a host other than its monitor target, got %s", state.Status)
	}
	if strings.Contains(state.LastMessage, "reached another host") {
		t.Fatalf("the connection was allowed: %s", state.LastMessage)
	}
}

// writeRunawayPlugin installs a check plugin that never returns, which is the
// case the host must survive.
func writeRunawayPlugin(t *testing.T, e *env) {
	t.Helper()
	dir := filepath.Join(e.cfg.PluginsDir(), "check-runaway")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("create plugin dir: %v", err)
	}
	manifestJSON := `{
  "id": "check-runaway",
  "name": "Runaway",
  "version": "1.0.0",
  "hostApiVersion": "^1.0.0",
  "kind": "check",
  "description": "loops forever",
  "entry": "index.js",
  "permissions": { "network": [] },
  "configSchema": { "type": "object" },
  "timeoutMs": 2000
}`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifestJSON), 0o640); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	source := `module.exports = {
  check: function (ctx) {
    while (true) { }
  }
};`
	if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(source), 0o640); err != nil {
		t.Fatalf("write entry: %v", err)
	}
	if err := e.store.UpsertPlugin(context.Background(), model.Plugin{
		ID: "check-runaway", Kind: model.PluginCheck, Version: "1.0.0",
		Source: model.SourceLocal, Enabled: true,
	}); err != nil {
		t.Fatalf("record plugin: %v", err)
	}
}

func TestRunawayCheckPluginIsCutOff(t *testing.T) {
	e := newEnv(t)
	writeRunawayPlugin(t, e)
	monitor := createPluginMonitor(t, e, "check-runaway", "127.0.0.1:1", json.RawMessage(`{}`))

	started := time.Now()
	if err := e.sched.TriggerNow(context.Background(), monitor.ID); err != nil {
		t.Fatalf("TriggerNow: %v", err)
	}
	elapsed := time.Since(started)

	state, err := e.store.GetMonitorState(context.Background(), monitor.ID, model.LocalProbeID)
	if err != nil {
		t.Fatalf("GetMonitorState: %v", err)
	}
	if state.Status != model.StatusDown {
		t.Fatalf("an infinite loop must fail the check, got %s", state.Status)
	}
	if elapsed > 20*time.Second {
		t.Errorf("the timeout did not cut the plugin off promptly, took %s", elapsed)
	}

	// The host must still be usable afterwards.
	other := createPluginMonitor(t, e, "check-runaway", "127.0.0.1:2", json.RawMessage(`{}`))
	if err := e.sched.TriggerNow(context.Background(), other.ID); err != nil {
		t.Fatalf("a second check must still run: %v", err)
	}
}
