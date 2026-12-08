package runtime

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/model"
)

func TestConfigErrorsDoNotDisableThePlugin(t *testing.T) {
	f := newFixture(t)
	f.install(t, "strict", model.PluginNotifier, `{
  "id": "strict",
  "name": "Strict Notifier",
  "version": "1.0.0",
  "hostApiVersion": "^1.0.0",
  "kind": "notifier",
  "entry": "index.js",
  "permissions": {"network": ["allowed.test"]},
  "configSchema": {"type": "object", "required": ["url"], "properties": {"url": {"type": "string"}}},
  "timeoutMs": 5000
}`, `module.exports = { notify: function () { return true; } };`)

	for i := 0; i <= MaxConsecutiveFailures; i++ {
		if err := f.m.Notify(context.Background(), "strict", testEvent(), json.RawMessage(`{}`)); err == nil {
			t.Fatal("an invalid config must fail the call")
		}
	}

	record, err := f.st.GetPlugin(context.Background(), "strict")
	if err != nil {
		t.Fatalf("GetPlugin: %v", err)
	}
	if !record.Enabled {
		t.Fatalf("a config mistake must not disable the plugin: %+v", record)
	}
	if record.FailureCount != 0 {
		t.Fatalf("a config mistake must not count as a plugin fault: %+v", record)
	}
	if record.LastError == "" {
		t.Fatal("the operator still needs to see why the call was refused")
	}
}

func TestBrokenManifestDoesNotDisableThePlugin(t *testing.T) {
	f := newFixture(t)
	dir := f.install(t, "broken", model.PluginNotifier, notifierManifest("broken", []string{"allowed.test"}, 5000),
		`module.exports = { notify: function () { return true; } };`)
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte("{ not json"), 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	for i := 0; i <= MaxConsecutiveFailures; i++ {
		if err := f.m.Notify(context.Background(), "broken", testEvent(), json.RawMessage(`{}`)); err == nil {
			t.Fatal("a plugin with an unreadable manifest must fail the call")
		}
	}

	record, err := f.st.GetPlugin(context.Background(), "broken")
	if err != nil {
		t.Fatalf("GetPlugin: %v", err)
	}
	if !record.Enabled || record.FailureCount != 0 {
		t.Fatalf("an unreadable manifest must not disable the plugin: %+v", record)
	}
	if record.LastError == "" {
		t.Fatal("the operator still needs to see why the call was refused")
	}
}

// A plugin that echoes its own configuration into an error must not turn that
// error into a place where the secret is kept.
