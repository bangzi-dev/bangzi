// Command bangzi-probe runs a remote check node. It makes outbound
// connections to a Bangzi server only, so it can live on a machine that
// exposes no inbound port.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"

	"github.com/bangzi-dev/bangzi/internal/checker"
	"github.com/bangzi-dev/bangzi/internal/config"
	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/logx"
	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/plugin/manifest"
	"github.com/bangzi-dev/bangzi/internal/plugin/runtime"
	"github.com/bangzi-dev/bangzi/internal/plugin/worker"
	"github.com/bangzi-dev/bangzi/internal/probe"
	"github.com/bangzi-dev/bangzi/internal/store"
)

var (
	version = "dev"
	commit  = ""
	date    = ""
)

func main() {
	command, args := parseCommand(os.Args[1:])

	switch command {
	case "run":
		if err := run(args); err != nil {
			fmt.Fprintln(os.Stderr, "bangzi-probe:", err)
			os.Exit(1)
		}
	case "plugin-worker":
		if err := worker.Run(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "bangzi-probe plugin-worker:", err)
			os.Exit(1)
		}
	case "version":
		printVersion()
	default:
		usage()
		os.Exit(2)
	}
}

// parseCommand splits the optional subcommand from its arguments. The usage
// line shows `run` as optional (`bangzi-probe [run] --server ...`), so a
// first argument starting with a dash is a flag for the default run command,
// not a command name of its own.
func parseCommand(args []string) (string, []string) {
	if len(args) == 0 {
		return "run", nil
	}
	if strings.HasPrefix(args[0], "-") {
		return "run", args
	}
	return args[0], args[1:]
}

func usage() {
	fmt.Fprint(os.Stderr, `bangzi-probe - a remote check node for Bangzi

Usage:
  bangzi-probe [run] --server URL --token TOKEN [options]
  bangzi-probe plugin-worker
  bangzi-probe version

Options:
  --server URL      base URL of the Bangzi server (or $BANGZI_PROBE_SERVER)
  --token TOKEN     one-time registration token from the web UI
                    (or $BANGZI_PROBE_TOKEN)
  --name NAME       display name, used when the registration has none
  --location TEXT   location label shown next to results, e.g. "Shanghai"
  --data-dir DIR    local state directory (default ./probe-data, or
                    $BANGZI_PROBE_DATA_DIR when set)
  --log-level LEVEL debug, info, warn or error (default info)
  --max-concurrent-checks N
                    checks executing at once across all monitors (default 32)
`)
}

func printVersion() {
	fmt.Printf("bangzi-probe %s\n", version)
	if commit != "" {
		fmt.Printf("commit:  %s\n", commit)
	}
	if date != "" {
		fmt.Printf("built:   %s\n", date)
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.GoVersion != "" {
		fmt.Printf("go:      %s\n", info.GoVersion)
	}
}

func run(args []string) error {
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	server := flags.String("server", "", "base URL of the Bangzi server")
	token := flags.String("token", "", "one-time registration token")
	name := flags.String("name", "", "display name")
	location := flags.String("location", "", "location label")
	dataDir := flags.String("data-dir", "", "local state directory")
	logLevel := flags.String("log-level", "info", "log level")
	maxConcurrent := flags.Int("max-concurrent-checks", 0, "checks executing at once across all monitors (default 32)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	// Flags win, but a service manager (systemd EnvironmentFile, Compose
	// env_file) can supply the pair through the environment instead —
	// notably keeping the token out of the process argument list.
	serverURL := flagOrEnv(*server, "BANGZI_PROBE_SERVER")
	probeToken := flagOrEnv(*token, "BANGZI_PROBE_TOKEN")
	if serverURL == "" || probeToken == "" {
		usage()
		return fmt.Errorf("--server and --token are required (flags or BANGZI_PROBE_SERVER/BANGZI_PROBE_TOKEN)")
	}

	logger := logx.New(*logLevel, "text")
	slog.SetDefault(logger)

	absolute, err := filepath.Abs(resolveDataDir(*dataDir))
	if err != nil {
		return fmt.Errorf("resolve data directory: %w", err)
	}
	cfg := config.Defaults()
	cfg.DataDir = absolute
	// The probe honours the same process-level memory settings as the server.
	// ApplyMemoryEnv covers the heap soft limit and the worker idle timeout;
	// the per-worker heap budget keeps its own knob, which the server reads
	// in Load and the probe reads here since it builds from Defaults.
	cfg.MaxWorkerMemoryMB = envPositiveInt("BANGZI_WORKER_MEMORY_MB", cfg.MaxWorkerMemoryMB)
	if err := cfg.ApplyMemoryEnv(); err != nil {
		return err
	}
	cfg.SetMemoryLimit()
	if err := cfg.EnsureDirs(); err != nil {
		return err
	}
	// No WorkerBin here: the runtime prefers a sibling bangzi-worker next
	// to this executable and falls back to this binary's plugin-worker
	// subcommand, mirroring the server.

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// The probe keeps its own small database for plugin bookkeeping and the
	// plugin KV namespace; it holds no monitoring data.
	handle, err := db.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer handle.Close()
	st := store.New(handle)

	manager, err := runtime.NewManager(cfg, st, logger)
	if err != nil {
		return fmt.Errorf("start plugin runtime: %w", err)
	}
	defer manager.Close()

	agent, err := probe.NewAgent(probe.AgentOptions{
		ServerURL:           serverURL,
		Token:               probeToken,
		Name:                *name,
		Location:            *location,
		Version:             version,
		DataDir:             cfg.DataDir,
		Logger:              logger,
		Plugins:             manager,
		Registry:            checker.NewRegistry(),
		MaxConcurrentChecks: *maxConcurrent,
		OnConfigApplied:     func(ctx context.Context) error { return syncPlugins(ctx, cfg, st, logger) },
	})
	if err != nil {
		return err
	}

	logger.Info("probe starting", "server", serverURL, "dataDir", cfg.DataDir, "version", version)
	return agent.Run(ctx)
}

// flagOrEnv returns the flag value when set, else the named environment
// variable (possibly empty).
func flagOrEnv(flagValue, envName string) string {
	if flagValue != "" {
		return flagValue
	}
	return os.Getenv(envName)
}

// resolveDataDir picks the probe's state directory: an explicit --data-dir
// wins, then $BANGZI_PROBE_DATA_DIR, then ./probe-data. The probe image
// sets the variable to /data; without this the in-container default would
// be /probe-data under the image's read-only root, and the container would
// exit on its first mkdir.
func resolveDataDir(flagValue string) string {
	if flagValue != "" {
		return flagValue
	}
	if env := os.Getenv("BANGZI_PROBE_DATA_DIR"); env != "" {
		return env
	}
	return "./probe-data"
}

// envPositiveInt reads a strictly positive integer environment variable,
// falling back when it is unset or unusable. The probe is not the server:
// a typo here should keep the probe running at defaults, not refuse to start.
func envPositiveInt(name string, fallback int) int {
	value, err := strconv.Atoi(os.Getenv(name))
	if err != nil || value <= 0 {
		return fallback
	}
	return value
}

// syncPlugins records the plugins present on disk so the runtime can find
// them; the runtime resolves every plugin through the database.
func syncPlugins(ctx context.Context, cfg config.Config, st *store.Store, logger *slog.Logger) error {
	entries, err := os.ReadDir(cfg.PluginsDir())
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		man, err := manifest.Load(filepath.Join(cfg.PluginsDir(), entry.Name()))
		if err != nil {
			logger.Warn("skipping plugin with an unreadable manifest", "dir", entry.Name(), "error", err)
			continue
		}
		// An unchanged record needs no rewrite: refreshes arrive on every
		// assignment poll, and an unconditional upsert both writes the
		// database and would reset the plugin's failure accounting.
		if record, err := st.GetPlugin(ctx, man.ID); err == nil &&
			record.Version == man.Version && record.Kind == man.Kind &&
			record.Enabled && record.Source == model.SourceLocal {
			continue
		}
		if err := st.UpsertPlugin(ctx, model.Plugin{
			ID:      man.ID,
			Kind:    man.Kind,
			Version: man.Version,
			Source:  model.SourceLocal,
			Enabled: true,
		}); err != nil {
			return fmt.Errorf("record plugin %s: %w", man.ID, err)
		}
	}
	return nil
}
