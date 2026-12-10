// Package settings reads and writes the operator-tunable values that live in
// the settings table rather than in the environment.
package settings

import (
	"context"
	"fmt"
	"strconv"

	"github.com/bangzi-dev/bangzi/internal/store"
)

// Setting keys.
const (
	KeyPluginRegistry = "plugin_registry"
	KeyIndexURL       = "index_url"
	KeyRetentionDays  = "retention_days"
	KeyTimezone       = "timezone"
	KeyEntryPageSlug  = "entry_page_slug"
	KeyMetricsEnabled = "metrics_enabled"
)

// Defaults for a fresh installation.
const (
	DefaultPluginRegistry = "https://registry.npmjs.org"
	// The jsDelivr mirror is the default because it is reachable from mainland
	// China, where the raw GitHub host is not.
	DefaultIndexURL      = "https://cdn.jsdelivr.net/gh/bangzi-dev/plugins@main/registry.json"
	DefaultRetentionDays = 90
	DefaultTimezone      = "UTC"
)

// Settings is the operator-tunable configuration.
type Settings struct {
	PluginRegistry string `json:"pluginRegistry"`
	IndexURL       string `json:"indexUrl"`
	RetentionDays  int    `json:"retentionDays"`
	Timezone       string `json:"timezone"`
	// EntryPageSlug is the page /status opens on; empty means the first one.
	EntryPageSlug string `json:"entryPageSlug"`
	// MetricsEnabled exposes the Prometheus scrape endpoint. Off by default:
	// its labels carry monitor names.
	MetricsEnabled bool `json:"metricsEnabled"`
}

// Defaults returns the settings of a fresh installation.
func Defaults() Settings {
	return Settings{
		PluginRegistry: DefaultPluginRegistry,
		IndexURL:       DefaultIndexURL,
		RetentionDays:  DefaultRetentionDays,
		Timezone:       DefaultTimezone,
	}
}

// Load reads the settings, falling back to defaults for absent keys.
func Load(ctx context.Context, st *store.Store) (Settings, error) {
	out := Defaults()

	raw, err := st.ListSettings(ctx)
	if err != nil {
		return out, err
	}
	if v, ok := raw[KeyPluginRegistry]; ok && v != "" {
		out.PluginRegistry = v
	}
	if v, ok := raw[KeyIndexURL]; ok && v != "" {
		out.IndexURL = v
	}
	if v, ok := raw[KeyRetentionDays]; ok {
		if days, err := strconv.Atoi(v); err == nil && days > 0 {
			out.RetentionDays = days
		}
	}
	if v, ok := raw[KeyTimezone]; ok && v != "" {
		out.Timezone = v
	}
	if v, ok := raw[KeyEntryPageSlug]; ok {
		out.EntryPageSlug = v
	}
	out.MetricsEnabled = raw[KeyMetricsEnabled] == "true"
	return out, nil
}

// Save writes every setting.
func (s Settings) Save(ctx context.Context, st *store.Store) error {
	if s.RetentionDays <= 0 {
		return fmt.Errorf("retentionDays must be positive")
	}
	pairs := map[string]string{
		KeyPluginRegistry: s.PluginRegistry,
		KeyIndexURL:       s.IndexURL,
		KeyRetentionDays:  strconv.Itoa(s.RetentionDays),
		KeyTimezone:       s.Timezone,
		KeyEntryPageSlug:  s.EntryPageSlug,
		KeyMetricsEnabled: strconv.FormatBool(s.MetricsEnabled),
	}
	for key, value := range pairs {
		if err := st.SetSetting(ctx, key, value); err != nil {
			return fmt.Errorf("save setting %s: %w", key, err)
		}
	}
	return nil
}
