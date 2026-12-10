package market

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"

	"github.com/bangzi-dev/bangzi/internal/config"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
	"github.com/bangzi-dev/bangzi/internal/settings"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// TrialRunner proves a plugin directory compiles and initialises before it is
// allowed to replace a working installation.
type TrialRunner interface {
	TrialRun(ctx context.Context, dir string) error
	Reload(ctx context.Context, pluginID string) error
}

// Installer moves verified artifacts into the data directory.
type Installer struct {
	cfg    config.Config
	store  *store.Store
	trial  TrialRunner
	logger *slog.Logger
	http   *http.Client
}

// NewInstaller builds an installer. trial may be nil, in which case plugins
// are installed without a trial run, which is only acceptable in tests.
func NewInstaller(cfg config.Config, st *store.Store, trial TrialRunner, logger *slog.Logger) *Installer {
	if logger == nil {
		logger = slog.Default()
	}
	return &Installer{
		cfg:    cfg,
		store:  st,
		trial:  trial,
		logger: logger,
		http:   &http.Client{Timeout: 60 * time.Second},
	}
}

// Installed describes the plugin that is now active.
type Installed struct {
	Plugin      model.Plugin
	Manifest    manifest.Manifest
	Permissions []string
	// Unverified is true when the index carried no integrity hash, which only a
	// version 1 index may do. The console shows it, because "installed but not
	// pinned" is something an operator should know.
	Unverified bool
}

// BrowseEntry is an index entry annotated with the local installation state.
type BrowseEntry struct {
	IndexEntry
	InstalledVersion string `json:"installedVersion,omitempty"`
	UpdateAvailable  bool   `json:"updateAvailable"`
	// Unverified marks an entry the index does not pin with an integrity hash.
	Unverified bool `json:"unverified"`
}

// BrowseResult is the store listing plus the addresses it came from.
type BrowseResult struct {
	Entries     []BrowseEntry
	IndexURL    string
	RegistryURL string
}

// Browse fetches the index and annotates it with what is already installed.
func (i *Installer) Browse(ctx context.Context) (BrowseResult, error) {
	cfg, err := settings.Load(ctx, i.store)
	if err != nil {
		return BrowseResult{}, err
	}
	index, err := NewIndexClient(i.http, cfg.IndexURL, fallbackIndexURL(cfg.IndexURL)).Fetch(ctx)
	if err != nil {
		return BrowseResult{}, err
	}

	installed, err := i.store.ListPlugins(ctx)
	if err != nil {
		return BrowseResult{}, err
	}
	current := make(map[string]string, len(installed))
	for _, p := range installed {
		current[p.ID] = p.Version
	}

	entries := make([]BrowseEntry, 0, len(index.Plugins))
	for _, entry := range index.Plugins {
		annotated := BrowseEntry{IndexEntry: entry, Unverified: entry.Integrity == ""}
		if version, ok := current[entry.ID]; ok {
			annotated.InstalledVersion = version
			annotated.UpdateAvailable = compareVersions(entry.Version, version) > 0
		}
		entries = append(entries, annotated)
	}
	return BrowseResult{Entries: entries, IndexURL: cfg.IndexURL, RegistryURL: cfg.PluginRegistry}, nil
}

// Install fetches, verifies and activates a plugin from the index.
func (i *Installer) Install(ctx context.Context, id, version string) (Installed, error) {
	// Both the id and the version end up in paths that are deleted before
	// anything is written, and both can come from outside the host.
	if !manifest.ValidID(id) {
		return Installed{}, fmt.Errorf("%q is not a usable plugin id", id)
	}

	cfg, err := settings.Load(ctx, i.store)
	if err != nil {
		return Installed{}, err
	}
	index, err := NewIndexClient(i.http, cfg.IndexURL, fallbackIndexURL(cfg.IndexURL)).Fetch(ctx)
	if err != nil {
		return Installed{}, err
	}
	entry, ok := index.Find(id)
	if !ok {
		return Installed{}, fmt.Errorf("plugin %q is not in the index", id)
	}
	if entry.NpmPackage == "" {
		return Installed{}, fmt.Errorf("index entry for %q has no npm package", id)
	}

	if version == "" {
		version = entry.Version
	}
	artifact, err := NewNPMClient(i.http, cfg.PluginRegistry).Fetch(ctx, entry.NpmPackage, version)
	if err != nil {
		return Installed{}, err
	}

	// The index's own pin, checked against the bytes that were downloaded. The
	// npm registry's integrity hash already proves the tarball is the one that
	// registry published; this proves it is the one the catalogue named, which
	// is what an operator audited.
	unverified := false
	if entry.Integrity == "" {
		if index.Version >= integrityRequiredFrom {
			return Installed{}, fmt.Errorf("the index entry for %q carries no integrity hash, which index version %d requires",
				entry.ID, index.Version)
		}
		unverified = true
	} else if err := verifySHA256(artifact.Tarball, entry.Integrity); err != nil {
		return Installed{}, fmt.Errorf("plugin %q: %w", entry.ID, err)
	}

	if _, err := semver.StrictNewVersion(artifact.Version); err != nil {
		return Installed{}, fmt.Errorf("the registry returned %q as a version, which is not a semver version", artifact.Version)
	}

	staged := i.versionDir(id, artifact.Version)
	if err := os.RemoveAll(staged); err != nil {
		return Installed{}, fmt.Errorf("clear staging: %w", err)
	}
	if err := Unpack(artifact.Tarball, staged); err != nil {
		os.RemoveAll(staged)
		return Installed{}, err
	}

	man, err := manifest.Load(staged)
	if err != nil {
		os.RemoveAll(staged)
		return Installed{}, fmt.Errorf("read manifest: %w", err)
	}
	if man.ID != entry.ID {
		os.RemoveAll(staged)
		return Installed{}, fmt.Errorf("manifest id %q does not match the index entry %q", man.ID, entry.ID)
	}
	if man.Version != artifact.Version {
		os.RemoveAll(staged)
		return Installed{}, fmt.Errorf("manifest version %q does not match the package version %q", man.Version, artifact.Version)
	}
	if man.Kind != model.PluginKind(entry.Kind) {
		os.RemoveAll(staged)
		return Installed{}, fmt.Errorf("manifest kind %q does not match the index entry %q", man.Kind, entry.Kind)
	}
	// A theme is never trial-run, so this is the only check its manifest gets.
	if err := man.Validate(); err != nil {
		os.RemoveAll(staged)
		return Installed{}, err
	}
	// A manifest may point at an icon the tarball left out, which would otherwise
	// show up much later as a plugin that refuses to display.
	if man.Icon != "" {
		if _, _, err := manifest.IconFile(staged, man.Icon); err != nil {
			os.RemoveAll(staged)
			return Installed{}, fmt.Errorf("manifest icon: %w", err)
		}
	}

	if man.Kind != model.PluginTheme && i.trial != nil {
		if err := i.trial.TrialRun(ctx, staged); err != nil {
			os.RemoveAll(staged)
			return Installed{}, fmt.Errorf("the plugin failed its trial run and was not installed: %w", err)
		}
	}

	if err := i.activate(ctx, man, staged, model.PluginSource(entry.Source)); err != nil {
		return Installed{}, err
	}
	return i.installed(ctx, man, unverified)
}

// Upgrade installs the newest indexed version, keeping the current one for
// rollback.
func (i *Installer) Upgrade(ctx context.Context, id string) (Installed, error) {
	existing, err := i.store.GetPlugin(ctx, id)
	if err != nil {
		return Installed{}, fmt.Errorf("plugin %q is not installed", id)
	}
	cfg, err := settings.Load(ctx, i.store)
	if err != nil {
		return Installed{}, err
	}
	index, err := NewIndexClient(i.http, cfg.IndexURL, fallbackIndexURL(cfg.IndexURL)).Fetch(ctx)
	if err != nil {
		return Installed{}, err
	}
	entry, ok := index.Find(id)
	if !ok {
		return Installed{}, fmt.Errorf("plugin %q is not in the index", id)
	}
	if entry.Version == existing.Version {
		return Installed{}, fmt.Errorf("plugin %q is already at version %s", id, existing.Version)
	}
	return i.Install(ctx, id, entry.Version)
}

// Rollback reactivates the newest retained version that is not the current one.
func (i *Installer) Rollback(ctx context.Context, id string) (Installed, error) {
	existing, err := i.store.GetPlugin(ctx, id)
	if err != nil {
		return Installed{}, fmt.Errorf("plugin %q is not installed", id)
	}

	versions := i.retainedVersions(id)
	candidates := make([]string, 0, len(versions))
	for _, version := range versions {
		if version != existing.Version {
			candidates = append(candidates, version)
		}
	}
	if len(candidates) == 0 {
		return Installed{}, fmt.Errorf("plugin %q has no previous version to roll back to", id)
	}
	sort.Slice(candidates, func(a, b int) bool { return compareVersions(candidates[a], candidates[b]) > 0 })

	target := i.versionDir(id, candidates[0])
	man, err := manifest.Load(target)
	if err != nil {
		return Installed{}, fmt.Errorf("read retained manifest: %w", err)
	}
	if err := man.Validate(); err != nil {
		return Installed{}, fmt.Errorf("the retained version has an invalid manifest: %w", err)
	}
	if man.Kind != model.PluginTheme && i.trial != nil {
		if err := i.trial.TrialRun(ctx, target); err != nil {
			return Installed{}, fmt.Errorf("the retained version failed its trial run: %w", err)
		}
	}
	if err := i.activate(ctx, man, target, existing.Source); err != nil {
		return Installed{}, err
	}
	// A rollback reactivates bytes already on disk, and retention does not keep
	// the index entry that pinned them, so there is nothing to verify here.
	return i.installed(ctx, man, false)
}

// Uninstall removes the active directory and the plugin record. Configuration
// is kept, so reinstalling the same plugin restores the operator's settings.
func (i *Installer) Uninstall(ctx context.Context, id string) error {
	existing, err := i.store.GetPlugin(ctx, id)
	if err != nil {
		return fmt.Errorf("plugin %q is not installed", id)
	}
	dir := i.installDir(existing.Kind, id)
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("remove %s: %w", dir, err)
	}
	if err := os.RemoveAll(i.versionsRoot(id)); err != nil {
		return fmt.Errorf("remove retained versions: %w", err)
	}
	return i.store.DeletePlugin(ctx, id)
}

// RetainedVersions lists the versions kept for rollback, newest first.
func (i *Installer) RetainedVersions(id string) []string {
	versions := i.retainedVersions(id)
	sort.Slice(versions, func(a, b int) bool { return compareVersions(versions[a], versions[b]) > 0 })
	return versions
}

// installed reads back the record that activate wrote, so callers report what
// is stored rather than what they hoped was stored.
func (i *Installer) installed(ctx context.Context, man manifest.Manifest, unverified bool) (Installed, error) {
	record, err := i.store.GetPlugin(ctx, man.ID)
	if err != nil {
		return Installed{}, fmt.Errorf("read installed plugin: %w", err)
	}
	return Installed{
		Plugin:      record,
		Manifest:    man,
		Permissions: man.Permissions.Network,
		Unverified:  unverified,
	}, nil
}

// activate swaps a staged directory into place, retaining whatever it
// replaces. Every step after the current version is moved aside can fail, so
// each of them puts that version back: a half-finished upgrade would leave the
// record, the directory and the running worker disagreeing about what is
// installed.
func (i *Installer) activate(ctx context.Context, man manifest.Manifest, staged string, source model.PluginSource) error {
	destination := i.installDir(man.Kind, man.ID)
	retained := ""

	if existing, err := manifest.Load(destination); err == nil {
		retained = i.versionDir(man.ID, existing.Version)
		if err := os.RemoveAll(retained); err != nil {
			return fmt.Errorf("clear retained version: %w", err)
		}
		if err := os.MkdirAll(filepath.Dir(retained), 0o750); err != nil {
			return fmt.Errorf("create retention directory: %w", err)
		}
		if err := os.Rename(destination, retained); err != nil {
			return fmt.Errorf("retain the current version: %w", err)
		}
	}

	restore := func() {
		os.RemoveAll(destination)
		if retained != "" {
			os.Rename(retained, destination)
		}
	}

	if err := os.MkdirAll(filepath.Dir(destination), 0o750); err != nil {
		restore()
		return fmt.Errorf("create install directory: %w", err)
	}
	if err := os.Rename(staged, destination); err != nil {
		restore()
		return fmt.Errorf("activate plugin: %w", err)
	}

	// The worker has to let go of the code it is running before the record
	// says the new version is the installed one.
	if man.Kind != model.PluginTheme && i.trial != nil {
		if err := i.trial.Reload(ctx, man.ID); err != nil {
			restore()
			return fmt.Errorf("reload plugin after install: %w", err)
		}
	}

	record := model.Plugin{
		ID:      man.ID,
		Kind:    man.Kind,
		Version: man.Version,
		Source:  source,
		Enabled: true,
	}
	if existing, err := i.store.GetPlugin(ctx, man.ID); err == nil {
		// An upgrade must not undo a deliberate decision or hide a failing
		// plugin: the operator disabled it, and the next call decides whether
		// it is healthy again.
		record.InstalledAt = existing.InstalledAt
		record.Enabled = existing.Enabled
		record.FailureCount = existing.FailureCount
		record.LastError = existing.LastError
	}
	if err := i.store.UpsertPlugin(ctx, record); err != nil {
		restore()
		return fmt.Errorf("record plugin: %w", err)
	}

	i.logger.Info("plugin activated", "id", man.ID, "version", man.Version, "kind", man.Kind)
	return nil
}

func (i *Installer) installDir(kind model.PluginKind, id string) string {
	if kind == model.PluginTheme {
		return filepath.Join(i.cfg.ThemesDir(), id)
	}
	return filepath.Join(i.cfg.PluginsDir(), id)
}

// versionsRoot is outside the plugins and themes directories so that plugin
// discovery never mistakes a retained version for an installed plugin.
func (i *Installer) versionsRoot(id string) string {
	return filepath.Join(i.cfg.DataDir, ".versions", id)
}

func (i *Installer) versionDir(id, version string) string {
	return filepath.Join(i.versionsRoot(id), version)
}

func (i *Installer) retainedVersions(id string) []string {
	entries, err := os.ReadDir(i.versionsRoot(id))
	if err != nil {
		return nil
	}
	versions := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			versions = append(versions, entry.Name())
		}
	}
	return versions
}

// fallbackIndexURL returns the raw GitHub address for a jsDelivr index URL, so
// a mirror outage does not take the store down.
func fallbackIndexURL(indexURL string) string {
	const jsdelivrPrefix = "https://cdn.jsdelivr.net/gh/"
	if !strings.HasPrefix(indexURL, jsdelivrPrefix) {
		return ""
	}
	// jsDelivr addresses a repository as gh/<owner>/<repo>@<ref>/<path>.
	rest := strings.TrimPrefix(indexURL, jsdelivrPrefix)
	parts := strings.SplitN(rest, "/", 3)
	if len(parts) < 3 {
		return ""
	}
	repo, ref, ok := strings.Cut(parts[1], "@")
	if !ok {
		ref = "main"
	}
	return fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s/%s", parts[0], repo, ref, parts[2])
}

// compareVersions orders two semantic versions. It returns a negative number
// when a sorts before b, zero when they are equal and a positive number
// otherwise. Pre-release suffixes sort before their release.
func compareVersions(a, b string) int {
	aCore, aPre := splitPrerelease(a)
	bCore, bPre := splitPrerelease(b)

	for i := 0; i < 3; i++ {
		if diff := compareInt(aCore[i], bCore[i]); diff != 0 {
			return diff
		}
	}
	switch {
	case aPre == "" && bPre == "":
		return 0
	case aPre == "":
		return 1
	case bPre == "":
		return -1
	case aPre < bPre:
		return -1
	case aPre > bPre:
		return 1
	default:
		return 0
	}
}

func splitPrerelease(version string) ([3]int, string) {
	var core [3]int
	version = strings.TrimPrefix(strings.TrimSpace(version), "v")
	if idx := strings.IndexAny(version, "+"); idx >= 0 {
		version = version[:idx]
	}
	pre := ""
	if idx := strings.Index(version, "-"); idx >= 0 {
		pre = version[idx+1:]
		version = version[:idx]
	}
	for i, part := range strings.SplitN(version, ".", 3) {
		if i > 2 {
			break
		}
		value, err := strconv.Atoi(part)
		if err != nil {
			continue
		}
		core[i] = value
	}
	return core, pre
}

func compareInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}
