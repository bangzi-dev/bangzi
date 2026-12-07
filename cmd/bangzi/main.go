// Command bangzi runs the Bangzi monitoring host: the web UI, the REST API,
// the scheduler, the notification dispatcher and the plugin worker.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/alexedwards/scs/v2"

	"github.com/bangzi-dev/bangzi/internal/checker"
	"github.com/bangzi-dev/bangzi/internal/config"
	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/logx"
	"github.com/bangzi-dev/bangzi/internal/notify"
	"github.com/bangzi-dev/bangzi/internal/scheduler"
	"github.com/bangzi-dev/bangzi/internal/server"
	"github.com/bangzi-dev/bangzi/internal/server/webui"
	"github.com/bangzi-dev/bangzi/internal/sessionstore"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// Build metadata, overridable at link time by GoReleaser.
var (
	version = "dev"
	commit  = ""
	date    = ""
)

func main() {
	command := "serve"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}

	switch command {
	case "serve":
		if err := serve(); err != nil {
			fmt.Fprintln(os.Stderr, "bangzi:", err)
			os.Exit(1)
		}
	case "plugin-worker":
		if err := runPluginWorker(); err != nil {
			fmt.Fprintln(os.Stderr, "bangzi plugin-worker:", err)
			os.Exit(1)
		}
	case "healthcheck":
		os.Exit(healthcheck())
	case "version":
		printVersion()
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `bangzi - the night watchman's clapper, for your servers

Usage:
  bangzi                run the server (same as `+"`bangzi serve`"+`)
  bangzi serve          run the server
  bangzi plugin-worker  run a plugin worker subprocess (started by the host)
  bangzi healthcheck    probe the local server, for container health checks
  bangzi version        print build information
`)
}

func printVersion() {
	fmt.Printf("bangzi %s\n", version)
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

func serve() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := cfg.EnsureDirs(); err != nil {
		return err
	}

	logger := logx.New(cfg.LogLevel, cfg.LogFormat)
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	handle, err := db.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer handle.Close()

	st := store.New(handle)

	sessions := scs.New()
	sessions.Store = sessionstore.New(handle, 5*time.Minute)
	sessions.Lifetime = 7 * 24 * time.Hour
	sessions.IdleTimeout = 7 * 24 * time.Hour
	sessions.Cookie.Name = "bangzi_session"
	sessions.Cookie.HttpOnly = true
	sessions.Cookie.SameSite = http.SameSiteLaxMode
	sessions.Cookie.Secure = cfg.CookieSecure
	sessions.Cookie.Persist = true

	registry := checker.NewRegistry()
	dispatcher := notify.New(st, nil, logger, notify.Defaults())
	sched := scheduler.New(st, registry, dispatcher, nil, scheduler.Options{Logger: logger})

	deps := server.Dependencies{
		Config:     cfg,
		Store:      st,
		Sessions:   sessions,
		Scheduler:  sched,
		Dispatcher: dispatcher,
		Logger:     logger,
	}
	if ui, err := webui.Handler(); err == nil {
		deps.WebUI = ui
	} else {
		logger.Warn("web ui is unavailable", "error", err)
	}

	dispatcher.Start(ctx)
	defer dispatcher.Stop()

	if err := sched.Start(ctx); err != nil {
		return err
	}
	defer sched.Stop()

	go sessionstore.New(handle, 5*time.Minute).StartJanitor(ctx)

	httpServer := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           server.New(deps).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	listener, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.HTTPAddr, err)
	}
	logger.Info("bangzi is listening", "addr", cfg.HTTPAddr, "dataDir", cfg.DataDir, "version", version)

	errc := make(chan error, 1)
	go func() {
		if err := httpServer.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errc <- err
			return
		}
		errc <- nil
	}()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		logger.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown: %w", err)
		}
		return nil
	}
}

// healthcheck probes the local server so a distroless container, which has no
// curl or wget, can still declare itself healthy.
func healthcheck() int {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	addr := cfg.HTTPAddr
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get("http://" + addr + "/healthz")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintf(os.Stderr, "unhealthy: status %d\n", resp.StatusCode)
		return 1
	}
	return 0
}
