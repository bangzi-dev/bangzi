package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/config"
	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// workerBin is built once for the whole package so the tests stay
// self-contained.
var workerBin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "bangzi-worker-bin")
	if err != nil {
		fmt.Fprintln(os.Stderr, "temp dir:", err)
		os.Exit(1)
	}
	workerBin = filepath.Join(dir, "bangzi-worker")
	// The tests drive the real dedicated worker binary, not a test double.
	build := exec.Command("go", "build", "-o", workerBin, "../../../cmd/bangzi-worker")
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build worker: %v\n%s", err, out)
		os.RemoveAll(dir)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// tLogWriter routes a worker's stderr into the test log. Discarding it turns
// every worker crash into an opaque "connection closed".
type tLogWriter struct{ t *testing.T }

func (w tLogWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimRight(string(p), "\n"))
	return len(p), nil
}

type fixture struct {
	m   *Manager
	st  *store.Store
	cfg config.Config
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	return newFixtureWithBin(t, workerBin)
}

func newFixtureWithBin(t *testing.T, bin string) *fixture {
	t.Helper()
	cfg := config.Defaults()
	cfg.DataDir = t.TempDir()
	cfg.WorkerBin = bin
	cfg.MaxWorkerMemoryMB = 256
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatalf("ensure dirs: %v", err)
	}

	handle, err := db.Open(context.Background(), cfg.DBPath())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { handle.Close() })

	st := store.New(handle)
	logger := slog.New(slog.NewTextHandler(tLogWriter{t}, nil))
	m, err := NewManager(cfg, st, logger)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(m.Close)
	return &fixture{m: m, st: st, cfg: cfg}
}

func (f *fixture) install(t *testing.T, id string, kind model.PluginKind, man, src string) string {
	t.Helper()
	dir := filepath.Join(f.cfg.PluginsDir(), id)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(man), 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(src), 0o600); err != nil {
		t.Fatalf("write entry: %v", err)
	}
	if err := f.st.UpsertPlugin(context.Background(), model.Plugin{
		ID: id, Kind: kind, Version: "1.0.0", Source: model.SourceLocal, Enabled: true,
	}); err != nil {
		t.Fatalf("upsert plugin: %v", err)
	}
	return dir
}

func notifierManifest(id string, network []string, timeoutMs int) string {
	net, _ := json.Marshal(network)
	return fmt.Sprintf(`{
  "id": %q,
  "name": "Test Notifier",
  "version": "1.0.0",
  "hostApiVersion": "^1.0.0",
  "kind": "notifier",
  "entry": "index.js",
  "permissions": {"network": %s},
  "configSchema": {"type": "object"},
  "timeoutMs": %d
}`, id, net, timeoutMs)
}

func testEvent() model.Event {
	return model.Event{
		Type:       model.EventDown,
		Monitor:    model.EventMonitor{ID: 7, Name: "api", URL: "https://api.test", Kind: model.KindHTTP},
		Check:      model.EventCheck{Status: "down", Error: "timeout"},
		OccurredAt: time.Now().UTC(),
	}
}

func TestNotifySuccess(t *testing.T) {
	f := newFixture(t)
	f.install(t, "ok-notifier", model.PluginNotifier, notifierManifest("ok-notifier", []string{"allowed.test"}, 5000), `
module.exports = {
  notify: function (event, config) {
    host.log.info("notifying " + event.monitor.name);
    host.kv.set("last", event.monitor.name);
    return { delivered: true };
  },
  test: function (config) { return "test ok"; }
};`)

	if err := f.m.Notify(context.Background(), "ok-notifier", testEvent(), json.RawMessage(`{}`)); err != nil {
		t.Fatalf("Notify: %v", err)
	}
	got, err := f.st.KVGet(context.Background(), "ok-notifier", "last")
	if err != nil {
		t.Fatalf("KVGet: %v", err)
	}
	if got != "api" {
		t.Fatalf("kv value = %q, want %q", got, "api")
	}

	msg, err := f.m.Test(context.Background(), "ok-notifier", json.RawMessage(`{}`))
	if err != nil || msg != "test ok" {
		t.Fatalf("Test = %q, %v", msg, err)
	}

	record, err := f.st.GetPlugin(context.Background(), "ok-notifier")
	if err != nil {
		t.Fatalf("GetPlugin: %v", err)
	}
	if record.FailureCount != 0 || record.LastError != "" {
		t.Fatalf("a successful call must leave a clean record: %+v", record)
	}
}

func TestNotifyPluginThrows(t *testing.T) {
	f := newFixture(t)
	f.install(t, "bad-notifier", model.PluginNotifier, notifierManifest("bad-notifier", []string{"allowed.test"}, 5000), `
module.exports = { notify: function () { throw new Error("boom from plugin"); } };`)

	err := f.m.Notify(context.Background(), "bad-notifier", testEvent(), json.RawMessage(`{}`))
	if err == nil || !strings.Contains(err.Error(), "boom from plugin") {
		t.Fatalf("Notify error = %v", err)
	}

	record, _ := f.st.GetPlugin(context.Background(), "bad-notifier")
	if record.FailureCount != 0 || record.LastError == "" {
		t.Fatalf("a destination refusing us is not a plugin fault: %+v", record)
	}
}

func TestNotifyHTTPPostRejectedByHost(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write([]byte("ok"))
	}))
	defer srv.Close()

	f := newFixture(t)
	f.install(t, "http-notifier", model.PluginNotifier, notifierManifest("http-notifier", []string{"allowed.test"}, 5000), `
module.exports = {
  notify: function (event, config) {
    var res = host.http.post(config.url, { headers: { "Content-Type": "application/json" }, body: JSON.stringify({ a: 1 }) });
    return { status: res.status };
  }
};`)

	cfg := json.RawMessage(fmt.Sprintf(`{"url":%q}`, srv.URL))
	err := f.m.Notify(context.Background(), "http-notifier", testEvent(), cfg)
	if err == nil || !strings.Contains(err.Error(), "whitelist") {
		t.Fatalf("a non-whitelisted host must be rejected by the host, got %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("the request must never leave the host, hits = %d", hits.Load())
	}
}

func TestNotifyTimeoutKillsWorkerAndHostSurvives(t *testing.T) {
	f := newFixture(t)
	f.install(t, "spin-notifier", model.PluginNotifier, notifierManifest("spin-notifier", []string{"allowed.test"}, 500), `
module.exports = {
  notify: function (event, config) {
    var seen = host.kv.get("attempts");
    if (seen === "") {
      host.kv.set("attempts", "1");
      while (true) {}
    }
    return { second: true };
  }
};`)

	start := time.Now()
	err := f.m.Notify(context.Background(), "spin-notifier", testEvent(), json.RawMessage(`{}`))
	if err == nil {
		t.Fatal("an infinite loop must fail the call")
	}
	if elapsed := time.Since(start); elapsed > 20*time.Second {
		t.Fatalf("the host waited %s for an interrupted call", elapsed)
	}

	// The killed worker must be respawned and the host must still work.
	if err := f.m.Notify(context.Background(), "spin-notifier", testEvent(), json.RawMessage(`{}`)); err != nil {
		t.Fatalf("second Notify after a killed worker: %v", err)
	}
	record, _ := f.st.GetPlugin(context.Background(), "spin-notifier")
	if record.FailureCount != 0 {
		t.Fatalf("a successful call must reset the failure count: %+v", record)
	}
}

// A plugin the host cannot run at all is the case the fuse exists for.
func TestBrokenPluginInstallTripsTheFuse(t *testing.T) {
	f := newFixture(t)
	dir := f.install(t, "broken", model.PluginCheck, checkManifest("broken", 5000, `{"type": "object"}`),
		`module.exports = { check: function () { return "not an outcome"; } };`)
	if err := os.Remove(filepath.Join(dir, "index.js")); err != nil {
		t.Fatalf("remove entry: %v", err)
	}

	for i := 1; i <= MaxConsecutiveFailures; i++ {
		_, err := f.m.Check(context.Background(), "broken", "127.0.0.1:9", json.RawMessage(`{}`))
		if !errors.Is(err, model.ErrCheckNotPerformed) {
			t.Fatalf("call %d must fail as an unmeasured check, got %v", i, err)
		}
		record, _ := f.st.GetPlugin(context.Background(), "broken")
		if record.FailureCount != i {
			t.Fatalf("after %d faults the count is %d", i, record.FailureCount)
		}
	}

	record, _ := f.st.GetPlugin(context.Background(), "broken")
	if record.Enabled {
		t.Fatalf("the plugin must be disabled after %d faults: %+v", MaxConsecutiveFailures, record)
	}
	if _, err := f.m.Check(context.Background(), "broken", "127.0.0.1:9", json.RawMessage(`{}`)); !errors.Is(err, ErrPluginDisabled) {
		t.Fatalf("a disabled plugin must not run, got %v", err)
	}
}

// A plugin that reports an unreachable target did its job. Fusing it off would
// take every monitor sharing it down with it, and leave them down after the
// service recovers.
func TestTargetOutageDoesNotTripTheFuse(t *testing.T) {
	f := newFixture(t)
	f.install(t, "outage", model.PluginCheck, checkManifest("outage", 5000, `{"type": "object"}`),
		`module.exports = { check: function () { throw new Error("connection refused"); } };`)

	for i := 0; i <= MaxConsecutiveFailures; i++ {
		if _, err := f.m.Check(context.Background(), "outage", "127.0.0.1:9", json.RawMessage(`{}`)); err == nil {
			t.Fatal("a plugin that reports the target unreachable must fail the check")
		}
	}

	record, err := f.st.GetPlugin(context.Background(), "outage")
	if err != nil {
		t.Fatalf("GetPlugin: %v", err)
	}
	if !record.Enabled || record.FailureCount != 0 {
		t.Fatalf("an outage is not the plugin's fault: %+v", record)
	}
	if !strings.Contains(record.LastError, "connection refused") {
		t.Errorf("last error = %q, want the reason the operator has to see", record.LastError)
	}
}

func TestTrialRun(t *testing.T) {
	f := newFixture(t)

	good := f.install(t, "trial-good", model.PluginNotifier, notifierManifest("trial-good", []string{"allowed.test"}, 5000), `
module.exports = { notify: function () { return true; } };`)
	if err := f.m.TrialRun(context.Background(), good); err != nil {
		t.Fatalf("TrialRun on a good plugin: %v", err)
	}

	broken := f.install(t, "trial-broken", model.PluginNotifier, notifierManifest("trial-broken", []string{"allowed.test"}, 5000), `
module.exports = { notify: function ( { `)
	if err := f.m.TrialRun(context.Background(), broken); err == nil {
		t.Fatal("a plugin that does not compile must fail the trial run")
	}

	missing := f.install(t, "trial-missing", model.PluginNotifier, notifierManifest("trial-missing", []string{"allowed.test"}, 5000), `
module.exports = { somethingElse: function () { return true; } };`)
	if err := f.m.TrialRun(context.Background(), missing); err == nil || !strings.Contains(err.Error(), "notify") {
		t.Fatalf("a plugin without notify must fail the trial run, got %v", err)
	}
}

func TestCheckPluginUsesNetHandle(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				io.Copy(conn, conn)
			}()
		}
	}()

	f := newFixture(t)
	f.install(t, "tcp-check", model.PluginCheck, `{
  "id": "tcp-check",
  "name": "TCP Check",
  "version": "1.0.0",
  "hostApiVersion": "^1.0.0",
  "kind": "check",
  "entry": "index.js",
  "permissions": {"network": ["127.0.0.1"]},
  "configSchema": {"type": "object"},
  "timeoutMs": 5000
}`, `
module.exports = {
  check: function (ctx) {
    var parts = ctx.target.split(":");
    var conn = host.net.connect({ host: parts[0], port: parseInt(parts[1], 10), timeoutMs: 2000 });
    var payload = host.crypto.base64encode("ping");
    conn.write(payload);
    var data = conn.read(8, 2000);
    conn.close();
    return { ok: data === payload, latencyMs: 3, message: data === null ? "eof" : "echo" };
  }
};`)

	outcome, err := f.m.Check(context.Background(), "tcp-check", ln.Addr().String(), json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if !outcome.OK || outcome.Message != "echo" || outcome.LatencyMs != 3 {
		t.Fatalf("unexpected outcome: %+v", outcome)
	}
}

func TestEnableAndReload(t *testing.T) {
	f := newFixture(t)
	f.install(t, "toggle", model.PluginNotifier, notifierManifest("toggle", []string{"allowed.test"}, 5000), `
module.exports = { notify: function () { return true; } };`)

	ctx := context.Background()
	if err := f.m.Notify(ctx, "toggle", testEvent(), json.RawMessage(`{}`)); err != nil {
		t.Fatalf("Notify: %v", err)
	}
	if err := f.m.Enable(ctx, "toggle", false); err != nil {
		t.Fatalf("Enable(false): %v", err)
	}
	if err := f.m.Notify(ctx, "toggle", testEvent(), json.RawMessage(`{}`)); !errors.Is(err, ErrPluginDisabled) {
		t.Fatalf("disabled plugin: %v", err)
	}
	if err := f.m.Enable(ctx, "toggle", true); err != nil {
		t.Fatalf("Enable(true): %v", err)
	}
	if err := f.m.Reload(ctx, "toggle"); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if err := f.m.Notify(ctx, "toggle", testEvent(), json.RawMessage(`{}`)); err != nil {
		t.Fatalf("Notify after reload: %v", err)
	}
}

func TestUnknownPluginAndBadID(t *testing.T) {
	f := newFixture(t)
	if err := f.m.Notify(context.Background(), "missing", testEvent(), nil); err == nil {
		t.Fatal("an unknown plugin must fail")
	}
	if err := f.m.Notify(context.Background(), "../escape", testEvent(), nil); err == nil {
		t.Fatal("a plugin id with a path separator must fail")
	}
}

func TestHangingWorkerIsKilledByHost(t *testing.T) {
	// A worker that never answers must cost exactly one call: the host arms
	// its own deadline, kills the process and stays usable.
	script := filepath.Join(t.TempDir(), "hanging-worker")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 120\n"), 0o755); err != nil {
		t.Fatalf("write fake worker: %v", err)
	}

	f := newFixtureWithBin(t, script)
	f.install(t, "hang", model.PluginNotifier, notifierManifest("hang", []string{"allowed.test"}, 300), `
module.exports = { notify: function () { return true; } };`)

	start := time.Now()
	err := f.m.Notify(context.Background(), "hang", testEvent(), json.RawMessage(`{}`))
	if err == nil {
		t.Fatal("a hanging worker must fail the call")
	}
	if elapsed := time.Since(start); elapsed > 30*time.Second {
		t.Fatalf("the host waited %s before killing the worker", elapsed)
	}
	if err := f.m.Reload(context.Background(), "hang"); err != nil {
		t.Fatalf("the host must stay usable after killing a worker: %v", err)
	}
}
