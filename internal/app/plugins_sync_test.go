package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/config"
	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/server"
	"github.com/bangzi-dev/bangzi/internal/store"
)

func newSyncService(t *testing.T) (*PluginService, *store.Store, config.Config) {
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
	// No runtime: Sync only reconciles records with directories.
	return NewPluginService(cfg, st, nil, nil), st, cfg
}

func writeManifest(t *testing.T, cfg config.Config, id, body string) {
	t.Helper()
	dir := filepath.Join(cfg.PluginsDir(), id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", id, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(body), 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
}

func TestSyncRecordsALocalizedManifest(t *testing.T) {
	ctx := context.Background()
	service, st, cfg := newSyncService(t)

	writeManifest(t, cfg, "dingtalk", `{"id":"dingtalk","name":"DingTalk Group Robot","version":"1.1.0",
		"hostApiVersion":"^1.0.0","kind":"notifier","entry":"index.js",
		"permissions":{"network":["oapi.dingtalk.com"]},
		"configSchema":{"type":"object"},
		"i18n":{"zh":{"name":"钉钉群机器人"}}}`)

	if err := service.Sync(ctx); err != nil {
		t.Fatalf("sync: %v", err)
	}
	record, err := st.GetPlugin(ctx, "dingtalk")
	if err != nil {
		t.Fatalf("a localized manifest must still be recorded: %v", err)
	}
	if record.Version != "1.1.0" || record.Kind != model.PluginNotifier || record.LastError != "" {
		t.Fatalf("unexpected record: %+v", record)
	}
}

func TestSyncKeepsTheRecordOfABrokenManifest(t *testing.T) {
	ctx := context.Background()
	service, st, cfg := newSyncService(t)

	const manifest = `{"id":"demo","name":"Demo","version":"1.0.0","hostApiVersion":"^1.0.0","kind":"notifier"}`
	writeManifest(t, cfg, "demo", manifest)
	if err := service.Sync(ctx); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	if err := st.SetPluginEnabled(ctx, "demo", false); err != nil {
		t.Fatalf("disable: %v", err)
	}

	// A typo in a field the host does not know about would, if the record were
	// dropped with it, take the operator's configuration along and leave nothing
	// behind saying why the plugin is gone.
	writeManifest(t, cfg, "demo", `{"idd":"demo","kind":"notifier"}`)
	if err := service.Sync(ctx); err != nil {
		t.Fatalf("sync over a broken manifest: %v", err)
	}

	record, err := st.GetPlugin(ctx, "demo")
	if err != nil {
		t.Fatalf("a broken manifest must keep its record: %v", err)
	}
	if record.LastError == "" {
		t.Error("the record has to say what is wrong with the manifest")
	}
	if record.Enabled {
		t.Error("reconciling a broken manifest must not re-enable a disabled plugin")
	}

	// Fixed on disk, the plugin is simply itself again.
	writeManifest(t, cfg, "demo", manifest)
	if err := service.Sync(ctx); err != nil {
		t.Fatalf("sync over the fixed manifest: %v", err)
	}
	if record, err := st.GetPlugin(ctx, "demo"); err != nil {
		t.Fatalf("get after the fix: %v", err)
	} else if record.LastError != "" {
		t.Errorf("the failure note outlived the failure: %q", record.LastError)
	}
}

func TestSyncDropsAGoneDirectory(t *testing.T) {
	ctx := context.Background()
	service, st, cfg := newSyncService(t)

	writeManifest(t, cfg, "demo", `{"id":"demo","name":"Demo","version":"1.0.0","hostApiVersion":"^1.0.0","kind":"notifier"}`)
	if err := service.Sync(ctx); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(cfg.PluginsDir(), "demo")); err != nil {
		t.Fatalf("remove dir: %v", err)
	}
	if err := service.Sync(ctx); err != nil {
		t.Fatalf("sync after removal: %v", err)
	}
	if _, err := st.GetPlugin(ctx, "demo"); err == nil {
		t.Fatal("a plugin whose directory is gone loses its record")
	}
}

// The list view carries the manifest's display labels so pickers can lead
// with the readable name; a manifest that no longer parses keeps its record
// and simply contributes no labels.
func TestListCarriesManifestLabels(t *testing.T) {
	ctx := context.Background()
	service, _, cfg := newSyncService(t)

	writeManifest(t, cfg, "dingtalk", `{"id":"dingtalk","name":"DingTalk Group Robot","version":"1.1.0",
		"hostApiVersion":"^1.0.0","kind":"notifier","entry":"index.js",
		"permissions":{"network":["oapi.dingtalk.com"]},
		"i18n":{"zh":{"name":"钉钉群机器人"}}}`)
	writeManifest(t, cfg, "demo", `{"id":"demo","name":"Demo","version":"1.0.0","hostApiVersion":"^1.0.0","kind":"notifier"}`)
	if err := service.Sync(ctx); err != nil {
		t.Fatalf("sync: %v", err)
	}
	writeManifest(t, cfg, "demo", `{"idd":"demo","kind":"notifier"}`)
	if err := service.Sync(ctx); err != nil {
		t.Fatalf("sync over a broken manifest: %v", err)
	}

	views, err := service.List(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	byID := map[string]server.PluginView{}
	for _, view := range views {
		byID[view.ID] = view
	}
	dingtalk, ok := byID["dingtalk"]
	if !ok {
		t.Fatal("dingtalk missing from the list")
	}
	if dingtalk.Name != "DingTalk Group Robot" {
		t.Errorf("list name = %q, want the manifest name", dingtalk.Name)
	}
	if !strings.Contains(string(dingtalk.I18n), "钉钉群机器人") {
		t.Errorf("list i18n = %q, want the manifest table passed through", dingtalk.I18n)
	}
	if demo, ok := byID["demo"]; !ok {
		t.Fatal("a plugin with a broken manifest must stay in the list")
	} else if demo.Name != "" || len(demo.I18n) != 0 {
		t.Errorf("broken manifest contributed labels %+v, want none", demo)
	}
}
