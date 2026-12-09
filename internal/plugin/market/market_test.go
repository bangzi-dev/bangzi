package market

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/config"
	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/store"
)

func buildTarball(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	archive := tar.NewWriter(gz)
	for name, content := range files {
		if err := archive.WriteHeader(&tar.Header{
			Name:     name,
			Mode:     0o640,
			Size:     int64(len(content)),
			Typeflag: tar.TypeReg,
		}); err != nil {
			t.Fatalf("write header: %v", err)
		}
		if _, err := archive.Write([]byte(content)); err != nil {
			t.Fatalf("write body: %v", err)
		}
	}
	archive.Close()
	gz.Close()
	return buf.Bytes()
}

func integrityOf(payload []byte) string {
	sum := sha512.Sum512(payload)
	return "sha512-" + base64.StdEncoding.EncodeToString(sum[:])
}

func pluginFiles(id, version string) map[string]string {
	return map[string]string{
		"package/package.json":  fmt.Sprintf(`{"name":"@bangzi-dev/plugin-%s","version":"%s"}`, id, version),
		"package/manifest.json": fmt.Sprintf(`{"id":"%s","name":"%s","version":"%s","hostApiVersion":"^1.0.0","kind":"notifier","description":"d","entry":"index.js","permissions":{"network":["oapi.example.com"]},"configSchema":{"type":"object","properties":{"token":{"type":"string","format":"password"}}}}`, id, id, version),
		"package/index.js":      "module.exports = { notify: function () { return { ok: true }; }, test: function () { return { ok: true }; } };",
		"package/README.md":     "# plugin",
	}
}

func TestUnpackStripsPackagePrefix(t *testing.T) {
	tarball := buildTarball(t, pluginFiles("dingtalk", "1.0.0"))
	target := filepath.Join(t.TempDir(), "out")

	if err := Unpack(tarball, target); err != nil {
		t.Fatalf("Unpack: %v", err)
	}
	for _, name := range []string{"package.json", "manifest.json", "index.js", "README.md"} {
		if _, err := os.Stat(filepath.Join(target, name)); err != nil {
			t.Errorf("%s was not unpacked to the root: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(target, "package")); !os.IsNotExist(err) {
		t.Error("the npm package prefix must be stripped")
	}
}

func TestUnpackRejectsTraversal(t *testing.T) {
	tarball := buildTarball(t, map[string]string{"package/../../escape.js": "x"})
	if err := Unpack(tarball, filepath.Join(t.TempDir(), "out")); err == nil {
		t.Fatal("expected a traversal entry to be rejected")
	}
}

func TestUnpackRejectsUnexpectedFiles(t *testing.T) {
	files := pluginFiles("dingtalk", "1.0.0")
	files["package/postinstall.sh"] = "rm -rf /"
	if err := Unpack(buildTarball(t, files), filepath.Join(t.TempDir(), "out")); err == nil {
		t.Fatal("expected an unexpected file to be rejected")
	}
}

func TestUnpackRejectsSymlinks(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	archive := tar.NewWriter(gz)
	if err := archive.WriteHeader(&tar.Header{
		Name: "package/link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd",
	}); err != nil {
		t.Fatalf("write header: %v", err)
	}
	archive.Close()
	gz.Close()

	if err := Unpack(buf.Bytes(), filepath.Join(t.TempDir(), "out")); err == nil {
		t.Fatal("expected a symlink entry to be rejected")
	}
}

func TestUnpackAllowsThemeAssets(t *testing.T) {
	tarball := buildTarball(t, map[string]string{
		"package/manifest.json":   `{"id":"midnight","name":"Midnight","version":"1.0.0","hostApiVersion":"^1.0.0","kind":"theme"}`,
		"package/theme.css":       ":root{--bg:#000}",
		"package/assets/logo.svg": "<svg/>",
		"package/package.json":    `{"name":"@bangzi-dev/theme-midnight","version":"1.0.0"}`,
	})
	if err := Unpack(tarball, filepath.Join(t.TempDir(), "out")); err != nil {
		t.Fatalf("Unpack: %v", err)
	}
}

func TestVerifyIntegrity(t *testing.T) {
	payload := []byte("hello")
	if err := verifyIntegrity(payload, integrityOf(payload)); err != nil {
		t.Fatalf("matching integrity must verify: %v", err)
	}
	if err := verifyIntegrity(payload, integrityOf([]byte("other"))); err == nil {
		t.Fatal("a mismatched hash must be rejected")
	}
	if err := verifyIntegrity(payload, "sha256-abc"); err == nil {
		t.Fatal("a non-sha512 hash must be rejected")
	}
	if err := verifyIntegrity(payload, ""); err == nil {
		t.Fatal("a missing hash must be rejected")
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.0", 0},
		{"1.0.1", "1.0.0", 1},
		{"1.1.0", "1.0.9", 1},
		{"2.0.0", "1.9.9", 1},
		{"1.0.0", "1.0.0-rc1", 1},
		{"1.0.0-rc1", "1.0.0-rc2", -1},
		{"v1.2.3", "1.2.3", 0},
		{"1.2.3+build", "1.2.3", 0},
	}
	for _, tc := range cases {
		got := compareVersions(tc.a, tc.b)
		if (got > 0) != (tc.want > 0) || (got < 0) != (tc.want < 0) {
			t.Errorf("compareVersions(%q, %q) = %d, want sign of %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestFallbackIndexURL(t *testing.T) {
	got := fallbackIndexURL("https://cdn.jsdelivr.net/gh/bangzi-dev/plugins@main/registry.json")
	want := "https://raw.githubusercontent.com/bangzi-dev/plugins/main/registry.json"
	if got != want {
		t.Errorf("fallback = %q, want %q", got, want)
	}
	if fallbackIndexURL("https://example.test/registry.json") != "" {
		t.Error("a non-jsDelivr index must have no automatic fallback")
	}
}

type fakeRegistry struct {
	server      *httptest.Server
	tarballs    map[string][]byte
	integrities map[string]string
	index       Index
}

func newFakeRegistry(t *testing.T) *fakeRegistry {
	t.Helper()
	f := &fakeRegistry{tarballs: map[string][]byte{}, integrities: map[string]string{}}

	// A scoped package name arrives percent-encoded, so the handler works on
	// the escaped path rather than relying on ServeMux pattern matching.
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		escaped := r.URL.EscapedPath()
		switch {
		case escaped == "/registry.json":
			json.NewEncoder(w).Encode(f.index)

		case strings.HasPrefix(escaped, "/pkg/"):
			name, err := url.PathUnescape(strings.TrimPrefix(escaped, "/pkg/"))
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			versions := map[string]any{}
			latest := ""
			for key := range f.tarballs {
				// A scoped package name itself starts with "@", so the version
				// separator is the last one.
				idx := strings.LastIndex(key, "@")
				if idx <= 0 || key[:idx] != name {
					continue
				}
				version := key[idx+1:]
				versions[version] = map[string]any{
					"version": version,
					"dist": map[string]any{
						"tarball":   f.server.URL + "/tarball/" + url.PathEscape(name) + "@" + version,
						"integrity": f.integrities[key],
					},
				}
				if latest == "" || compareVersions(version, latest) > 0 {
					latest = version
				}
			}
			if len(versions) == 0 {
				http.NotFound(w, r)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{
				"name":      name,
				"dist-tags": map[string]string{"latest": latest},
				"versions":  versions,
			})

		case strings.HasPrefix(escaped, "/tarball/"):
			key, err := url.PathUnescape(strings.TrimPrefix(escaped, "/tarball/"))
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			payload, ok := f.tarballs[key]
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.Write(payload)

		default:
			http.NotFound(w, r)
		}
	})

	f.server = httptest.NewServer(handler)
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeRegistry) publish(t *testing.T, id, version string) {
	t.Helper()
	name := "@bangzi-dev/plugin-" + id
	payload := buildTarball(t, pluginFiles(id, version))
	f.tarballs[name+"@"+version] = payload
	f.integrities[name+"@"+version] = integrityOf(payload)
}

func newTestInstaller(t *testing.T, registry *fakeRegistry) (*Installer, *store.Store, config.Config) {
	t.Helper()
	return newTestInstallerWithTrial(t, registry, nil)
}

func newTestInstallerWithTrial(t *testing.T, registry *fakeRegistry, trial TrialRunner) (*Installer, *store.Store, config.Config) {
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

	if err := st.SetSetting(ctx, "plugin_registry", registry.server.URL+"/pkg"); err != nil {
		t.Fatalf("set registry: %v", err)
	}
	if err := st.SetSetting(ctx, "index_url", registry.server.URL+"/registry.json"); err != nil {
		t.Fatalf("set index: %v", err)
	}

	return NewInstaller(cfg, st, trial, nil), st, cfg
}

func TestInstallUpgradeRollback(t *testing.T) {
	ctx := context.Background()
	registry := newFakeRegistry(t)
	registry.publish(t, "dingtalk", "1.0.0")
	registry.index = Index{Version: 1, Plugins: []IndexEntry{{
		ID: "dingtalk", Name: "DingTalk", Version: "1.0.0",
		NpmPackage: "@bangzi-dev/plugin-dingtalk", Source: "official", Kind: "notifier",
		HostAPIVersion: "^1.0.0",
	}}}

	installer, st, cfg := newTestInstaller(t, registry)

	installed, err := installer.Install(ctx, "dingtalk", "")
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if installed.Plugin.Version != "1.0.0" || installed.Plugin.Kind != "notifier" {
		t.Errorf("unexpected installed plugin: %+v", installed.Plugin)
	}
	if len(installed.Permissions) != 1 || installed.Permissions[0] != "oapi.example.com" {
		t.Errorf("permissions = %v", installed.Permissions)
	}
	if _, err := os.Stat(filepath.Join(cfg.PluginsDir(), "dingtalk", "index.js")); err != nil {
		t.Errorf("plugin was not activated: %v", err)
	}

	// Publish a newer version and upgrade.
	registry.publish(t, "dingtalk", "1.1.0")
	registry.index.Plugins[0].Version = "1.1.0"

	upgraded, err := installer.Upgrade(ctx, "dingtalk")
	if err != nil {
		t.Fatalf("Upgrade: %v", err)
	}
	if upgraded.Plugin.Version != "1.1.0" {
		t.Errorf("upgraded version = %s", upgraded.Plugin.Version)
	}
	if _, err := os.Stat(filepath.Join(cfg.PluginsDir(), "dingtalk", "manifest.json")); err != nil {
		t.Errorf("plugin directory missing after upgrade: %v", err)
	}

	retained := installer.RetainedVersions("dingtalk")
	if len(retained) != 1 || retained[0] != "1.0.0" {
		t.Fatalf("retained versions = %v", retained)
	}

	rolled, err := installer.Rollback(ctx, "dingtalk")
	if err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if rolled.Plugin.Version != "1.0.0" {
		t.Errorf("rolled back version = %s", rolled.Plugin.Version)
	}

	record, err := st.GetPlugin(ctx, "dingtalk")
	if err != nil {
		t.Fatalf("GetPlugin: %v", err)
	}
	if record.Version != "1.0.0" {
		t.Errorf("stored version after rollback = %s", record.Version)
	}
}

func TestInstallRejectsTamperedTarball(t *testing.T) {
	ctx := context.Background()
	registry := newFakeRegistry(t)
	registry.publish(t, "dingtalk", "1.0.0")
	registry.index = Index{Version: 1, Plugins: []IndexEntry{{
		ID: "dingtalk", Name: "DingTalk", Version: "1.0.0",
		NpmPackage: "@bangzi-dev/plugin-dingtalk", Source: "official", Kind: "notifier",
	}}}

	// Serve different bytes than the integrity hash that was published.
	key := "@bangzi-dev/plugin-dingtalk@1.0.0"
	registry.tarballs[key] = append(append([]byte{}, registry.tarballs[key]...), byte('x'))

	installer, _, _ := newTestInstaller(t, registry)
	if _, err := installer.Install(ctx, "dingtalk", ""); err == nil {
		t.Fatal("expected a tampered tarball to be rejected")
	}
}

func TestInstallRejectsManifestMismatch(t *testing.T) {
	ctx := context.Background()
	registry := newFakeRegistry(t)
	registry.publish(t, "dingtalk", "1.0.0")
	registry.index = Index{Version: 1, Plugins: []IndexEntry{{
		ID: "feishu", Name: "Feishu", Version: "1.0.0",
		NpmPackage: "@bangzi-dev/plugin-dingtalk", Source: "official", Kind: "notifier",
	}}}

	installer, _, _ := newTestInstaller(t, registry)
	_, err := installer.Install(ctx, "feishu", "")
	if err == nil || !strings.Contains(err.Error(), "does not match the index entry") {
		t.Fatalf("expected a manifest id mismatch, got %v", err)
	}
}

func TestBrowseAnnotatesInstalledState(t *testing.T) {
	ctx := context.Background()
	registry := newFakeRegistry(t)
	registry.publish(t, "dingtalk", "1.0.0")
	registry.publish(t, "feishu", "2.0.0")
	registry.index = Index{Version: 1, Plugins: []IndexEntry{
		{ID: "dingtalk", Name: "DingTalk", Version: "1.0.0", NpmPackage: "@bangzi-dev/plugin-dingtalk", Source: "official", Kind: "notifier"},
		{ID: "feishu", Name: "Feishu", Version: "2.0.0", NpmPackage: "@bangzi-dev/plugin-feishu", Source: "community", Kind: "notifier"},
	}}

	installer, _, _ := newTestInstaller(t, registry)
	if _, err := installer.Install(ctx, "dingtalk", ""); err != nil {
		t.Fatalf("Install: %v", err)
	}

	result, err := installer.Browse(ctx)
	if err != nil {
		t.Fatalf("Browse: %v", err)
	}
	if len(result.Entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(result.Entries))
	}
	byID := map[string]BrowseEntry{}
	for _, entry := range result.Entries {
		byID[entry.ID] = entry
	}
	if byID["dingtalk"].InstalledVersion != "1.0.0" || byID["dingtalk"].UpdateAvailable {
		t.Errorf("installed entry = %+v", byID["dingtalk"])
	}
	if byID["feishu"].InstalledVersion != "" {
		t.Errorf("uninstalled entry must have no installed version: %+v", byID["feishu"])
	}
}

func TestUninstallKeepsConfiguration(t *testing.T) {
	ctx := context.Background()
	registry := newFakeRegistry(t)
	registry.publish(t, "dingtalk", "1.0.0")
	registry.index = Index{Version: 1, Plugins: []IndexEntry{{
		ID: "dingtalk", Name: "DingTalk", Version: "1.0.0",
		NpmPackage: "@bangzi-dev/plugin-dingtalk", Source: "official", Kind: "notifier",
	}}}

	installer, st, cfg := newTestInstaller(t, registry)
	if _, err := installer.Install(ctx, "dingtalk", ""); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if err := st.SetPluginConfig(ctx, "dingtalk", "token", "secret"); err != nil {
		t.Fatalf("SetPluginConfig: %v", err)
	}

	if err := installer.Uninstall(ctx, "dingtalk"); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cfg.PluginsDir(), "dingtalk")); !os.IsNotExist(err) {
		t.Error("plugin directory should be gone")
	}
	value, err := st.GetPluginConfig(ctx, "dingtalk", "token")
	if err != nil {
		t.Fatalf("configuration should survive an uninstall: %v", err)
	}
	if value != "secret" {
		t.Errorf("configuration = %q", value)
	}
}

// The package whitelist is not theme-only: a notifier ships its own icon the
// same way, and the console serves it from the plugin directory.
func TestUnpackAllowsAPluginIcon(t *testing.T) {
	files := pluginFiles("dingtalk", "1.0.0")
	files["package/icon.svg"] = "<svg/>"
	files["package/logo.svg"] = "<svg/>"
	files["package/assets/icon.png"] = "\x89PNG"

	target := filepath.Join(t.TempDir(), "out")
	if err := Unpack(buildTarball(t, files), target); err != nil {
		t.Fatalf("Unpack: %v", err)
	}
	for _, name := range []string{"icon.svg", "logo.svg", "assets/icon.png"} {
		if _, err := os.Stat(filepath.Join(target, name)); err != nil {
			t.Errorf("%s was not unpacked: %v", name, err)
		}
	}
}
