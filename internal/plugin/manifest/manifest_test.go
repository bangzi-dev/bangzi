package manifest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/model"
)

func notifier() Manifest {
	return Manifest{
		ID:             "dingtalk",
		Name:           "DingTalk",
		Version:        "1.2.3",
		HostAPIVersion: "^1.0.0",
		Kind:           model.PluginNotifier,
		Entry:          EntryFile,
		Permissions:    Permissions{Network: []string{"oapi.dingtalk.com"}},
		ConfigSchema:   json.RawMessage(`{"type":"object","required":["token"]}`),
	}
}

func TestValidateAcceptsCompleteNotifier(t *testing.T) {
	m := notifier()
	if err := m.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestValidateAcceptsNotifierEndpointFields(t *testing.T) {
	m := notifier()
	m.Permissions.Network = nil
	m.Permissions.EndpointFields = &EndpointFields{Host: "host", Port: "port"}
	m.ConfigSchema = json.RawMessage(`{"type":"object","properties":{"host":{"type":"string"},"port":{"type":"integer"}}}`)
	if err := m.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	m.Permissions.Network = []string{"api.example.test"}
	if err := m.Validate(); err == nil || !strings.Contains(err.Error(), "cannot be combined") {
		t.Fatalf("expected mutually exclusive permissions, got %v", err)
	}
}

func TestValidateRejectsBadID(t *testing.T) {
	for _, id := range []string{"", "DingTalk", "-leading", "with space", "under_score", "with.dot"} {
		m := notifier()
		m.ID = id
		err := m.Validate()
		if err == nil {
			t.Fatalf("id %q: expected an error", id)
		}
		if !strings.Contains(err.Error(), "id:") {
			t.Fatalf("id %q: error does not mention the field: %v", id, err)
		}
	}
}

func TestValidateRequiresNetworkForNotifier(t *testing.T) {
	m := notifier()
	m.Kind = model.PluginNotifier
	m.Permissions.Network = nil
	err := m.Validate()
	if err == nil || !strings.Contains(err.Error(), "permissions.network") {
		t.Fatalf("expected a permissions.network error, got %v", err)
	}
}

func TestValidateAllowsCheckWithoutNetwork(t *testing.T) {
	m := notifier()
	m.Kind = model.PluginCheck
	m.Permissions.Network = nil
	if err := m.Validate(); err != nil {
		t.Fatalf("a check plugin reaches the monitor target, not a declared host: %v", err)
	}
}

func TestValidateTimeoutCap(t *testing.T) {
	m := notifier()
	m.TimeoutMs = MaxTimeoutMs
	if err := m.Validate(); err != nil {
		t.Fatalf("timeout at the cap must be accepted: %v", err)
	}

	m.TimeoutMs = MaxTimeoutMs + 1
	err := m.Validate()
	if err == nil || !strings.Contains(err.Error(), "timeoutMs") {
		t.Fatalf("timeout above the cap must be rejected, got %v", err)
	}

	m.TimeoutMs = 0
	if got := m.Timeout().Milliseconds(); got != DefaultTimeoutMs {
		t.Fatalf("default timeout = %dms, want %dms", got, DefaultTimeoutMs)
	}
}

func TestValidateTheme(t *testing.T) {
	theme := Manifest{
		ID:             "midnight",
		Name:           "Midnight",
		Version:        "0.1.0",
		HostAPIVersion: "1.x",
		Kind:           model.PluginTheme,
	}
	if err := theme.Validate(); err != nil {
		t.Fatalf("theme without entry and configSchema must be valid: %v", err)
	}

	withEntry := theme
	withEntry.Entry = EntryFile
	if err := withEntry.Validate(); err == nil || !strings.Contains(err.Error(), "entry") {
		t.Fatalf("theme with an entry must be rejected, got %v", err)
	}

	withSchema := theme
	withSchema.ConfigSchema = json.RawMessage(`{"type":"object"}`)
	if err := withSchema.Validate(); err == nil || !strings.Contains(err.Error(), "configSchema") {
		t.Fatalf("theme with a configSchema must be rejected, got %v", err)
	}
}

func TestHostAPIVersionRange(t *testing.T) {
	// A minor bump must not strand a plugin that was written against the first
	// revision of the API: "^1.0.0" is what every published manifest declares.
	accepted := []string{"^1.0.0", "^" + HostAPIVersion, "1.x", ">=1.0.0 <2.0.0", HostAPIVersion, "~" + HostAPIVersion}
	for _, constraint := range accepted {
		m := notifier()
		m.HostAPIVersion = constraint
		if err := m.Validate(); err != nil {
			t.Errorf("hostApiVersion %q must be accepted: %v", constraint, err)
		}
	}

	rejected := []string{"^2.0.0", "2.x", ">=2.0.0", "0.9.0", "not-a-range", ""}
	for _, constraint := range rejected {
		m := notifier()
		m.HostAPIVersion = constraint
		if err := m.Validate(); err == nil {
			t.Errorf("hostApiVersion %q must be rejected", constraint)
		}
	}
}

func TestNetworkAllowed(t *testing.T) {
	m := Manifest{Permissions: Permissions{Network: []string{"oapi.dingtalk.com", "*.example.com"}}}

	allowed := []string{"oapi.dingtalk.com", "OAPI.DingTalk.com", "oapi.dingtalk.com.", "api.example.com", "a.b.example.com"}
	for _, host := range allowed {
		if !m.NetworkAllowed(host) {
			t.Errorf("%q must be allowed", host)
		}
	}

	denied := []string{
		"evil-oapi.dingtalk.com",
		"oapi.dingtalk.com.evil.test",
		"dingtalk.com",
		"example.com",
		"notexample.com",
		"evil.example.com.attacker.test",
		"",
	}
	for _, host := range denied {
		if m.NetworkAllowed(host) {
			t.Errorf("%q must be denied", host)
		}
	}
}

func TestValidateConfig(t *testing.T) {
	m := notifier()
	if err := m.ValidateConfig(json.RawMessage(`{"token":"abc"}`)); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	if err := m.ValidateConfig(json.RawMessage(`{}`)); err == nil {
		t.Fatal("config without the required token must be rejected")
	}
	if err := m.ValidateConfig(json.RawMessage(`not json`)); err == nil {
		t.Fatal("invalid JSON must be rejected")
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	write(FileName, `{"id":"ok","name":"OK","version":"1.0.0","hostApiVersion":"^1.0.0","kind":"theme"}`)
	m, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if m.ID != "ok" || m.Kind != model.PluginTheme {
		t.Fatalf("unexpected manifest: %+v", m)
	}

	write(FileName, `{"id":"ok","kind":"theme","typo":true}`)
	if _, err := Load(dir); err == nil {
		t.Fatal("an unknown field must be rejected")
	}

	write(FileName, strings.Repeat(" ", MaxSizeBytes+1))
	if _, err := Load(dir); err == nil {
		t.Fatal("an oversized manifest must be rejected")
	}
}

func TestLoadIgnoresOnlyDocumentedKeys(t *testing.T) {
	dir := t.TempDir()
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, FileName), []byte(body), 0o600); err != nil {
			t.Fatalf("write manifest: %v", err)
		}
	}

	// A display-only table on a plugin this host predates still loads, with every
	// field the host knows parsed as usual.
	write(`{"id":"old","name":"Old","version":"1.0.0","hostApiVersion":"^1.0.0","kind":"notifier",
		"entry":"index.js","permissions":{"network":["api.example.com"]},
		"configSchema":{"type":"object","properties":{"token":{"type":"string"}}},
		"i18n":{"zh":{"name":"旧插件","config":{"token":{"title":"令牌"}}}}}`)
	m, err := Load(dir)
	if err != nil {
		t.Fatalf("i18n must be tolerated: %v", err)
	}
	if m.ID != "old" || m.Name != "Old" || len(m.Permissions.Network) != 1 || len(m.ConfigSchema) == 0 {
		t.Fatalf("the rest of the manifest was not parsed: %+v", m)
	}

	// Tolerance is key-by-key, not a blanket allowance: a typo that would silently
	// drop a permission has to fail the load even beside an i18n table.
	write(`{"id":"old","kind":"notifier","i18n":{"zh":{"name":"x"}},"permissions":{"netwek":["api.example.com"]}}`)
	if _, err := Load(dir); err == nil {
		t.Fatal("a typo nested in permissions must be rejected")
	}

	// Only i18n is ignorable.
	write(`{"id":"old","kind":"notifier","i18n":{"zh":{}},"translations":{"zh":{}}}`)
	if _, err := Load(dir); err == nil {
		t.Fatal("an unknown field beside i18n must be rejected")
	}
}

func TestValidateRejectsMalformedHostEntry(t *testing.T) {
	for _, entry := range []string{"https://oapi.dingtalk.com", "oapi.dingtalk.com:443", "a/b", "*.*.example.com", " "} {
		m := notifier()
		m.Permissions.Network = []string{entry}
		if err := m.Validate(); err == nil {
			t.Errorf("whitelist entry %q must be rejected", entry)
		}
	}
}
