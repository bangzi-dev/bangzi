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
	command := "run"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}

	switch command {
	case "run":
		if err := run(os.Args[2:]); err != nil {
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

func usage() {
	fmt.Fprint(os.Stderr, `bangzi-probe - a remote check node for Bangzi

Usage:
  bangzi-probe [run] --server URL --token TOKEN [options]
  bangzi-probe plugin-worker
  bangzi-probe version

Options:
  --server URL      base URL of the Bangzi server
  --token TOKEN     one-time registration token from the web UI
  --name NAME       display name, used when the registration has none
  --location TEXT   location label shown next to results, e.g. "Shanghai"
  --data-dir DIR    local state directory (default ./probe-data)
  --log-level LEVEL debug, info, warn or error (default info)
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
	dataDir := flags.String("data-dir", "./probe-data", "local state directory")
	logLevel := flags.String("log-level", "info", "log level")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *server == "" || *token == "" {
		usage()
		return fmt.Errorf("--server and --token are required")
	}

	logger := logx.New(*logLevel, "text")
	slog.SetDefault(logger)

	absolute, err := filepath.Abs(*dataDir)
	if err != nil {
		return fmt.Errorf("resolve data directory: %w", err)
	}
	cfg := config.Defaults()
	cfg.DataDir = absolute
	cfg.MaxWorkerMemoryMB = 256
	// The probe honours the same process-level memory settings as the server.
	if raw := os.Getenv("BANGZI_MEMORY_LIMIT_MB"); raw != "" {
		mb, err := config.ParseMemoryLimitMB(raw)
		if err != nil {
			return err
		}
		cfg.MemoryLimitMB = mb
	}
	if raw := os.Getenv("BANGZI_WORKER_IDLE_TIMEOUT"); raw != "" {
		d, err := config.ParseWorkerIdleTimeout(raw)
		if err != nil {
			return err
		}
		cfg.WorkerIdleTimeout = d
	}
	cfg.SetMemoryLimit()
	if err := cfg.EnsureDirs(); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve worker binary: %w", err)
	}
	cfg.WorkerBin = self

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
		ServerURL:       *server,
		Token:           *token,
		Name:            *name,
		Location:        *location,
		Version:         version,
		DataDir:         cfg.DataDir,
		Logger:          logger,
		Plugins:         manager,
		Registry:        checker.NewRegistry(),
		OnConfigApplied: func(ctx context.Context) error { return syncPlugins(ctx, cfg, st, logger) },
	})
	if err != nil {
		return err
	}

	logger.Info("probe starting", "server", *server, "dataDir", cfg.DataDir, "version", version)
	return agent.Run(ctx)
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
