package market

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sha256Of is the digest shape registry.json carries: the packed tarball,
// hashed with the same function every mirror and tool already has.
func sha256Of(payload []byte) string {
	sum := sha256.Sum256(payload)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// publishWith returns the packed artifact for an id/version, so a test can hash
// exactly the bytes the registry will serve.
func publishWith(t *testing.T, registry *fakeRegistry, id, version string) []byte {
	t.Helper()
	registry.publish(t, id, version)
	name := "@bangzi-dev/plugin-" + id
	return registry.tarballs[name+"@"+version]
}

func entryWith(id, version, integrity string) IndexEntry {
	return IndexEntry{
		ID: id, Name: id, Version: version, Integrity: integrity,
		NpmPackage: "@bangzi-dev/plugin-" + id, Source: "official", Kind: "notifier",
		HostAPIVersion: "^1.0.0",
	}
}

// The index naming a digest is what lets an operator pin what they audited:
// the host now refuses bytes that do not match the catalogue.
func TestInstallAcceptsAMatchingIndexIntegrity(t *testing.T) {
	ctx := context.Background()
	registry := newFakeRegistry(t)
	payload := publishWith(t, registry, "dingtalk", "1.0.0")
	registry.index = Index{Version: 2, Plugins: []IndexEntry{entryWith("dingtalk", "1.0.0", sha256Of(payload))}}

	installer, _, cfg := newTestInstaller(t, registry)
	installed, err := installer.Install(ctx, "dingtalk", "")
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if installed.Unverified {
		t.Error("a verified install must not be reported as unverified")
	}
	if _, err := os.Stat(filepath.Join(cfg.PluginsDir(), "dingtalk", "index.js")); err != nil {
		t.Errorf("plugin was not activated: %v", err)
	}
}

// A tampered artifact, or a transport that handed back something else, has to
// be refused before anything is activated. The existing version stays.
func TestInstallRefusesAMismatchedIndexIntegrity(t *testing.T) {
	ctx := context.Background()
	registry := newFakeRegistry(t)
	publishWith(t, registry, "dingtalk", "1.0.0")
	registry.index = Index{Version: 2, Plugins: []IndexEntry{
		entryWith("dingtalk", "1.0.0", "sha256:"+strings.Repeat("0", 64)),
	}}

	installer, _, cfg := newTestInstaller(t, registry)
	_, err := installer.Install(ctx, "dingtalk", "")
	if err == nil {
		t.Fatal("a tarball that does not match the index hash must be refused")
	}
	if !strings.Contains(err.Error(), "integrity") {
		t.Fatalf("the error should name integrity, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(cfg.PluginsDir(), "dingtalk")); !os.IsNotExist(statErr) {
		t.Fatalf("a refused artifact must not be activated: %v", statErr)
	}
	// The staged directory is cleared too, so a retry does not inherit it.
	if _, statErr := os.Stat(installer.versionDir("dingtalk", "1.0.0")); !os.IsNotExist(statErr) {
		t.Errorf("staging was left behind: %v", statErr)
	}
}

// A malformed digest is not a hash the host can check, so it is refused rather
// than silently ignored: that would make a typo look like protection.
func TestInstallRefusesAnUnreadableIntegrityValue(t *testing.T) {
	ctx := context.Background()
	for name, value := range map[string]string{
		"unsupported algorithm": "sha512:" + strings.Repeat("a", 128),
		"not a digest":          "abc123",
		"empty after the colon": "sha256:",
	} {
		t.Run(name, func(t *testing.T) {
			registry := newFakeRegistry(t)
			publishWith(t, registry, "dingtalk", "1.0.0")
			registry.index = Index{Version: 2, Plugins: []IndexEntry{entryWith("dingtalk", "1.0.0", value)}}

			installer, _, _ := newTestInstaller(t, registry)
			_, err := installer.Install(ctx, "dingtalk", "")
			if err == nil {
				t.Fatalf("%q must be refused", value)
			}
			if !strings.Contains(err.Error(), "integrity") {
				t.Fatalf("the error should name integrity, got %v", err)
			}
		})
	}
}

// The index that ships today (version 1) carries no hashes, and refusing it
// would break every install the moment this host upgrades. It keeps working,
// and says out loud that the artifact was not pinned.
func TestInstallAcceptsALegacyIndexButMarksItUnverified(t *testing.T) {
	ctx := context.Background()
	registry := newFakeRegistry(t)
	publishWith(t, registry, "dingtalk", "1.0.0")
	registry.index = Index{Version: 1, Plugins: []IndexEntry{entryWith("dingtalk", "1.0.0", "")}}

	installer, _, _ := newTestInstaller(t, registry)
	installed, err := installer.Install(ctx, "dingtalk", "")
	if err != nil {
		t.Fatalf("a version 1 index must still install: %v", err)
	}
	if !installed.Unverified {
		t.Error("an entry without an integrity hash must be reported as unverified")
	}
}

// From version 2 on the hash is required: an index that claims the newer schema
// and an entry without a digest is a mistake worth refusing, not waiving.
func TestInstallRefusesAMissingHashInANewerIndex(t *testing.T) {
	ctx := context.Background()
	registry := newFakeRegistry(t)
	publishWith(t, registry, "dingtalk", "1.0.0")
	registry.index = Index{Version: 2, Plugins: []IndexEntry{entryWith("dingtalk", "1.0.0", "")}}

	installer, _, cfg := newTestInstaller(t, registry)
	_, err := installer.Install(ctx, "dingtalk", "")
	if err == nil {
		t.Fatal("an entry without a hash in a version 2 index must be refused")
	}
	if !strings.Contains(err.Error(), "integrity") {
		t.Fatalf("the error should name integrity, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(cfg.PluginsDir(), "dingtalk")); !os.IsNotExist(statErr) {
		t.Fatalf("a refused entry must not be activated: %v", statErr)
	}
}

// An older host must reject a newer index cleanly instead of mis-reading it:
// a field it does not know about could otherwise be ignored in a way that
// silently weakens what it checks.
func TestIndexRejectsAVersionThisHostDoesNotUnderstand(t *testing.T) {
	registry := newFakeRegistry(t)
	registry.index = Index{Version: SupportedIndexVersion + 1, Plugins: []IndexEntry{entryWith("dingtalk", "1.0.0", "")}}

	client := NewIndexClient(registry.server.Client(), registry.server.URL+"/registry.json")
	_, err := client.Fetch(context.Background())
	if err == nil {
		t.Fatal("an index newer than this host must be refused")
	}
	if !strings.Contains(err.Error(), "index version") {
		t.Fatalf("the error should name the index version, got %v", err)
	}
	// The reason reaches the console, so it has to be its own value rather than
	// a parse error that reads like a broken download.
	var indexErr *IndexError
	if !asIndexError(err, &indexErr) {
		t.Fatalf("want an *IndexError, got %T", err)
	}
	if indexErr.Code != ReasonUnsupported {
		t.Errorf("code = %q, want %q", indexErr.Code, ReasonUnsupported)
	}
}

// The marketplace joins the index with what is installed; the badge for an
// unpinned plugin has to be visible there, including for plugins installed
// before this host ever checked an integrity field.
func TestBrowseMarksEntriesWithoutHashes(t *testing.T) {
	ctx := context.Background()
	registry := newFakeRegistry(t)
	payload := publishWith(t, registry, "dingtalk", "1.0.0")
	registry.index = Index{Version: 2, Plugins: []IndexEntry{
		entryWith("dingtalk", "1.0.0", sha256Of(payload)),
		entryWith("bark", "1.0.0", ""),
	}}

	installer, _, _ := newTestInstaller(t, registry)
	result, err := installer.Browse(ctx)
	if err != nil {
		t.Fatalf("Browse: %v", err)
	}
	byID := map[string]BrowseEntry{}
	for _, entry := range result.Entries {
		byID[entry.ID] = entry
	}
	if byID["dingtalk"].Unverified {
		t.Error("a pinned entry must not be marked unverified")
	}
	if !byID["bark"].Unverified {
		t.Error("an entry without a hash must be marked unverified")
	}
}

// asIndexError is errors.As without importing it under a name the package
// already shadows; keeps the test readable.
func asIndexError(err error, target **IndexError) bool {
	for err != nil {
		if typed, ok := err.(*IndexError); ok {
			*target = typed
			return true
		}
		unwrapper, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = unwrapper.Unwrap()
	}
	return false
}
