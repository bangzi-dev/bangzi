package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/config"
	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/store"
)

func TestParseCommand(t *testing.T) {
	cases := []struct {
		name string
		args []string
		cmd  string
		rest []string
	}{
		{name: "no arguments", args: nil, cmd: "run", rest: nil},
		{name: "explicit run", args: []string{"run", "--server", "http://x"}, cmd: "run", rest: []string{"--server", "http://x"}},
		{name: "flags without run (the documented form)", args: []string{"--server", "http://x", "--token", "t"}, cmd: "run", rest: []string{"--server", "http://x", "--token", "t"}},
		{name: "version", args: []string{"version"}, cmd: "version", rest: nil},
		{name: "plugin-worker", args: []string{"plugin-worker"}, cmd: "plugin-worker", rest: nil},
		{name: "unknown bare word stays a command", args: []string{"bogus"}, cmd: "bogus", rest: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd, rest := parseCommand(tc.args)
			if cmd != tc.cmd || !slices.Equal(rest, tc.rest) {
				t.Fatalf("parseCommand(%v) = (%q, %v), want (%q, %v)", tc.args, cmd, rest, tc.cmd, tc.rest)
			}
		})
	}
}

func TestEnvInts(t *testing.T) {
	t.Run("positive accepts", func(t *testing.T) {
		t.Setenv("BANGZI_WORKER_MEMORY_MB", "64")
		if got := envPositiveInt("BANGZI_WORKER_MEMORY_MB", 256); got != 64 {
			t.Fatalf("got %d, want 64", got)
		}
	})
	t.Run("positive rejects zero negative garbage unset", func(t *testing.T) {
		for _, value := range []string{"0", "-3", "lots", ""} {
			t.Setenv("BANGZI_WORKER_MEMORY_MB", value)
			if got := envPositiveInt("BANGZI_WORKER_MEMORY_MB", 256); got != 256 {
				t.Fatalf("value %q: got %d, want fallback 256", value, got)
			}
		}
	})
}

// syncPlugins runs on every applied assignment. Re-recording an unchanged
// plugin must be a no-op: the unconditional upsert it replaced wrote the
// database on every refresh and reset the plugin's failure accounting to
// zero, disguising a plugin that keeps failing.
func TestSyncPluginsPreservesFailureAccounting(t *testing.T) {
	ctx := context.Background()
	cfg := config.Defaults()
	cfg.DataDir = t.TempDir()
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	handle, err := db.Open(ctx, cfg.DBPath())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { handle.Close() })
	st := store.New(handle)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	dir := filepath.Join(cfg.PluginsDir(), "demo")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("mkdir plugin dir: %v", err)
	}
	manifest := `{"id":"demo","name":"Demo","version":"1.0.0","hostApiVersion":"^1.0.0","kind":"check","entry":"index.js","permissions":{"network":[]}}`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	if err := syncPlugins(ctx, cfg, st, logger); err != nil {
		t.Fatalf("first syncPlugins: %v", err)
	}
	record, err := st.GetPlugin(ctx, "demo")
	if err != nil {
		t.Fatalf("GetPlugin after first sync: %v", err)
	}
	if !record.Enabled || record.Version != "1.0.0" {
		t.Fatalf("record after first sync = %+v, want enabled v1.0.0", record)
	}

	if err := st.SetPluginStatus(ctx, "demo", true, 3, "boom"); err != nil {
		t.Fatalf("SetPluginStatus: %v", err)
	}
	if err := syncPlugins(ctx, cfg, st, logger); err != nil {
		t.Fatalf("second syncPlugins: %v", err)
	}
	record, err = st.GetPlugin(ctx, "demo")
	if err != nil {
		t.Fatalf("GetPlugin after second sync: %v", err)
	}
	if record.FailureCount != 3 || record.LastError != "boom" {
		t.Fatalf("unchanged plugin was re-recorded: failureCount=%d lastError=%q, want 3/\"boom\"", record.FailureCount, record.LastError)
	}

	// A record that diverges (here: disabled) is still rewritten by the sync.
	if err := st.SetPluginStatus(ctx, "demo", false, 3, "boom"); err != nil {
		t.Fatalf("SetPluginStatus disable: %v", err)
	}
	if err := syncPlugins(ctx, cfg, st, logger); err != nil {
		t.Fatalf("third syncPlugins: %v", err)
	}
	record, err = st.GetPlugin(ctx, "demo")
	if err != nil {
		t.Fatalf("GetPlugin after third sync: %v", err)
	}
	if !record.Enabled {
		t.Fatalf("disabled record was not re-enabled by sync: %+v", record)
	}
}

// The probe image sets BANGZI_PROBE_DATA_DIR=/data; the binary must honour
// it or the container default lands in /probe-data under a read-only root.
// An explicit --data-dir always wins over the environment.
func TestResolveDataDir(t *testing.T) {
	t.Run("flag wins over env", func(t *testing.T) {
		t.Setenv("BANGZI_PROBE_DATA_DIR", "/data")
		if got := resolveDataDir("/var/lib/probe"); got != "/var/lib/probe" {
			t.Fatalf("got %q, want the flag value", got)
		}
	})
	t.Run("env used when flag unset", func(t *testing.T) {
		t.Setenv("BANGZI_PROBE_DATA_DIR", "/data")
		if got := resolveDataDir(""); got != "/data" {
			t.Fatalf("got %q, want /data from the environment", got)
		}
	})
	t.Run("default without either", func(t *testing.T) {
		t.Setenv("BANGZI_PROBE_DATA_DIR", "")
		if got := resolveDataDir(""); got != "./probe-data" {
			t.Fatalf("got %q, want ./probe-data", got)
		}
	})
}

// Server/token resolution for env-driven deployments (Compose env_file,
// systemd EnvironmentFile): flag wins, environment is the fallback, and
// neither set stays empty so run() can refuse with its usage error.
func TestFlagOrEnv(t *testing.T) {
	t.Run("flag wins over env", func(t *testing.T) {
		t.Setenv("BANGZI_PROBE_TOKEN", "from-env")
		if got := flagOrEnv("from-flag", "BANGZI_PROBE_TOKEN"); got != "from-flag" {
			t.Fatalf("got %q, want the flag value", got)
		}
	})
	t.Run("env used when flag unset", func(t *testing.T) {
		t.Setenv("BANGZI_PROBE_SERVER", "https://env.example.com")
		if got := flagOrEnv("", "BANGZI_PROBE_SERVER"); got != "https://env.example.com" {
			t.Fatalf("got %q, want the env value", got)
		}
	})
	t.Run("empty when neither set", func(t *testing.T) {
		t.Setenv("BANGZI_PROBE_TOKEN", "")
		if got := flagOrEnv("", "BANGZI_PROBE_TOKEN"); got != "" {
			t.Fatalf("got %q, want empty", got)
		}
	})
}
