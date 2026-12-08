package runtime

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/model"
)

func TestPluginErrorsAreRedactedBeforeTheyAreStoredOrReturned(t *testing.T) {
	f := newFixture(t)
	f.install(t, "leaky", model.PluginNotifier, `{
  "id": "leaky",
  "name": "Leaky Notifier",
  "version": "1.0.0",
  "hostApiVersion": "^1.0.0",
  "kind": "notifier",
  "entry": "index.js",
  "permissions": {"network": ["allowed.test"]},
  "configSchema": {"type": "object", "properties": {"token": {"type": "string", "format": "password"}}},
  "timeoutMs": 5000
}`, `module.exports = {
  notify: function (event, config) { throw new Error("rejected token " + config.token); }
};`)

	err := f.m.Notify(context.Background(), "leaky", testEvent(), json.RawMessage(`{"token":"hunter2secret"}`))
	if err == nil {
		t.Fatal("a throwing plugin must fail the call")
	}
	if strings.Contains(err.Error(), "hunter2secret") {
		t.Fatalf("the returned error leaks the secret: %v", err)
	}

	record, err := f.st.GetPlugin(context.Background(), "leaky")
	if err != nil {
		t.Fatalf("GetPlugin: %v", err)
	}
	if strings.Contains(record.LastError, "hunter2secret") {
		t.Fatalf("the stored error leaks the secret: %q", record.LastError)
	}
	if record.FailureCount != 1 {
		t.Fatalf("a plugin fault must still be counted: %+v", record)
	}
}
