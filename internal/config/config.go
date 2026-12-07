// Package config loads process-level configuration from the environment.
//
// Only values that must be known before the database is open live here;
// everything an operator can change at runtime belongs in the settings table.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Config holds process-level configuration.
type Config struct {
	// HTTPAddr is the listen address of the web server.
	HTTPAddr string
	// DataDir holds the SQLite database, installed plugins and themes.
	DataDir string
	// LogLevel is one of debug, info, warn, error.
	LogLevel string
	// LogFormat is text or json.
	LogFormat string
	// SessionSecret signs session cookies; empty means a secret is generated
	// into the data directory on first start.
	SessionSecret string
	// SecretKey encrypts plugin credentials at rest; empty means a key file is
	// generated into the data directory on first start.
	SecretKey string
	// MaxWorkerMemoryMB caps the address space of each plugin worker process.
	MaxWorkerMemoryMB int
	// WorkerBin overrides the executable used to spawn plugin workers.
	// Empty means re-exec the current executable with `plugin-worker`.
	WorkerBin string
	// CookieSecure marks the session cookie Secure. Enable it when the host is
	// served over HTTPS, which is the normal case behind a reverse proxy.
	CookieSecure bool
}

// Defaults returns a Config populated with the documented defaults.
func Defaults() Config {
	return Config{
		HTTPAddr:          ":8080",
		DataDir:           "./data",
		LogLevel:          "info",
		LogFormat:         "text",
		MaxWorkerMemoryMB: 256,
	}
}

// Load reads configuration from the environment, falling back to Defaults.
func Load() (Config, error) {
	c := Defaults()
	c.HTTPAddr = env("BANGZI_HTTP_ADDR", c.HTTPAddr)
	c.DataDir = env("BANGZI_DATA_DIR", c.DataDir)
	c.LogLevel = strings.ToLower(env("BANGZI_LOG_LEVEL", c.LogLevel))
	c.LogFormat = strings.ToLower(env("BANGZI_LOG_FORMAT", c.LogFormat))
	c.SessionSecret = env("BANGZI_SESSION_SECRET", "")
	c.SecretKey = env("BANGZI_SECRET_KEY", "")
	c.WorkerBin = env("BANGZI_WORKER_BIN", "")
	c.CookieSecure = envBool("BANGZI_COOKIE_SECURE", false)

	if raw := env("BANGZI_WORKER_MEMORY_MB", ""); raw != "" {
		mb, err := strconv.Atoi(raw)
		if err != nil || mb <= 0 {
			return c, fmt.Errorf("BANGZI_WORKER_MEMORY_MB must be a positive integer, got %q", raw)
		}
		c.MaxWorkerMemoryMB = mb
	}

	abs, err := filepath.Abs(c.DataDir)
	if err != nil {
		return c, fmt.Errorf("resolve data dir: %w", err)
	}
	c.DataDir = abs
	return c, nil
}

// DBPath is the SQLite database file inside the data directory.
func (c Config) DBPath() string { return filepath.Join(c.DataDir, "bangzi.db") }

// SecretKeyPath is the generated master key file inside the data directory. It
// is deliberately outside the backup allowlist, so an archive never carries
// the key that decrypts the secrets it contains.
func (c Config) SecretKeyPath() string { return filepath.Join(c.DataDir, "secret.key") }

// PluginsDir is the directory holding one subdirectory per installed plugin.
func (c Config) PluginsDir() string { return filepath.Join(c.DataDir, "plugins") }

// ThemesDir is the directory holding one subdirectory per installed theme.
func (c Config) ThemesDir() string { return filepath.Join(c.DataDir, "themes") }

// StagingDir holds downloads and unpacked tarballs that are not yet installed.
func (c Config) StagingDir() string { return filepath.Join(c.DataDir, "staging") }

// EnsureDirs creates the data directory layout.
func (c Config) EnsureDirs() error {
	for _, dir := range []string{c.DataDir, c.PluginsDir(), c.ThemesDir(), c.StagingDir()} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return fmt.Errorf("create %s: %w", dir, err)
		}
	}
	return nil
}

func envBool(key string, fallback bool) bool {
	raw, ok := os.LookupEnv(key)
	if !ok || raw == "" {
		return fallback
	}
	switch strings.ToLower(raw) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
