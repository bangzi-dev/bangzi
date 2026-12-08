package market

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
)

type refusingWorker struct{}

func (refusingWorker) TrialRun(context.Context, string) error { return nil }

func (refusingWorker) Reload(context.Context, string) error {
	return errors.New("worker refused the new code")
}

func publishDingTalk(t *testing.T, registry *fakeRegistry, versions ...string) {
	t.Helper()
	for _, version := range versions {
		registry.publish(t, "dingtalk", version)
	}
	registry.index = Index{Version: 1, Plugins: []IndexEntry{{
		ID: "dingtalk", Name: "DingTalk", Version: versions[len(versions)-1],
		NpmPackage: "@bangzi-dev/plugin-dingtalk", Source: "official", Kind: "notifier",
		HostAPIVersion: "^1.0.0",
	}}}
}

// An operator who disabled a plugin, or a plugin that is failing, must not be
// silently re-enabled and wiped by an upgrade.
func TestUpgradeKeepsThePluginState(t *testing.T) {
	ctx := context.Background()
	registry := newFakeRegistry(t)
	publishDingTalk(t, registry, "1.0.0", "1.1.0")

	installer, st, _ := newTestInstaller(t, registry)
	if _, err := installer.Install(ctx, "dingtalk", "1.0.0"); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if err := st.SetPluginStatus(ctx, "dingtalk", false, 3, "always down"); err != nil {
		t.Fatalf("SetPluginStatus: %v", err)
	}

	if _, err := installer.Upgrade(ctx, "dingtalk"); err != nil {
		t.Fatalf("Upgrade: %v", err)
	}

	record, err := st.GetPlugin(ctx, "dingtalk")
	if err != nil {
		t.Fatalf("GetPlugin: %v", err)
	}
	if record.Version != "1.1.0" {
		t.Fatalf("version = %s, want 1.1.0", record.Version)
	}
	if record.Enabled {
		t.Error("an upgrade must not re-enable a plugin the operator disabled")
	}
	if record.FailureCount != 3 || record.LastError != "always down" {
		t.Errorf("the health state must survive an upgrade: %+v", record)
	}
}

// The swap moves the current version aside first, so a failure afterwards has
// to put it back.
func TestActivateRestoresTheCurrentVersionWhenTheSwapFails(t *testing.T) {
	ctx := context.Background()
	registry := newFakeRegistry(t)
	publishDingTalk(t, registry, "1.0.0")

	installer, _, cfg := newTestInstaller(t, registry)
	if _, err := installer.Install(ctx, "dingtalk", "1.0.0"); err != nil {
		t.Fatalf("Install: %v", err)
	}
	installed := filepath.Join(cfg.PluginsDir(), "dingtalk")
	man, err := manifest.Load(installed)
	if err != nil {
		t.Fatalf("load manifest: %v", err)
	}

	err = installer.activate(ctx, man, filepath.Join(cfg.DataDir, "staged-that-does-not-exist"), model.SourceOfficial)
	if err == nil {
		t.Fatal("activating a staging directory that is not there must fail")
	}
	if _, err := os.Stat(filepath.Join(installed, "manifest.json")); err != nil {
		t.Fatalf("the current version must still be installed: %v", err)
	}
}

// A worker that keeps serving the old code while the disk holds the new one is
// worse than a failed upgrade.
func TestInstallFailsWhenTheWorkerCannotBeReloaded(t *testing.T) {
	ctx := context.Background()
	registry := newFakeRegistry(t)
	publishDingTalk(t, registry, "1.0.0")

	installer, st, cfg := newTestInstallerWithTrial(t, registry, refusingWorker{})
	if _, err := installer.Install(ctx, "dingtalk", ""); err == nil {
		t.Fatal("an install whose worker cannot be reloaded must fail")
	}
	if _, err := os.Stat(filepath.Join(cfg.PluginsDir(), "dingtalk")); !os.IsNotExist(err) {
		t.Fatalf("nothing may be left installed: %v", err)
	}
	if _, err := st.GetPlugin(ctx, "dingtalk"); err == nil {
		t.Fatal("a failed install must not leave a plugin record")
	}
}

func TestUpgradeRestoresTheCurrentVersionWhenTheWorkerCannotBeReloaded(t *testing.T) {
	ctx := context.Background()
	registry := newFakeRegistry(t)
	publishDingTalk(t, registry, "1.0.0")

	installer, st, cfg := newTestInstaller(t, registry)
	if _, err := installer.Install(ctx, "dingtalk", "1.0.0"); err != nil {
		t.Fatalf("Install: %v", err)
	}

	publishDingTalk(t, registry, "1.0.0", "1.1.0")
	installer.trial = refusingWorker{}

	if _, err := installer.Upgrade(ctx, "dingtalk"); err == nil {
		t.Fatal("an upgrade whose worker cannot be reloaded must fail")
	}
	man, err := manifest.Load(filepath.Join(cfg.PluginsDir(), "dingtalk"))
	if err != nil {
		t.Fatalf("the previous version must still be installed: %v", err)
	}
	if man.Version != "1.0.0" {
		t.Fatalf("installed version = %s, want 1.0.0", man.Version)
	}
	record, err := st.GetPlugin(ctx, "dingtalk")
	if err != nil {
		t.Fatalf("GetPlugin: %v", err)
	}
	if record.Version != "1.0.0" {
		t.Fatalf("recorded version = %s, want 1.0.0", record.Version)
	}
}
