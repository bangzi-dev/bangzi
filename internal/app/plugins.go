// Package app wires the plugin subsystems to the HTTP layer and keeps the
// plugin records in the database in step with what is on disk.
package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/bangzi-dev/bangzi/internal/config"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
	"github.com/bangzi-dev/bangzi/internal/plugin/market"
	"github.com/bangzi-dev/bangzi/internal/plugin/runtime"
	"github.com/bangzi-dev/bangzi/internal/server"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// PluginService implements the HTTP plugin and market endpoints on top of the
// runtime manager and the market installer.
type PluginService struct {
	cfg       config.Config
	store     *store.Store
	manager   *runtime.Manager
	installer *market.Installer
	logger    *slog.Logger
}

// NewPluginService builds the service. manager may be nil in builds without a
// plugin runtime, in which case plugin operations report a clear error.
func NewPluginService(cfg config.Config, st *store.Store, manager *runtime.Manager, logger *slog.Logger) *PluginService {
	if logger == nil {
		logger = slog.Default()
	}
	var trial market.TrialRunner
	if manager != nil {
		trial = manager
	}
	return &PluginService{
		cfg:       cfg,
		store:     st,
		manager:   manager,
		installer: market.NewInstaller(cfg, st, trial, logger),
		logger:    logger,
	}
}

// Sync reconciles the plugin records with the directories on disk.
//
// A plugin whose directory has been removed loses its record, which is what
// makes a deleted plugin disappear from the channel list instead of leaving a
// channel that fails on every notification.
func (s *PluginService) Sync(ctx context.Context) error {
	onDisk := map[string]manifest.Manifest{}
	// A plugin whose manifest will not parse is on disk but absent from onDisk, which
	// the reconciliation below would read as a deleted directory and answer by dropping
	// the record along with the configuration in it. broken keeps the two apart.
	broken := map[string]string{}

	for _, root := range []string{s.cfg.PluginsDir(), s.cfg.ThemesDir()} {
		entries, err := os.ReadDir(root)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return fmt.Errorf("scan %s: %w", root, err)
		}
		for _, entry := range entries {
			if !entry.IsDir() || !manifest.ValidID(entry.Name()) {
				continue
			}
			dir := filepath.Join(root, entry.Name())
			man, err := manifest.Load(dir)
			if err != nil {
				s.logger.Error("plugin has an unreadable manifest", "dir", dir, "error", err)
				broken[entry.Name()] = err.Error()
				continue
			}
			if man.ID != entry.Name() {
				reason := fmt.Sprintf("manifest: id %q does not match its directory %q", man.ID, entry.Name())
				s.logger.Error("skipping plugin whose manifest id does not match its directory",
					"dir", entry.Name(), "manifestId", man.ID)
				broken[entry.Name()] = reason
				continue
			}
			onDisk[man.ID] = man
		}
	}

	recorded, err := s.store.ListPlugins(ctx)
	if err != nil {
		return fmt.Errorf("list plugin records: %w", err)
	}
	known := make(map[string]struct{}, len(recorded))
	for _, record := range recorded {
		known[record.ID] = struct{}{}
		if _, present := onDisk[record.ID]; present {
			continue
		}
		if reason, damaged := broken[record.ID]; damaged {
			// The directory is there and the plugin is not: keep the record and say so,
			// because a vanished plugin gives an operator nothing to go fix.
			record.LastError = reason
			if err := s.store.UpsertPlugin(ctx, record); err != nil {
				return fmt.Errorf("record broken plugin %s: %w", record.ID, err)
			}
			continue
		}
		if err := s.store.DeletePlugin(ctx, record.ID); err != nil {
			return fmt.Errorf("drop record for %s: %w", record.ID, err)
		}
		s.logger.Info("plugin directory is gone, record removed", "plugin", record.ID)
	}

	for id, man := range onDisk {
		record := model.Plugin{
			ID:      id,
			Kind:    man.Kind,
			Version: man.Version,
			Source:  model.SourceLocal,
			Enabled: true,
		}
		if _, ok := known[id]; ok {
			existing, err := s.store.GetPlugin(ctx, id)
			if err == nil {
				record.Source = existing.Source
				record.Enabled = existing.Enabled
				record.FailureCount = existing.FailureCount
				record.InstalledAt = existing.InstalledAt
				// A manifest note describes the file this pass just re-read, so a
				// plugin that now parses has outgrown it. Anything else in LastError
				// came from running the plugin, and stays until it fails again.
				if !strings.HasPrefix(existing.LastError, "manifest:") {
					record.LastError = existing.LastError
				}
			}
		}
		if err := s.store.UpsertPlugin(ctx, record); err != nil {
			return fmt.Errorf("record plugin %s: %w", id, err)
		}
	}
	return nil
}

// List returns every installed plugin.
func (s *PluginService) List(ctx context.Context) ([]server.PluginView, error) {
	records, err := s.store.ListPlugins(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]server.PluginView, 0, len(records))
	for _, record := range records {
		view := toView(record)
		s.enrichLabels(&view, record)
		out = append(out, view)
	}
	return out, nil
}

// enrichLabels fills a view's display labels from the manifest file. The
// manifest package deliberately does not model the i18n table, so this is a
// pass-through extraction from the same bytes Get forwards: the name for
// pickers that lead with the readable label, the table for the console to
// localize it. An unreadable manifest leaves both empty — Sync has already
// recorded what is wrong with it, and the list must not fail over one label.
func (s *PluginService) enrichLabels(view *server.PluginView, record model.Plugin) {
	path := filepath.Join(s.installDir(record.Kind, record.ID), manifest.FileName)
	file, err := os.Open(path)
	if err != nil {
		return
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, manifest.MaxSizeBytes+1))
	if err != nil || len(raw) > manifest.MaxSizeBytes {
		return
	}
	var doc struct {
		Name string          `json:"name"`
		I18n json.RawMessage `json:"i18n"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return
	}
	view.Name = doc.Name
	view.I18n = doc.I18n
}

// Get returns one plugin with its manifest and configuration schema.
func (s *PluginService) Get(ctx context.Context, id string) (server.PluginDetail, error) {
	record, err := s.store.GetPlugin(ctx, id)
	if err != nil {
		return server.PluginDetail{}, err
	}

	dir := s.installDir(record.Kind, id)
	man, err := manifest.Load(dir)
	if err != nil {
		return server.PluginDetail{}, fmt.Errorf("read manifest for %s: %w", id, err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, manifest.FileName))
	if err != nil {
		return server.PluginDetail{}, fmt.Errorf("read manifest for %s: %w", id, err)
	}
	if !json.Valid(raw) {
		return server.PluginDetail{}, fmt.Errorf("manifest for %s is not valid JSON", id)
	}

	detail := server.PluginDetail{
		PluginView:        toView(record),
		Manifest:          json.RawMessage(raw),
		Permissions:       server.Permissions{Network: man.Permissions.Network, EndpointFields: man.Permissions.EndpointFields},
		InstalledVersions: s.installer.RetainedVersions(id),
	}
	s.enrichLabels(&detail.PluginView, record)
	if len(man.ConfigSchema) > 0 {
		detail.ConfigSchema = man.ConfigSchema
	}
	if detail.InstalledVersions == nil {
		detail.InstalledVersions = []string{}
	}
	if detail.Permissions.Network == nil {
		detail.Permissions.Network = []string{}
	}
	return detail, nil
}

// Icon returns the icon bytes of an installed plugin and the content type to
// serve them as. The icon is never stored: it is derived from the plugin
// directory, the same way its name and description are.
func (s *PluginService) Icon(ctx context.Context, id string) ([]byte, string, error) {
	if !manifest.ValidID(id) {
		return nil, "", fmt.Errorf("invalid plugin id %q", id)
	}
	record, err := s.store.GetPlugin(ctx, id)
	if err != nil {
		return nil, "", err
	}
	dir := s.installDir(record.Kind, id)
	man, err := manifest.Load(dir)
	if err != nil {
		return nil, "", err
	}
	return manifest.IconFile(dir, man.Icon)
}

// SetEnabled toggles a plugin.
func (s *PluginService) SetEnabled(ctx context.Context, id string, enabled bool) error {
	if _, err := s.store.GetPlugin(ctx, id); err != nil {
		return err
	}
	if s.manager != nil {
		if err := s.manager.Enable(ctx, id, enabled); err != nil {
			return err
		}
	}
	return s.store.SetPluginEnabled(ctx, id, enabled)
}

// Uninstall removes a plugin, keeping its configuration.
func (s *PluginService) Uninstall(ctx context.Context, id string) error {
	if s.manager != nil {
		// Dropping the worker before the directory disappears keeps a live
		// worker from holding a path that no longer exists.
		if err := s.manager.Enable(ctx, id, false); err != nil {
			s.logger.Warn("disable plugin before uninstall", "plugin", id, "error", err)
		}
	}
	return s.installer.Uninstall(ctx, id)
}

// Browse lists the remote index.
func (s *PluginService) Browse(ctx context.Context) (server.MarketView, error) {
	result, err := s.installer.Browse(ctx)
	if err != nil {
		return server.MarketView{}, err
	}
	entries := make([]server.MarketEntry, 0, len(result.Entries))
	for _, entry := range result.Entries {
		entries = append(entries, server.MarketEntry{
			ID:               entry.ID,
			Name:             entry.Name,
			Version:          entry.Version,
			Description:      entry.Description,
			Author:           entry.Author,
			NpmPackage:       entry.NpmPackage,
			Source:           entry.Source,
			Kind:             entry.Kind,
			HostApiVersion:   entry.HostAPIVersion,
			Homepage:         entry.Homepage,
			I18n:             entry.I18n,
			IconURL:          market.IconURL(result.IndexURL, entry.Icon),
			InstalledVersion: entry.InstalledVersion,
			UpdateAvailable:  entry.UpdateAvailable,
			Unverified:       entry.Unverified,
		})
	}
	return server.MarketView{
		Plugins:     entries,
		IndexURL:    result.IndexURL,
		RegistryURL: result.RegistryURL,
	}, nil
}

// Install installs a plugin from the index.
func (s *PluginService) Install(ctx context.Context, id, version string) (server.InstallResult, error) {
	installed, err := s.installer.Install(ctx, id, version)
	if err != nil {
		return server.InstallResult{}, err
	}
	return toInstallResult(installed), nil
}

// Upgrade installs the newest indexed version.
func (s *PluginService) Upgrade(ctx context.Context, id string) (server.InstallResult, error) {
	installed, err := s.installer.Upgrade(ctx, id)
	if err != nil {
		return server.InstallResult{}, err
	}
	return toInstallResult(installed), nil
}

// Rollback reactivates the previous version.
func (s *PluginService) Rollback(ctx context.Context, id string) (server.InstallResult, error) {
	installed, err := s.installer.Rollback(ctx, id)
	if err != nil {
		return server.InstallResult{}, err
	}
	return toInstallResult(installed), nil
}

func (s *PluginService) installDir(kind model.PluginKind, id string) string {
	if kind == model.PluginTheme {
		return filepath.Join(s.cfg.ThemesDir(), id)
	}
	return filepath.Join(s.cfg.PluginsDir(), id)
}

func toView(record model.Plugin) server.PluginView {
	return server.PluginView{
		ID:           record.ID,
		Kind:         string(record.Kind),
		Version:      record.Version,
		Source:       string(record.Source),
		Enabled:      record.Enabled,
		FailureCount: record.FailureCount,
		LastError:    record.LastError,
		InstalledAt:  record.InstalledAt,
		UpdatedAt:    record.UpdatedAt,
	}
}

func toInstallResult(installed market.Installed) server.InstallResult {
	permissions := installed.Permissions
	if permissions == nil {
		permissions = []string{}
	}
	return server.InstallResult{
		Plugin:      toView(installed.Plugin),
		Permissions: permissions,
		Unverified:  installed.Unverified,
	}
}

var _ server.PluginService = (*PluginService)(nil)
var _ server.MarketService = (*PluginService)(nil)
