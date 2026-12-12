package probe

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bangzi-dev/bangzi/internal/checker"
	"github.com/bangzi-dev/bangzi/internal/config"
	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/scheduler"
	"github.com/bangzi-dev/bangzi/internal/secrets"
	"github.com/bangzi-dev/bangzi/internal/store"
)

type harness struct {
	cfg    config.Config
	store  *store.Store
	sched  *scheduler.Scheduler
	probe  store.Probe
	token  string
	server *httptest.Server
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	ctx := context.Background()

	cfg := config.Defaults()
	cfg.DataDir = t.TempDir()
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatalf("ensure dirs: %v", err)
	}

	handle, err := db.Open(ctx, cfg.DBPath())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { handle.Close() })
	st := store.New(handle)

	token := "test-token-value"
	probeID := "probe-test"
	if err := st.CreateProbe(ctx, store.Probe{
		Probe: model.Probe{
			ID: probeID, Name: "Shanghai", Location: "上海 · 腾讯云",
			ProtocolVersion: ProtocolVersion, Enabled: true,
		},
		TokenHash: HashToken(token),
	}); err != nil {
		t.Fatalf("create probe: %v", err)
	}
	record, err := st.GetProbe(ctx, probeID)
	if err != nil {
		t.Fatalf("get probe: %v", err)
	}

	sched := scheduler.New(st, checker.NewRegistry(), nil, nil, scheduler.Options{
		Labeller: func(ctx context.Context, id string) string {
			p, err := st.GetProbe(ctx, id)
			if err != nil {
				return id
			}
			return p.Location + " · " + p.Name
		},
	})

	srv := httptest.NewServer(NewServer(cfg, st, sched, nil, "test", nil).Handler())
	t.Cleanup(srv.Close)

	return &harness{cfg: cfg, store: st, sched: sched, probe: record, token: token, server: srv}
}

func TestHandshakeIdentifiesProbe(t *testing.T) {
	h := newHarness(t)
	client := NewClient(h.server.URL, h.token, nil)

	response, err := client.Handshake(context.Background(), HandshakeRequest{
		Name: "ignored", Location: "ignored", Version: "1.2.3", ProtocolVersion: ProtocolVersion,
	})
	if err != nil {
		t.Fatalf("Handshake: %v", err)
	}
	if response.ProbeID != h.probe.ID {
		t.Errorf("probe id = %s", response.ProbeID)
	}
	// The operator named the probe in the UI, so the probe cannot rename it.
	if response.Name != "Shanghai" {
		t.Errorf("name = %s", response.Name)
	}
	if response.HeartbeatSec <= 0 {
		t.Error("the handshake must tell the probe how often to poll")
	}
}

// The version a probe reports at handshake must reach the store: the
// heartbeat written during authentication carries the previously stored
// values, so without recording the handshake the console would show the
// registration-time version (empty) forever.
func TestHandshakeRecordsReportedVersion(t *testing.T) {
	h := newHarness(t)
	client := NewClient(h.server.URL, h.token, nil)
	ctx := context.Background()

	if _, err := client.Handshake(ctx, HandshakeRequest{
		Name: "Shanghai", Location: "Shanghai · Tencent Cloud", Version: "1.2.3", ProtocolVersion: ProtocolVersion,
	}); err != nil {
		t.Fatalf("Handshake: %v", err)
	}
	recorded, err := h.store.GetProbe(ctx, h.probe.ID)
	if err != nil {
		t.Fatalf("GetProbe: %v", err)
	}
	if recorded.Version != "1.2.3" {
		t.Errorf("stored version = %q, want the reported 1.2.3", recorded.Version)
	}
	if recorded.ProtocolVersion != ProtocolVersion {
		t.Errorf("stored protocol = %d, want %d", recorded.ProtocolVersion, ProtocolVersion)
	}
	if recorded.Name != "Shanghai" {
		t.Errorf("handshake must not rename the probe, name = %q", recorded.Name)
	}
}

// A probe holding the event stream open polls nothing; the keepalive tick
// must still advance last-seen or the console reads a healthy probe offline.
func TestStreamKeepaliveAdvancesLastSeen(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	srv := NewServer(h.cfg, h.store, h.sched, nil, "test", nil)
	srv.keepAliveInterval = 50 * time.Millisecond
	streamServer := httptest.NewServer(srv.Handler())
	defer streamServer.Close()

	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	client := NewClient(streamServer.URL, h.token, nil)
	done := make(chan error, 1)
	connectedAt := time.Now().UTC()
	go func() { done <- client.Stream(streamCtx, func(string) {}) }()

	// Authentication on connect writes a heartbeat at connect time. Require
	// one well past that (several keepalive ticks in) so this proves the tick
	// writes, not just the connect.
	wantAfter := connectedAt.Add(120 * time.Millisecond)
	deadline := time.Now().Add(5 * time.Second)
	for {
		recorded, err := h.store.GetProbe(ctx, h.probe.ID)
		if err != nil {
			t.Fatalf("GetProbe: %v", err)
		}
		if recorded.LastSeenAt != nil && recorded.LastSeenAt.After(wantAfter) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("last-seen = %v, want a keepalive heartbeat after %v while the stream was open", recorded.LastSeenAt, wantAfter)
		}
		time.Sleep(25 * time.Millisecond)
	}
	cancel()
	<-done
}

func TestHandshakeRejectsUnknownToken(t *testing.T) {
	h := newHarness(t)
	client := NewClient(h.server.URL, "not-a-real-token", nil)

	if _, err := client.Handshake(context.Background(), HandshakeRequest{ProtocolVersion: ProtocolVersion}); err == nil {
		t.Fatal("expected an unknown token to be rejected")
	}
}

func TestHandshakeRejectsOldProtocol(t *testing.T) {
	h := newHarness(t)
	client := NewClient(h.server.URL, h.token, nil)

	_, err := client.Handshake(context.Background(), HandshakeRequest{ProtocolVersion: 0})
	if err == nil {
		t.Fatal("expected an unsupported protocol version to be refused")
	}
}

func TestConfigCarriesAssignedMonitorsOnly(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)

	assigned, err := h.store.CreateMonitor(ctx, model.Monitor{
		Name: "assigned", Kind: model.KindTCP, Target: "127.0.0.1:9",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		ProbeIDs: []string{h.probe.ID}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}
	if _, err := h.store.CreateMonitor(ctx, model.Monitor{
		Name: "local only", Kind: model.KindTCP, Target: "127.0.0.1:9",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		ProbeIDs: []string{model.LocalProbeID}, Enabled: true,
	}); err != nil {
		t.Fatalf("create monitor: %v", err)
	}

	client := NewClient(h.server.URL, h.token, nil)
	cfg, err := client.Config(ctx)
	if err != nil {
		t.Fatalf("Config: %v", err)
	}
	if len(cfg.Monitors) != 1 || cfg.Monitors[0].ID != assigned {
		t.Fatalf("expected only the assigned monitor, got %+v", cfg.Monitors)
	}
	if cfg.Revision == "" {
		t.Error("a revision is required so the probe can detect changes")
	}
}

func TestResultsFromAProbeAreRecordedAndLabelled(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)

	monitorID, err := h.store.CreateMonitor(ctx, model.Monitor{
		Name: "api", Kind: model.KindTCP, Target: "127.0.0.1:9",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		ChannelIDs: []int64{}, ProbeIDs: []string{h.probe.ID}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}

	client := NewClient(h.server.URL, h.token, nil)
	accepted, err := client.SubmitResults(ctx, []Result{
		{MonitorID: monitorID, At: time.Now().UTC(), OK: false, LatencyMs: 12, Message: "connection refused"},
	})
	if err != nil {
		t.Fatalf("SubmitResults: %v", err)
	}
	if accepted != 1 {
		t.Fatalf("accepted = %d", accepted)
	}

	state, err := h.store.GetMonitorState(ctx, monitorID, h.probe.ID)
	if err != nil {
		t.Fatalf("GetMonitorState: %v", err)
	}
	if state.Status != model.StatusDown {
		t.Errorf("status = %s", state.Status)
	}

	results, err := h.store.ListCheckResults(ctx, monitorID, h.probe.ID,
		time.Now().Add(-time.Hour), time.Now().Add(time.Hour), 10)
	if err != nil {
		t.Fatalf("ListCheckResults: %v", err)
	}
	if len(results) != 1 || results[0].OK {
		t.Errorf("unexpected results: %+v", results)
	}
}

func TestProbeCannotReportOnUnassignedMonitors(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)

	monitorID, err := h.store.CreateMonitor(ctx, model.Monitor{
		Name: "local only", Kind: model.KindTCP, Target: "127.0.0.1:9",
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		ProbeIDs: []string{model.LocalProbeID}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}

	client := NewClient(h.server.URL, h.token, nil)
	accepted, err := client.SubmitResults(ctx, []Result{
		{MonitorID: monitorID, At: time.Now().UTC(), OK: true},
	})
	if err != nil {
		t.Fatalf("SubmitResults: %v", err)
	}
	if accepted != 0 {
		t.Fatalf("a probe must not be able to report on a monitor it was not given, accepted %d", accepted)
	}
}

func TestAgentReportsChecksAndBackfills(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	h := newHarness(t)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()

	monitorID, err := h.store.CreateMonitor(ctx, model.Monitor{
		Name: "tcp", Kind: model.KindTCP, Target: listener.Addr().String(),
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		ProbeIDs: []string{h.probe.ID}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}

	agent, err := NewAgent(AgentOptions{
		ServerURL:     h.server.URL,
		Token:         h.token,
		Name:          "Shanghai",
		Location:      "上海",
		Version:       "test",
		DataDir:       filepath.Join(t.TempDir(), "probe"),
		FlushInterval: 100 * time.Millisecond,
		PollInterval:  200 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewAgent: %v", err)
	}

	agentCtx, stopAgent := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- agent.Run(agentCtx) }()

	deadline := time.Now().Add(15 * time.Second)
	var state model.MonitorState
	for {
		state, err = h.store.GetMonitorState(ctx, monitorID, h.probe.ID)
		if err == nil && state.Status == model.StatusUp {
			break
		}
		if time.Now().After(deadline) {
			stopAgent()
			t.Fatalf("the probe never reported a result: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	stopAgent()
	<-done

	if state.LastLatencyMs == nil {
		t.Error("a latency should have been recorded")
	}
}

func TestBufferSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.jsonl")

	first, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("OpenBuffer: %v", err)
	}
	for i := 0; i < 3; i++ {
		if err := first.Add(Result{MonitorID: int64(i), OK: true}); err != nil {
			t.Fatalf("Add: %v", err)
		}
	}
	if first.Len() != 3 {
		t.Fatalf("len = %d", first.Len())
	}

	second, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if second.Len() != 3 {
		t.Fatalf("a restart must keep the backlog, got %d", second.Len())
	}

	batch := second.Peek(2)
	if len(batch) != 2 || batch[0].MonitorID != 0 {
		t.Fatalf("peek = %+v", batch)
	}
	if err := second.Commit(2); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if second.Len() != 1 {
		t.Fatalf("len after commit = %d", second.Len())
	}

	third, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if third.Len() != 1 || third.Peek(1)[0].MonitorID != 2 {
		t.Fatalf("commit must be durable, got %+v", third.Peek(1))
	}
}

func TestBufferSkipsCorruptLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.jsonl")
	if err := writeFile(path, `{"monitorId":1,"ok":true}
not json
{"monitorId":2,"ok":false}
`); err != nil {
		t.Fatalf("seed file: %v", err)
	}

	buffer, err := OpenBuffer(path)
	if err != nil {
		t.Fatalf("OpenBuffer: %v", err)
	}
	if buffer.Len() != 2 {
		t.Fatalf("expected the two valid lines, got %d", buffer.Len())
	}
}

func TestVerifyPluginIntegrity(t *testing.T) {
	payload := []byte("plugin bytes")
	hexDigest := "sha256-" + hex.EncodeToString(sha256Sum(payload))

	if err := verifyPluginIntegrity(payload, hexDigest); err != nil {
		t.Fatalf("a matching hash must verify: %v", err)
	}
	if err := verifyPluginIntegrity([]byte("other"), hexDigest); err == nil {
		t.Fatal("a mismatched hash must be rejected")
	}
	if err := verifyPluginIntegrity(payload, "md5-abc"); err == nil {
		t.Fatal("a non-sha256 hash must be rejected")
	}
}

func TestSameSpecComparesConfig(t *testing.T) {
	base := MonitorSpec{ID: 1, Kind: "tcp", Target: "a:1", IntervalSec: 60, TimeoutSec: 5}
	if !sameSpec(base, base) {
		t.Error("identical specs must compare equal")
	}
	changed := base
	changed.Config = json.RawMessage(`{"x":1}`)
	if sameSpec(base, changed) {
		t.Error("a changed config must be detected")
	}
}

func writeFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o640)
}

func TestProbeConfigCarriesStoredPluginSecrets(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)

	key := make([]byte, secrets.KeySize)
	for i := range key {
		key[i] = byte(i + 5)
	}
	cipher, err := secrets.NewCipher(key)
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	srv := httptest.NewServer(NewServer(h.cfg, h.store, h.sched, secrets.NewResolver(h.store, cipher), "test", nil).Handler())
	t.Cleanup(srv.Close)

	monitorID, err := h.store.CreateMonitor(ctx, model.Monitor{
		Name: "redis", Kind: model.KindPlugin, PluginID: "check-redis", Target: "127.0.0.1:9",
		Config:      json.RawMessage(`{"mode":"ping"}`),
		IntervalSec: 60, TimeoutSec: 5, Retries: 1, RetryIntervalSec: 5,
		ProbeIDs: []string{h.probe.ID}, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create monitor: %v", err)
	}
	sealed, err := cipher.Encrypt("s3cret", secrets.AAD(store.SecretOwnerMonitor, monitorID, "password"))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if err := h.store.ApplyConfigSecrets(ctx, store.SecretOwnerMonitor, monitorID, map[string]string{"password": sealed}, nil); err != nil {
		t.Fatalf("ApplyConfigSecrets: %v", err)
	}

	client := NewClient(srv.URL, h.token, nil)
	cfg, err := client.Config(ctx)
	if err != nil {
		t.Fatalf("Config: %v", err)
	}
	if len(cfg.Monitors) != 1 {
		t.Fatalf("monitors = %+v", cfg.Monitors)
	}
	if !strings.Contains(string(cfg.Monitors[0].Config), "s3cret") {
		t.Fatalf("the probe must receive the secret, got %s", cfg.Monitors[0].Config)
	}
}
