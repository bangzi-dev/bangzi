// Command bangzi runs the Bangzi monitoring host: the web UI, the REST API,
// the scheduler, the notification dispatcher and the plugin worker.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/alexedwards/scs/v2"
	_ "modernc.org/sqlite"

	"github.com/bangzi-dev/bangzi/internal/app"
	"github.com/bangzi-dev/bangzi/internal/auth"
	"github.com/bangzi-dev/bangzi/internal/backup"
	"github.com/bangzi-dev/bangzi/internal/checker"
	"github.com/bangzi-dev/bangzi/internal/config"
	"github.com/bangzi-dev/bangzi/internal/db"
	"github.com/bangzi-dev/bangzi/internal/logx"
	"github.com/bangzi-dev/bangzi/internal/notify"
	"github.com/bangzi-dev/bangzi/internal/plugin/runtime"
	"github.com/bangzi-dev/bangzi/internal/probe"
	"github.com/bangzi-dev/bangzi/internal/retention"
	"github.com/bangzi-dev/bangzi/internal/scheduler"
	"github.com/bangzi-dev/bangzi/internal/secrets"
	"github.com/bangzi-dev/bangzi/internal/server"
	"github.com/bangzi-dev/bangzi/internal/server/webui"
	"github.com/bangzi-dev/bangzi/internal/sessionstore"
	"github.com/bangzi-dev/bangzi/internal/statuspage"
	"github.com/bangzi-dev/bangzi/internal/store"
	"github.com/bangzi-dev/bangzi/internal/update"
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

// host owns the runtime so that a restore can tear it down cleanly.
type host struct {
	cfg        config.Config
	logger     *slog.Logger
	ctx        context.Context
	cancel     context.CancelFunc
	db         *sql.DB
	store      *store.Store
	sessions   *scs.SessionManager
	dispatcher *notify.Dispatcher
	scheduler  *scheduler.Scheduler
	plugins    *runtime.Manager
	httpServer *http.Server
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

	// Cap the heap the runtime retains between cycles. Without a soft limit
	// the retained high-water mark is set by startup transients (migrations,
	// first checks) rather than by the steady working set, which at idle is
	// only a few MiB of live heap.
	cfg.SetMemoryLimit()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	h, err := newHost(ctx, cfg, logger)
	if err != nil {
		return err
	}
	defer h.close()

	listener, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.HTTPAddr, err)
	}
	logger.Info("bangzi is listening", "addr", cfg.HTTPAddr, "dataDir", cfg.DataDir, "version", version)

	errc := make(chan error, 1)
	go func() {
		err := h.httpServer.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			errc <- nil
			return
		}
		errc <- err
	}()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		logger.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := h.httpServer.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown: %w", err)
		}
		return nil
	}
}

func newHost(parent context.Context, cfg config.Config, logger *slog.Logger) (*host, error) {
	ctx, cancel := context.WithCancel(parent)

	handle, err := db.Open(ctx, cfg.DBPath())
	if err != nil {
		cancel()
		return nil, err
	}
	st := store.New(handle)

	if err := statuspage.EnsureDefaultPage(ctx, st); err != nil {
		logger.Error("seed the default status page", "error", err)
	}

	sessions := scs.New()
	sessions.Store = sessionstore.New(handle, 5*time.Minute)
	sessions.Lifetime = 7 * 24 * time.Hour
	sessions.IdleTimeout = 7 * 24 * time.Hour
	sessions.Cookie.Name = "bangzi_session"
	sessions.Cookie.HttpOnly = true
	sessions.Cookie.SameSite = http.SameSiteLaxMode
	sessions.Cookie.Secure = cfg.CookieSecure
	sessions.Cookie.Persist = true

	// The worker binary is this executable unless the operator overrides it,
	// which is what lets a plugin crash stay inside a child process.
	if cfg.WorkerBin == "" {
		self, err := os.Executable()
		if err != nil {
			cancel()
			handle.Close()
			return nil, fmt.Errorf("resolve worker binary: %w", err)
		}
		cfg.WorkerBin = self
	}

	manager, err := runtime.NewManager(cfg, st, logger)
	if err != nil {
		cancel()
		handle.Close()
		return nil, fmt.Errorf("start plugin runtime: %w", err)
	}

	pluginService := app.NewPluginService(cfg, st, manager, logger)
	if err := pluginService.Sync(ctx); err != nil {
		logger.Error("sync installed plugins", "error", err)
	}

	secretKey, err := secrets.LoadKey(cfg)
	if err != nil {
		cancel()
		handle.Close()
		return nil, fmt.Errorf("load secret key: %w", err)
	}
	cipher, err := secrets.NewCipher(secretKey)
	if err != nil {
		cancel()
		handle.Close()
		return nil, fmt.Errorf("secret cipher: %w", err)
	}
	secretResolver := secrets.NewResolver(st, cipher)
	if err := secrets.Migrate(ctx, st, pluginSchemas{pluginService}, cipher, logger); err != nil {
		logger.Error("migrate plugin secrets", "error", err)
	}

	notifyOptions := notify.Defaults()
	notifyOptions.Secrets = secretResolver
	dispatcher := notify.New(st, manager, logger, notifyOptions)
	sched := scheduler.New(st, checker.NewRegistry(), dispatcher, manager, scheduler.Options{
		Logger:      logger,
		Labeller:    probeLabeller(st),
		Secrets:     secretResolver,
		Maintenance: st,
	})

	probeAgent := probe.NewServer(cfg, st, sched, secretResolver, version, logger)

	h := &host{
		cfg:        cfg,
		logger:     logger,
		ctx:        ctx,
		cancel:     cancel,
		db:         handle,
		store:      st,
		sessions:   sessions,
		dispatcher: dispatcher,
		scheduler:  sched,
		plugins:    manager,
	}

	devAutoLogin, err := devLogin(ctx, st, cfg, logger)
	if err != nil {
		cancel()
		handle.Close()
		return nil, err
	}

	deps := server.Dependencies{
		Config:        cfg,
		Store:         st,
		Sessions:      sessions,
		Scheduler:     sched,
		Dispatcher:    dispatcher,
		Plugins:       pluginService,
		Market:        pluginService,
		Probes:        app.NewProbeService(st),
		Cipher:        cipher,
		ProbeAgent:    probeAgent.Handler(),
		ConfigChanged: probeAgent.NotifyConfigChanged,
		Logger:        logger,
		Version:       version,
		Commit:        commit,
		Date:          date,
		// The checker is always installed; whether it is ever asked is the
		// operator's switch in settings, which /api/v1/version reads.
		Updates:      update.New(nil),
		ApplyRestore: h.applyRestore,
		StatusPage: statuspage.New(st, cfg.ThemesDir(), statuspage.Options{
			Logger: logger,
			// An administrator previewing a page in the editor is already signed
			// in, so they reach unpublished pages and skip the page password.
			IsAdmin: func(ctx context.Context) bool {
				return sessions.GetInt64(ctx, server.SessionUserIDKey) != 0 || devAutoLogin != 0
			},
		}).Handler(),
		DevAutoLogin: devAutoLogin,
	}
	if ui, err := webui.Handler(); err == nil {
		deps.WebUI = ui
	} else {
		logger.Warn("web ui is unavailable", "error", err)
	}

	dispatcher.Start(ctx)
	if err := sched.Start(ctx); err != nil {
		h.close()
		return nil, err
	}
	go sessionstore.New(handle, 5*time.Minute).StartJanitor(ctx)
	go retention.New(st, logger).Start(ctx)

	h.httpServer = &http.Server{
		Handler:           server.New(deps).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		// Generous enough for a large backup download, still bounded.
		WriteTimeout: 5 * time.Minute,
		IdleTimeout:  120 * time.Second,
	}
	return h, nil
}

// devFallbackPassword seeds the development account when autologin needs one but
// no password was supplied. It is printed at start-up, and a developer who cares
// sets BANGZI_DEV_PASSWORD instead.
const devFallbackPassword = "bangzi-dev"

// devLogin prepares the development account behind BANGZI_DEV_PASSWORD and
// BANGZI_DEV_AUTOLOGIN, both of which config only accepts on a loopback or
// private-LAN listener. It returns the id to answer anonymous requests as, or 0.
func devLogin(ctx context.Context, st *store.Store, cfg config.Config, logger *slog.Logger) (int64, error) {
	if !cfg.DevAuthEnabled() {
		return 0, nil
	}

	user, err := st.GetUserByUsername(ctx, cfg.DevUser)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return 0, fmt.Errorf("load development account: %w", err)
	}
	found := err == nil

	// An existing account keeps its password unless a dev password was given; a
	// missing one is created, because autologin has to answer as somebody.
	password := cfg.DevPassword
	generated := false
	if password == "" && !found {
		password = devFallbackPassword
		generated = true
	}
	if password != "" {
		hash, err := auth.HashPassword(password)
		if err != nil {
			return 0, fmt.Errorf("hash development password: %w", err)
		}
		if found {
			if err := st.UpdateUserPassword(ctx, user.ID, hash); err != nil {
				return 0, fmt.Errorf("set development password: %w", err)
			}
		} else if user.ID, err = st.CreateUser(ctx, cfg.DevUser, hash); err != nil {
			return 0, fmt.Errorf("create development account: %w", err)
		}
	}

	// Loud on purpose: these flags put an administrator behind whatever port is
	// listening, and autologin takes the password out of the picture entirely.
	if cfg.DevAutologin {
		logger.Warn("development autologin is on: requests reach the API as this administrator without a password, and signing out has no effect",
			"username", cfg.DevUser, "addr", cfg.HTTPAddr)
	} else {
		logger.Warn("development password is set", "username", cfg.DevUser, "addr", cfg.HTTPAddr)
	}
	if generated {
		// Picked here, so nobody knows it yet and it has to be printed.
		logger.Warn("created the development account with this password",
			"username", cfg.DevUser, "password", password)
	}
	if cfg.DevAutologin {
		return user.ID, nil
	}
	return 0, nil
}

// probeLabeller turns a probe id into the location shown next to a result.
func probeLabeller(st *store.Store) scheduler.ProbeLabeller {
	return func(ctx context.Context, probeID string) string {
		record, err := st.GetProbe(ctx, probeID)
		if err != nil {
			return probeID
		}
		if record.Location == "" {
			return record.Name
		}
		if record.Name == "" {
			return record.Location
		}
		return record.Location + " · " + record.Name
	}
}

func (h *host) close() {
	h.cancel()
	if h.plugins != nil {
		h.plugins.Close()
	}
	if h.scheduler != nil {
		h.scheduler.Stop()
	}
	if h.dispatcher != nil {
		h.dispatcher.Stop()
	}
	if h.db != nil {
		h.db.Close()
	}
}

// applyRestore validates an archive and schedules the swap. The data directory
// is replaced only after the response has been written, and the previous
// directory is kept so a bad archive is never destructive.
func (h *host) applyRestore(ctx context.Context, archive io.Reader) error {
	staged := h.cfg.DataDir + ".restore"
	if err := os.RemoveAll(staged); err != nil {
		return fmt.Errorf("clear restore staging: %w", err)
	}
	if err := backup.Restore(staged, archive); err != nil {
		os.RemoveAll(staged)
		return err
	}
	if err := verifyDatabase(filepath.Join(staged, "bangzi.db")); err != nil {
		os.RemoveAll(staged)
		return err
	}

	go h.swapAndRestart(staged)
	return nil
}

func (h *host) swapAndRestart(staged string) {
	// Give the HTTP response time to reach the client before the process goes
	// away; a restore always invalidates the current session.
	time.Sleep(time.Second)

	h.logger.Info("applying restore", "staged", staged)
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = h.httpServer.Shutdown(shutdownCtx)
	h.close()

	replaced := h.cfg.DataDir + ".replaced-" + time.Now().UTC().Format("20060102-150405")
	if err := os.Rename(h.cfg.DataDir, replaced); err != nil {
		h.logger.Error("move current data directory aside", "error", err)
		os.Exit(1)
	}
	if err := os.Rename(staged, h.cfg.DataDir); err != nil {
		h.logger.Error("move restored data directory into place", "error", err)
		if err := os.Rename(replaced, h.cfg.DataDir); err != nil {
			h.logger.Error("could not put the original data directory back", "error", err)
		}
		os.Exit(1)
	}
	h.logger.Info("restore applied, exiting so the supervisor restarts the server", "previous", replaced)
	os.Exit(0)
}

func verifyDatabase(path string) error {
	handle, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	if err != nil {
		return fmt.Errorf("open restored database: %w", err)
	}
	defer handle.Close()

	var result string
	if err := handle.QueryRow(`PRAGMA integrity_check`).Scan(&result); err != nil {
		return fmt.Errorf("verify restored database: %w", err)
	}
	if result != "ok" {
		return fmt.Errorf("restored database failed its integrity check: %s", result)
	}
	return nil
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

// pluginSchemas adapts the plugin service to the schema lookup the secret
// migration needs, without the secrets package depending on the server types.
type pluginSchemas struct{ service *app.PluginService }

func (p pluginSchemas) ConfigSchema(ctx context.Context, pluginID string) (json.RawMessage, error) {
	detail, err := p.service.Get(ctx, pluginID)
	if err != nil {
		return nil, err
	}
	return detail.ConfigSchema, nil
}
