package store

import (
	"context"
	"fmt"
	"time"

	"github.com/bangzi-dev/bangzi/internal/db/dbgen"
	"github.com/bangzi-dev/bangzi/internal/model"
)

// UpsertPlugin inserts or replaces an installed plugin record.
func (s *Store) UpsertPlugin(ctx context.Context, p model.Plugin) error {
	now := time.Now().UTC()
	if p.InstalledAt.IsZero() {
		p.InstalledAt = now
	}
	p.UpdatedAt = now
	return s.queries.UpsertPlugin(ctx, dbgen.UpsertPluginParams{
		ID:           p.ID,
		Kind:         string(p.Kind),
		Version:      p.Version,
		Source:       string(p.Source),
		Enabled:      boolToInt(p.Enabled),
		FailureCount: int64(p.FailureCount),
		LastError:    p.LastError,
		InstalledAt:  fmtTime(p.InstalledAt),
		UpdatedAt:    fmtTime(p.UpdatedAt),
	})
}

// GetPlugin loads one plugin record.
func (s *Store) GetPlugin(ctx context.Context, id string) (model.Plugin, error) {
	row, err := s.queries.GetPlugin(ctx, id)
	if err != nil {
		return model.Plugin{}, wrapNotFound(err)
	}
	return pluginFromRow(row), nil
}

// ListPlugins returns every installed plugin record.
func (s *Store) ListPlugins(ctx context.Context) ([]model.Plugin, error) {
	rows, err := s.queries.ListPlugins(ctx)
	if err != nil {
		return nil, fmt.Errorf("list plugins: %w", err)
	}
	return pluginsFromRows(rows), nil
}

// ListPluginsByKind returns installed plugins of one kind.
func (s *Store) ListPluginsByKind(ctx context.Context, kind model.PluginKind) ([]model.Plugin, error) {
	rows, err := s.queries.ListPluginsByKind(ctx, string(kind))
	if err != nil {
		return nil, fmt.Errorf("list plugins by kind: %w", err)
	}
	return pluginsFromRows(rows), nil
}

// SetPluginEnabled toggles a plugin.
func (s *Store) SetPluginEnabled(ctx context.Context, id string, enabled bool) error {
	return s.queries.SetPluginEnabled(ctx, dbgen.SetPluginEnabledParams{
		Enabled:   boolToInt(enabled),
		UpdatedAt: fmtTime(time.Now().UTC()),
		ID:        id,
	})
}

// SetPluginStatus records the runtime health of a plugin.
func (s *Store) SetPluginStatus(ctx context.Context, id string, enabled bool, failureCount int, lastError string) error {
	return s.queries.SetPluginStatus(ctx, dbgen.SetPluginStatusParams{
		Enabled:      boolToInt(enabled),
		FailureCount: int64(failureCount),
		LastError:    lastError,
		UpdatedAt:    fmtTime(time.Now().UTC()),
		ID:           id,
	})
}

// DeletePlugin removes a plugin record. Its configuration is kept unless the
// caller clears it explicitly.
func (s *Store) DeletePlugin(ctx context.Context, id string) error {
	return s.queries.DeletePlugin(ctx, id)
}

// SetPluginConfig writes one namespaced plugin configuration value.
func (s *Store) SetPluginConfig(ctx context.Context, pluginID, key, value string) error {
	return s.queries.SetPluginConfig(ctx, dbgen.SetPluginConfigParams{
		PluginID: pluginID,
		Key:      key,
		Value:    value,
	})
}

// GetPluginConfig reads one namespaced plugin configuration value.
func (s *Store) GetPluginConfig(ctx context.Context, pluginID, key string) (string, error) {
	value, err := s.queries.GetPluginConfig(ctx, dbgen.GetPluginConfigParams{
		PluginID: pluginID,
		Key:      key,
	})
	if err != nil {
		return "", wrapNotFound(err)
	}
	return value, nil
}

// ListPluginConfigs returns every configuration value of one plugin.
func (s *Store) ListPluginConfigs(ctx context.Context, pluginID string) (map[string]string, error) {
	rows, err := s.queries.ListPluginConfigs(ctx, pluginID)
	if err != nil {
		return nil, fmt.Errorf("list plugin configs: %w", err)
	}
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		out[row.Key] = row.Value
	}
	return out, nil
}

// DeletePluginConfigs clears the whole configuration namespace of a plugin.
func (s *Store) DeletePluginConfigs(ctx context.Context, pluginID string) error {
	return s.queries.DeletePluginConfigs(ctx, pluginID)
}

// KVSet writes one plugin KV entry.
func (s *Store) KVSet(ctx context.Context, pluginID, key, value string) error {
	return s.queries.KVSet(ctx, dbgen.KVSetParams{
		PluginID: pluginID,
		Key:      key,
		Value:    value,
	})
}

// KVGet reads one plugin KV entry.
func (s *Store) KVGet(ctx context.Context, pluginID, key string) (string, error) {
	value, err := s.queries.KVGet(ctx, dbgen.KVGetParams{
		PluginID: pluginID,
		Key:      key,
	})
	if err != nil {
		return "", wrapNotFound(err)
	}
	return value, nil
}

// KVDel removes one plugin KV entry.
func (s *Store) KVDel(ctx context.Context, pluginID, key string) error {
	return s.queries.KVDel(ctx, dbgen.KVDelParams{
		PluginID: pluginID,
		Key:      key,
	})
}

// KVList returns every KV entry of one plugin.
func (s *Store) KVList(ctx context.Context, pluginID string) (map[string]string, error) {
	rows, err := s.queries.KVList(ctx, pluginID)
	if err != nil {
		return nil, fmt.Errorf("list plugin kv: %w", err)
	}
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		out[row.Key] = row.Value
	}
	return out, nil
}

// KVDeleteAll clears the whole KV namespace of a plugin.
func (s *Store) KVDeleteAll(ctx context.Context, pluginID string) error {
	return s.queries.KVDeleteAll(ctx, pluginID)
}

func pluginFromRow(row dbgen.Plugin) model.Plugin {
	return model.Plugin{
		ID:           row.ID,
		Kind:         model.PluginKind(row.Kind),
		Version:      row.Version,
		Source:       model.PluginSource(row.Source),
		Enabled:      intToBool(row.Enabled),
		FailureCount: int(row.FailureCount),
		LastError:    row.LastError,
		InstalledAt:  parseTime(row.InstalledAt),
		UpdatedAt:    parseTime(row.UpdatedAt),
	}
}

func pluginsFromRows(rows []dbgen.Plugin) []model.Plugin {
	out := make([]model.Plugin, 0, len(rows))
	for _, row := range rows {
		out = append(out, pluginFromRow(row))
	}
	return out
}
