package market

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
)

// A hostile or compromised index can name an entry anything, and that name
// ends up in a path the installer deletes before it writes.
func TestInstallRejectsAnIDThatIsNotAPluginID(t *testing.T) {
	ctx := context.Background()
	registry := newFakeRegistry(t)
	registry.publish(t, "dingtalk", "1.0.0")
	registry.index = Index{Version: 1, Plugins: []IndexEntry{{
		ID: "../../victim", Name: "Escape", Version: "1.0.0",
		NpmPackage: "@bangzi-dev/plugin-dingtalk", Source: "official", Kind: "notifier",
	}}}

	installer, _, cfg := newTestInstaller(t, registry)
	// The staging path this id produces is <data-dir>/../victim/1.0.0, which
	// the installer clears before it unpacks anything.
	keep := filepath.Join(filepath.Dir(cfg.DataDir), "victim", "1.0.0", "keep.txt")
	if err := os.MkdirAll(filepath.Dir(keep), 0o750); err != nil {
		t.Fatalf("create victim: %v", err)
	}
	if err := os.WriteFile(keep, []byte("still here"), 0o600); err != nil {
		t.Fatalf("write victim file: %v", err)
	}

	_, err := installer.Install(ctx, "../../victim", "")
	if err == nil {
		t.Fatal("an index entry whose id is a path must be refused")
	}
	if !strings.Contains(err.Error(), "plugin id") {
		t.Fatalf("the error should say the id is not usable, got %v", err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("the installer touched a directory outside the data dir: %v", err)
	}
}

// The version comes back from the registry, so it is remote input too.
func TestInstallRejectsAVersionThatIsNotSemver(t *testing.T) {
	ctx := context.Background()
	registry := newFakeRegistry(t)
	registry.index = Index{Version: 1, Plugins: []IndexEntry{{
		ID: "dingtalk", Name: "DingTalk", Version: "1.0.0",
		NpmPackage: "@bangzi-dev/plugin-dingtalk", Source: "official", Kind: "notifier",
	}}}

	const escaping = "../../../victim"
	name := "@bangzi-dev/plugin-dingtalk"
	payload := buildTarball(t, pluginFiles("dingtalk", escaping))
	registry.tarballs[name+"@"+escaping] = payload
	registry.integrities[name+"@"+escaping] = integrityOf(payload)

	installer, _, cfg := newTestInstaller(t, registry)
	victim := filepath.Join(filepath.Dir(cfg.DataDir), "victim")
	if err := os.MkdirAll(victim, 0o750); err != nil {
		t.Fatalf("create victim: %v", err)
	}
	keep := filepath.Join(victim, "keep.txt")
	if err := os.WriteFile(keep, []byte("still here"), 0o600); err != nil {
		t.Fatalf("write victim file: %v", err)
	}

	if _, err := installer.Install(ctx, "dingtalk", escaping); err == nil {
		t.Fatal("a version that is not a semver version must be refused")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("the installer touched a directory outside the data dir: %v", err)
	}
}

// A theme is never trial-run, so nothing else would catch a manifest that
// breaks the contract.
func TestInstallValidatesTheManifest(t *testing.T) {
	ctx := context.Background()
	registry := newFakeRegistry(t)

	name := "@bangzi-dev/theme-midnight"
	payload := buildTarball(t, map[string]string{
		"package/manifest.json": `{"id":"midnight","name":"Midnight","version":"1.0.0","hostApiVersion":"^1.0.0","kind":"theme","entry":"index.js"}`,
		"package/theme.css":     ":root{--bg:#000}",
		"package/package.json":  `{"name":"@bangzi-dev/theme-midnight","version":"1.0.0"}`,
	})
	registry.tarballs[name+"@1.0.0"] = payload
	registry.integrities[name+"@1.0.0"] = integrityOf(payload)
	registry.index = Index{Version: 1, Plugins: []IndexEntry{{
		ID: "midnight", Name: "Midnight", Version: "1.0.0",
		NpmPackage: name, Source: "official", Kind: "theme",
	}}}

	installer, _, cfg := newTestInstaller(t, registry)
	_, err := installer.Install(ctx, "midnight", "")
	if err == nil {
		t.Fatal("a theme whose manifest breaks the contract must not be installed")
	}
	if !strings.Contains(err.Error(), "entry") {
		t.Fatalf("the error should name the offending field, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(cfg.ThemesDir(), "midnight")); !os.IsNotExist(err) {
		t.Fatalf("an invalid theme must not be activated: %v", err)
	}
}

// manifest.icon names a file inside the package. Pointing at one the tarball
// left out would only surface much later, as a plugin that refuses to display.
func TestInstallRefusesADeclaredIconThatIsMissing(t *testing.T) {
	ctx := context.Background()
	registry := newFakeRegistry(t)

	files := pluginFiles("dingtalk", "1.0.0")
	files["package/manifest.json"] = strings.Replace(
		files["package/manifest.json"], `"entry":"index.js"`, `"icon":"logo.svg","entry":"index.js"`, 1)
	payload := buildTarball(t, files)
	const name = "@bangzi-dev/plugin-dingtalk"
	registry.tarballs[name+"@1.0.0"] = payload
	registry.integrities[name+"@1.0.0"] = integrityOf(payload)
	registry.index = Index{Version: 1, Plugins: []IndexEntry{{
		ID: "dingtalk", Name: "DingTalk", Version: "1.0.0",
		NpmPackage: name, Source: "official", Kind: "notifier", HostAPIVersion: "^1.0.0",
	}}}

	installer, _, cfg := newTestInstaller(t, registry)
	_, err := installer.Install(ctx, "dingtalk", "")
	if err == nil {
		t.Fatal("a manifest naming an icon the package omits must not install")
	}
	if !strings.Contains(err.Error(), "icon") {
		t.Fatalf("the error should name the icon, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(cfg.PluginsDir(), "dingtalk")); !os.IsNotExist(err) {
		t.Fatalf("a refused install must not activate the plugin: %v", err)
	}
}

func TestInstallKeepsADeclaredIcon(t *testing.T) {
	ctx := context.Background()
	registry := newFakeRegistry(t)

	files := pluginFiles("dingtalk", "1.0.0")
	files["package/manifest.json"] = strings.Replace(
		files["package/manifest.json"], `"entry":"index.js"`, `"icon":"assets/icon.png","entry":"index.js"`, 1)
	files["package/assets/icon.png"] = "\x89PNG"
	payload := buildTarball(t, files)
	const name = "@bangzi-dev/plugin-dingtalk"
	registry.tarballs[name+"@1.0.0"] = payload
	registry.integrities[name+"@1.0.0"] = integrityOf(payload)
	registry.index = Index{Version: 1, Plugins: []IndexEntry{{
		ID: "dingtalk", Name: "DingTalk", Version: "1.0.0",
		NpmPackage: name, Source: "official", Kind: "notifier", HostAPIVersion: "^1.0.0",
	}}}

	installer, _, cfg := newTestInstaller(t, registry)
	if _, err := installer.Install(ctx, "dingtalk", ""); err != nil {
		t.Fatalf("Install: %v", err)
	}
	dir := filepath.Join(cfg.PluginsDir(), "dingtalk")
	if _, err := os.Stat(filepath.Join(dir, "assets", "icon.png")); err != nil {
		t.Fatalf("the declared icon was not kept: %v", err)
	}
	if _, _, err := manifest.IconFile(dir, "assets/icon.png"); err != nil {
		t.Fatalf("the installed icon must resolve: %v", err)
	}
}
