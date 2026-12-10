package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
	"github.com/bangzi-dev/bangzi/internal/secrets"
	"github.com/bangzi-dev/bangzi/internal/store"
)

const checkSchema = `{
	"type": "object",
	"required": ["host", "password"],
	"properties": {
		"host": {"type": "string"},
		"password": {"type": "string", "format": "password"},
		"auth": {"type": "object", "properties": {"pass": {"type": "string", "writeOnly": true}}}
	}
}`

// fakePlugins answers the plugin endpoints without a runtime. icon and iconErr
// let a test drive the icon route in either direction.
type fakePlugins struct {
	icon    []byte
	iconErr error
}

func (fakePlugins) List(context.Context) ([]PluginView, error) { return nil, nil }
func (f fakePlugins) Icon(context.Context, string) ([]byte, string, error) {
	if f.iconErr != nil {
		return nil, "", f.iconErr
	}
	if f.icon == nil {
		return nil, "", errors.New("plugin has no icon")
	}
	return f.icon, "image/svg+xml", nil
}

const endpointSchema = `{
	"type": "object",
	"required": ["host", "port"],
	"properties": {
		"host": {"type": "string"},
		"port": {"type": "integer", "minimum": 1, "maximum": 65535},
		"password": {"type": "string", "format": "password"}
	}
}`

func (fakePlugins) Get(_ context.Context, id string) (PluginDetail, error) {
	kind := string(model.PluginCheck)
	if id == "dingtalk" {
		kind = string(model.PluginNotifier)
	}
	detail := PluginDetail{
		PluginView:   PluginView{ID: id, Kind: kind},
		ConfigSchema: json.RawMessage(checkSchema),
	}
	if id == "smtp-notifier" {
		detail.PluginView.Kind = string(model.PluginNotifier)
		detail.ConfigSchema = json.RawMessage(endpointSchema)
		detail.Permissions.EndpointFields = &manifest.EndpointFields{Host: "host", Port: "port"}
	}
	return detail, nil
}
func (fakePlugins) SetEnabled(context.Context, string, bool) error { return nil }
func (fakePlugins) Uninstall(context.Context, string) error        { return nil }

func newSecretTestServer(t *testing.T, key []byte) (*Server, *store.Store) {
	t.Helper()
	handle, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { handle.Close() })

	cipher, err := secrets.NewCipher(key)
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	st := store.New(handle)
	return New(Dependencies{Store: st, Plugins: fakePlugins{}, Cipher: cipher}), st
}

func testKey() []byte {
	key := make([]byte, secrets.KeySize)
	for i := range key {
		key[i] = byte(i + 7)
	}
	return key
}

func do(t *testing.T, handler http.HandlerFunc, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	// The handlers read the id from the router pattern, which a bare request lacks.
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	handler(rec, req)
	return rec
}

func updateMonitor(t *testing.T, s *Server, body string) monitorView {
	t.Helper()
	rec := do(t, s.handleUpdateMonitor, http.MethodPut, "/api/v1/monitors/1", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("update monitor: status %d body %s", rec.Code, rec.Body.String())
	}
	return decodeBody[monitorView](t, rec)
}

func decodeBody[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode response %q: %v", rec.Body.String(), err)
	}
	return out
}

func createMonitor(t *testing.T, s *Server, body string) monitorView {
	t.Helper()
	rec := do(t, s.handleCreateMonitor, http.MethodPost, "/api/v1/monitors", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create monitor: status %d body %s", rec.Code, rec.Body.String())
	}
	return decodeBody[monitorView](t, rec)
}

func TestMonitorSecretIsNeverReturnedAndIsStoredEncrypted(t *testing.T) {
	s, st := newSecretTestServer(t, testKey())

	created := createMonitor(t, s, `{"name":"redis","kind":"plugin","pluginId":"check-redis","target":"127.0.0.1:6379","config":{"host":"127.0.0.1","password":"hunter2"},"intervalSec":60,"timeoutSec":10,"retries":2,"retryIntervalSec":20,"probeIds":["local"]}`)
	if created.Secrets["password"] != secretSet {
		t.Fatalf("secrets = %v, want password set", created.Secrets)
	}
	if strings.Contains(bodyJSON(t, created), "hunter2") {
		t.Fatal("the response leaks the secret")
	}
	if strings.Contains(string(created.Config), "password") {
		t.Fatalf("config still carries the secret key: %s", created.Config)
	}

	stored, err := st.GetMonitor(context.Background(), created.ID)
	if err != nil {
		t.Fatalf("GetMonitor: %v", err)
	}
	if strings.Contains(string(stored.Config), "hunter2") {
		t.Fatalf("config_json holds the plaintext: %s", stored.Config)
	}
	rows, err := st.ListConfigSecrets(context.Background(), store.SecretOwnerMonitor, created.ID)
	if err != nil {
		t.Fatalf("ListConfigSecrets: %v", err)
	}
	if len(rows) != 1 || rows[0].Key != "password" || strings.Contains(rows[0].Ciphertext, "hunter2") {
		t.Fatalf("stored secrets = %+v", rows)
	}
}

func bodyJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(raw)
}

func TestMonitorUpdateKeepsClearsAndReplacesSecrets(t *testing.T) {
	s, _ := newSecretTestServer(t, testKey())
	createMonitor(t, s, `{"name":"redis","kind":"plugin","pluginId":"check-redis","target":"127.0.0.1:6379","config":{"host":"127.0.0.1","password":"hunter2","auth":{"pass":"nested"}},"intervalSec":60,"timeoutSec":10,"retries":2,"retryIntervalSec":20,"probeIds":["local"]}`)

	// An empty value keeps the stored secret; the rest of the config changes.
	kept := updateMonitor(t, s, `{"name":"redis renamed","kind":"plugin","pluginId":"check-redis","target":"127.0.0.1:6379","config":{"host":"10.0.0.1","password":""},"intervalSec":60,"timeoutSec":10,"retries":2,"retryIntervalSec":20,"probeIds":["local"]}`)
	if kept.Name != "redis renamed" || kept.Secrets["password"] != secretSet || kept.Secrets["auth.pass"] != secretSet {
		t.Fatalf("kept = %+v", kept)
	}

	// An absent path keeps it too.
	absent := updateMonitor(t, s, `{"name":"redis renamed","kind":"plugin","pluginId":"check-redis","target":"127.0.0.1:6379","config":{"host":"10.0.0.1"},"intervalSec":60,"timeoutSec":10,"retries":2,"retryIntervalSec":20,"probeIds":["local"]}`)
	if absent.Secrets["password"] != secretSet {
		t.Fatalf("an absent path must keep the secret: %+v", absent.Secrets)
	}

	// null clears it, and the schema then rejects the save because it is required.
	rec := do(t, s.handleUpdateMonitor, http.MethodPut, "/api/v1/monitors/1", `{"name":"redis renamed","kind":"plugin","pluginId":"check-redis","target":"127.0.0.1:6379","config":{"host":"10.0.0.1","password":null},"intervalSec":60,"timeoutSec":10,"retries":2,"retryIntervalSec":20,"probeIds":["local"]}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("clearing a required secret: status %d body %s", rec.Code, rec.Body.String())
	}

	// Clearing an optional secret removes it.
	cleared := updateMonitor(t, s, `{"name":"redis renamed","kind":"plugin","pluginId":"check-redis","target":"127.0.0.1:6379","config":{"host":"10.0.0.1","password":"","auth":{"pass":null}},"intervalSec":60,"timeoutSec":10,"retries":2,"retryIntervalSec":20,"probeIds":["local"]}`)
	if _, present := cleared.Secrets["auth.pass"]; present {
		t.Fatalf("auth.pass should be gone: %+v", cleared.Secrets)
	}
}

func TestMonitorListAndDashboardOmitSecrets(t *testing.T) {
	s, _ := newSecretTestServer(t, testKey())
	createMonitor(t, s, `{"name":"redis","kind":"plugin","pluginId":"check-redis","target":"127.0.0.1:6379","config":{"host":"127.0.0.1","password":"hunter2"},"intervalSec":60,"timeoutSec":10,"retries":2,"retryIntervalSec":20,"probeIds":["local"]}`)

	list := do(t, s.handleListMonitors, http.MethodGet, "/api/v1/monitors", "")
	if strings.Contains(list.Body.String(), "hunter2") {
		t.Fatalf("monitor list leaks the secret: %s", list.Body.String())
	}
	dashboard := do(t, s.handleDashboard, http.MethodGet, "/api/v1/dashboard", "")
	if strings.Contains(dashboard.Body.String(), "hunter2") {
		t.Fatalf("dashboard leaks the secret: %s", dashboard.Body.String())
	}
	if !strings.Contains(dashboard.Body.String(), `"secrets":{"password":"set"}`) {
		t.Fatalf("dashboard should report the configured secret: %s", dashboard.Body.String())
	}
}

func TestMonitorRejectsUnknownAndNonCheckPlugins(t *testing.T) {
	s, _ := newSecretTestServer(t, testKey())

	rec := do(t, s.handleCreateMonitor, http.MethodPost, "/api/v1/monitors", `{"name":"x","kind":"plugin","pluginId":"dingtalk","target":"127.0.0.1:6379","config":{},"intervalSec":60,"timeoutSec":10,"retries":2,"retryIntervalSec":20,"probeIds":["local"]}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "not a check plugin") {
		t.Fatalf("notifier as a check: status %d body %s", rec.Code, rec.Body.String())
	}
}

func TestChannelSecretRoundTrip(t *testing.T) {
	s, st := newSecretTestServer(t, testKey())

	rec := do(t, s.handleCreateChannel, http.MethodPost, "/api/v1/channels", `{"name":"ding","type":"plugin","pluginId":"dingtalk","config":{"host":"oapi.dingtalk.com","password":"token-1"}}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create channel: status %d body %s", rec.Code, rec.Body.String())
	}
	created := decodeBody[channelView](t, rec)
	if created.Secrets["password"] != secretSet || strings.Contains(rec.Body.String(), "token-1") {
		t.Fatalf("channel response = %s", rec.Body.String())
	}

	stored, err := st.GetChannel(context.Background(), created.ID)
	if err != nil {
		t.Fatalf("GetChannel: %v", err)
	}
	if strings.Contains(string(stored.Config), "token-1") {
		t.Fatalf("channel config_json holds the plaintext: %s", stored.Config)
	}

	// A notifier that needs a required secret cannot be saved without one.
	missing := do(t, s.handleCreateChannel, http.MethodPost, "/api/v1/channels", `{"name":"ding2","type":"plugin","pluginId":"dingtalk","config":{"host":"oapi.dingtalk.com"}}`)
	if missing.Code != http.StatusBadRequest {
		t.Fatalf("missing required secret: status %d body %s", missing.Code, missing.Body.String())
	}
}

func TestUnreadableSecretIsReportedAndBlocksTheSave(t *testing.T) {
	s, st := newSecretTestServer(t, testKey())
	createMonitor(t, s, `{"name":"redis","kind":"plugin","pluginId":"check-redis","target":"127.0.0.1:6379","config":{"host":"127.0.0.1","password":"hunter2"},"intervalSec":60,"timeoutSec":10,"retries":2,"retryIntervalSec":20,"probeIds":["local"]}`)

	otherKey := make([]byte, secrets.KeySize)
	for i := range otherKey {
		otherKey[i] = byte(i + 99)
	}
	cipher, err := secrets.NewCipher(otherKey)
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	rotated := New(Dependencies{Store: st, Plugins: fakePlugins{}, Cipher: cipher})

	getRec := do(t, rotated.handleGetMonitor, http.MethodGet, "/api/v1/monitors/1", "")
	if getRec.Code != http.StatusOK {
		t.Fatalf("get monitor: status %d body %s", getRec.Code, getRec.Body.String())
	}
	view := decodeBody[monitorView](t, getRec)
	if view.Secrets["password"] != secretUnreadable {
		t.Fatalf("secrets = %v, want password unreadable", view.Secrets)
	}

	rec := do(t, rotated.handleUpdateMonitor, http.MethodPut, "/api/v1/monitors/1", `{"name":"redis","kind":"plugin","pluginId":"check-redis","target":"127.0.0.1:6379","config":{"host":"127.0.0.1"},"intervalSec":60,"timeoutSec":10,"retries":2,"retryIntervalSec":20,"probeIds":["local"]}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "enter it again") {
		t.Fatalf("save with an unreadable secret: status %d body %s", rec.Code, rec.Body.String())
	}

	// Re-entering it works and repairs the row.
	fixed := updateMonitor(t, rotated, `{"name":"redis","kind":"plugin","pluginId":"check-redis","target":"127.0.0.1:6379","config":{"host":"127.0.0.1","password":"new-secret"},"intervalSec":60,"timeoutSec":10,"retries":2,"retryIntervalSec":20,"probeIds":["local"]}`)
	if fixed.Secrets["password"] != secretSet {
		t.Fatalf("secrets = %v, want password set again", fixed.Secrets)
	}
}

func TestSecretMustBeAStringOrNull(t *testing.T) {
	s, _ := newSecretTestServer(t, testKey())
	rec := do(t, s.handleCreateMonitor, http.MethodPost, "/api/v1/monitors", `{"name":"redis","kind":"plugin","pluginId":"check-redis","target":"127.0.0.1:6379","config":{"host":"127.0.0.1","password":123},"intervalSec":60,"timeoutSec":10,"retries":2,"retryIntervalSec":20,"probeIds":["local"]}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "must be a string or null") {
		t.Fatalf("non-string secret: status %d body %s", rec.Code, rec.Body.String())
	}
}
