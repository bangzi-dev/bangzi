package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/model"
)

// Whether a failed call says something about the monitored service decides if
// the monitor goes down, so the two kinds must stay apart.

func TestPluginThrowIsAVerdictAboutTheTarget(t *testing.T) {
	f := newFixture(t)
	f.install(t, "throwing-check", model.PluginCheck,
		checkManifest("throwing-check", 5000, `{"type": "object"}`),
		`module.exports = {
  check: function (ctx) { throw new Error("connection refused"); }
};`)

	_, err := f.m.Check(context.Background(), "throwing-check", "127.0.0.1:9", json.RawMessage(`{}`))
	if err == nil {
		t.Fatal("a plugin that throws must fail the check")
	}
	if errors.Is(err, model.ErrCheckNotPerformed) {
		t.Errorf("the plugin ran and reported the target, so this is a measurement: %v", err)
	}
	if !strings.Contains(err.Error(), "connection refused") {
		t.Errorf("error = %q, want the plugin message", err)
	}
}

func TestHarnessFailuresAreNotMeasurements(t *testing.T) {
	t.Run("disabled plugin", func(t *testing.T) {
		f := newFixture(t)
		f.install(t, "off-check", model.PluginCheck,
			checkManifest("off-check", 5000, `{"type": "object"}`),
			`module.exports = { check: function () { return { ok: true }; } };`)
		if err := f.st.SetPluginStatus(context.Background(), "off-check", false, 0, ""); err != nil {
			t.Fatalf("disable plugin: %v", err)
		}

		_, err := f.m.Check(context.Background(), "off-check", "127.0.0.1:9", json.RawMessage(`{}`))
		if !errors.Is(err, model.ErrCheckNotPerformed) {
			t.Errorf("a plugin that never ran measured nothing, got %v", err)
		}
	})

	t.Run("outcome the host cannot read", func(t *testing.T) {
		f := newFixture(t)
		f.install(t, "junk-check", model.PluginCheck,
			checkManifest("junk-check", 5000, `{"type": "object"}`),
			`module.exports = { check: function () { return "not an outcome"; } };`)

		_, err := f.m.Check(context.Background(), "junk-check", "127.0.0.1:9", json.RawMessage(`{}`))
		if !errors.Is(err, model.ErrCheckNotPerformed) {
			t.Errorf("an unreadable reply is a plugin fault, not a down service, got %v", err)
		}
	})

	t.Run("config refused before the call", func(t *testing.T) {
		f := newFixture(t)
		f.install(t, "strict-check", model.PluginCheck, checkManifest("strict-check", 5000,
			`{"type": "object", "required": ["username"], "properties": {"username": {"type": "string"}}}`),
			`module.exports = { check: function () { return { ok: true }; } };`)

		_, err := f.m.Check(context.Background(), "strict-check", "127.0.0.1:9", json.RawMessage(`{}`))
		if !errors.Is(err, model.ErrCheckNotPerformed) {
			t.Errorf("a monitor that was never checked measured nothing, got %v", err)
		}
	})
}
