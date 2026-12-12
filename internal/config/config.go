// Package config loads process-level configuration from the environment.
//
// Only values that must be known before the database is open live here;
// everything an operator can change at runtime belongs in the settings table.
package config

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// minDevPasswordLen mirrors the password rule the setup and change-password
// handlers apply, so a seeded development account can be changed in the UI.
const minDevPasswordLen = 8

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
	// MaxWorkerMemoryMB is the heap budget each plugin worker enforces on
	// itself. It is soft: the worker interrupts a plugin that overshoots it, but
	// nothing stops a process from holding more. The container's own memory limit
	// is the hard ceiling.
	MaxWorkerMemoryMB int
	// WorkerIdleTTL is how long a spawned plugin worker may sit unused before
	// the host reaps it; the next call respawns it. Zero selects the runtime
	// default, a negative value disables reaping.
	WorkerIdleTTL time.Duration
	// WorkerBin overrides the executable used to spawn plugin workers.
	// Empty means re-exec the current executable with `plugin-worker`.
	WorkerBin string
	// CookieSecure marks the session cookie Secure. Enable it when the host is
	// served over HTTPS, which is the normal case behind a reverse proxy.
	CookieSecure bool
	// DevPassword seeds or resets this password for the development account so a
	// developer does not have to remember one per worktree. Empty leaves the
	// stored passwords alone.
	DevPassword string
	// DevUser is the account DevPassword and DevAutologin refer to.
	DevUser string
	// DevAutologin answers requests that carry no session as the development
	// account, so the browser opens straight into the dashboard.
	DevAutologin bool
}

// Defaults returns a Config populated with the documented defaults.
func Defaults() Config {
	return Config{
		HTTPAddr:          ":8080",
		DataDir:           "./data",
		LogLevel:          "info",
		LogFormat:         "text",
		MaxWorkerMemoryMB: 256,
		DevUser:           "admin",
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
	c.DevPassword = env("BANGZI_DEV_PASSWORD", "")
	c.DevUser = env("BANGZI_DEV_USER", c.DevUser)
	c.DevAutologin = envBool("BANGZI_DEV_AUTOLOGIN", false)
	if err := c.validateDevAuth(); err != nil {
		return c, err
	}

	if raw := env("BANGZI_WORKER_MEMORY_MB", ""); raw != "" {
		mb, err := strconv.Atoi(raw)
		if err != nil || mb <= 0 {
			return c, fmt.Errorf("BANGZI_WORKER_MEMORY_MB must be a positive integer, got %q", raw)
		}
		c.MaxWorkerMemoryMB = mb
	}

	if raw := env("BANGZI_WORKER_IDLE_TTL_SECONDS", ""); raw != "" {
		seconds, err := strconv.Atoi(raw)
		if err != nil {
			return c, fmt.Errorf("BANGZI_WORKER_IDLE_TTL_SECONDS must be an integer, got %q", raw)
		}
		c.WorkerIdleTTL = time.Duration(seconds) * time.Second
	}

	abs, err := filepath.Abs(c.DataDir)
	if err != nil {
		return c, fmt.Errorf("resolve data dir: %w", err)
	}
	c.DataDir = abs
	return c, nil
}

// DevAuthEnabled reports whether either development login convenience is on.
func (c Config) DevAuthEnabled() bool {
	return c.DevPassword != "" || c.DevAutologin
}

// LoopbackListener reports whether the listen address can only be reached from
// this machine. A bare ":8080" or "0.0.0.0:8080" binds every interface, so it
// is not loopback.
func (c Config) LoopbackListener() bool {
	host, _, err := net.SplitHostPort(c.HTTPAddr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	if host == "" {
		return false // a bare ":8080" binds every interface
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// DevAuthListenerOK reports whether the listen address stays on this machine
// or on a private (LAN) network: loopback, or a specific RFC1918/ULA address
// like 192.168.1.10. A wildcard bind ("" or 0.0.0.0) does not qualify — it
// binds every interface the host has, including any public one.
func (c Config) DevAuthListenerOK() bool {
	if c.LoopbackListener() {
		return true
	}
	host, _, err := net.SplitHostPort(c.HTTPAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsPrivate()
}

// validateDevAuth keeps the development login conveniences off a listener
// reachable from beyond the local network. The password is the weaker of the
// two: it hands whoever can connect a working administrator account.
func (c Config) validateDevAuth() error {
	if !c.DevAuthEnabled() {
		return nil
	}
	if !c.DevAuthListenerOK() {
		return fmt.Errorf(
			"BANGZI_DEV_PASSWORD and BANGZI_DEV_AUTOLOGIN need a loopback or private-LAN BANGZI_HTTP_ADDR, got %q; "+
				"use 127.0.0.1:<port> or this machine's LAN address (e.g. 192.168.1.10:<port>) so the development login cannot be reached from outside the local network",
			c.HTTPAddr,
		)
	}
	if len(c.DevPassword) > 0 && len(c.DevPassword) < minDevPasswordLen {
		return fmt.Errorf("BANGZI_DEV_PASSWORD must be at least %d characters", minDevPasswordLen)
	}
	if c.DevUser == "" {
		return fmt.Errorf("BANGZI_DEV_USER must not be empty")
	}
	return nil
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
