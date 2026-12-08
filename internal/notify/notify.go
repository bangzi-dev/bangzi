// Package notify delivers monitor events to notification channels.
//
// Throttling and coalescing live here rather than in plugins: a plugin is a
// single delivery attempt, while rate limits and storm suppression are a host
// concern shared by every channel.
package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/bangzi-dev/bangzi/internal/model"
	"github.com/bangzi-dev/bangzi/internal/store"
)

// PluginSender delivers an event through a notifier plugin. The plugin runtime
// implements it; keeping it an interface lets the notifier layer be tested
// without a worker subprocess.
type PluginSender interface {
	Notify(ctx context.Context, pluginID string, event model.Event, cfg json.RawMessage) error
	Test(ctx context.Context, pluginID string, cfg json.RawMessage) (string, error)
}

// SecretResolver merges a channel's stored secrets back into its
// configuration document before a plugin runs.
type SecretResolver interface {
	Channel(ctx context.Context, ch model.NotificationChannel) (json.RawMessage, error)
}

// Dispatcher fans an event out to the channels a monitor subscribes to.
type Dispatcher struct {
	store    *store.Store
	plugins  PluginSender
	secrets  SecretResolver
	client   *http.Client
	logger   *slog.Logger
	limiter  *Limiter
	queue    chan job
	workers  int
	waitDone sync.WaitGroup

	// digestInterval is how often pending throttled events are reconsidered.
	digestInterval time.Duration
	stopOnce       sync.Once
	stop           chan struct{}
}

type job struct {
	channel model.NotificationChannel
	event   model.Event
	// pending marks a job that was throttled earlier and is being retried.
	pending bool
}

// Options configures a Dispatcher.
type Options struct {
	// RatePerChannel is the maximum number of deliveries per channel per
	// RateWindow. DingTalk group robots enforce 20 messages per minute.
	RatePerChannel int
	RateWindow     time.Duration
	// DigestInterval is how often throttled events are reconsidered.
	DigestInterval time.Duration
	// Workers is the number of concurrent delivery goroutines.
	Workers int
	// HTTPClient overrides the client used for webhook deliveries.
	HTTPClient *http.Client
	// Secrets is optional; without it a notifier plugin receives the stored
	// configuration without its secrets.
	Secrets SecretResolver
}

// Defaults returns the documented default options.
func Defaults() Options {
	return Options{
		RatePerChannel: 20,
		RateWindow:     time.Minute,
		DigestInterval: 15 * time.Second,
		Workers:        4,
	}
}

// New builds a Dispatcher. plugins may be nil when no plugin runtime is wired
// in; plugin channels then fail with a clear error instead of panicking.
func New(st *store.Store, plugins PluginSender, logger *slog.Logger, opts Options) *Dispatcher {
	def := Defaults()
	if opts.RatePerChannel <= 0 {
		opts.RatePerChannel = def.RatePerChannel
	}
	if opts.RateWindow <= 0 {
		opts.RateWindow = def.RateWindow
	}
	if opts.DigestInterval <= 0 {
		opts.DigestInterval = def.DigestInterval
	}
	if opts.Workers <= 0 {
		opts.Workers = def.Workers
	}
	if opts.HTTPClient == nil {
		opts.HTTPClient = &http.Client{Timeout: 15 * time.Second}
	}

	d := &Dispatcher{
		store:          st,
		plugins:        plugins,
		secrets:        opts.Secrets,
		client:         opts.HTTPClient,
		logger:         logger,
		limiter:        NewLimiter(opts.RatePerChannel, opts.RateWindow),
		queue:          make(chan job, 1024),
		workers:        opts.Workers,
		digestInterval: opts.DigestInterval,
		stop:           make(chan struct{}),
	}
	return d
}

// Start launches the delivery workers and the throttled-event flusher.
func (d *Dispatcher) Start(ctx context.Context) {
	for i := 0; i < d.workers; i++ {
		d.waitDone.Add(1)
		go d.workLoop(ctx)
	}
	d.waitDone.Add(1)
	go d.flushLoop(ctx)
}

// Stop drains in-flight deliveries and stops the flusher.
func (d *Dispatcher) Stop() {
	d.stopOnce.Do(func() { close(d.stop) })
	d.waitDone.Wait()
}

// Dispatch queues an event for every enabled channel in channelIDs. It never
// blocks the caller: a full queue drops the event with a log line, because a
// notification backlog must not stall the scheduler.
func (d *Dispatcher) Dispatch(ctx context.Context, channelIDs []int64, event model.Event) {
	if len(channelIDs) == 0 {
		return
	}
	channels, err := d.store.ListChannels(ctx)
	if err != nil {
		d.logger.Error("load channels for dispatch", "error", err)
		return
	}
	wanted := make(map[int64]struct{}, len(channelIDs))
	for _, id := range channelIDs {
		wanted[id] = struct{}{}
	}
	for _, ch := range channels {
		if _, ok := wanted[ch.ID]; !ok || !ch.Enabled {
			continue
		}
		d.enqueue(job{channel: ch, event: event})
	}
}

// SendTest delivers a test event through one channel and reports the outcome
// synchronously, bypassing throttling.
func (d *Dispatcher) SendTest(ctx context.Context, channelID int64) (string, error) {
	ch, err := d.store.GetChannel(ctx, channelID)
	if err != nil {
		return "", err
	}
	event := model.Event{
		Type:       model.EventTest,
		Monitor:    model.EventMonitor{Name: "Bangzi", URL: "https://example.com", Kind: model.KindHTTP},
		Check:      model.EventCheck{Status: "test"},
		OccurredAt: time.Now().UTC(),
	}
	return d.deliver(ctx, ch, event)
}

// TestOutcome is the result of delivering a test event to one channel.
type TestOutcome struct {
	ChannelID int64  `json:"channelId"`
	Name      string `json:"name"`
	OK        bool   `json:"ok"`
	Message   string `json:"message,omitempty"`
}

// SendTestEvent delivers event to every enabled channel in channelIDs and
// reports one outcome per channel. Like SendTest it is synchronous and skips
// throttling, so the caller learns whether the alert really went out.
func (d *Dispatcher) SendTestEvent(ctx context.Context, channelIDs []int64, event model.Event) ([]TestOutcome, error) {
	if len(channelIDs) == 0 {
		return nil, nil
	}
	channels, err := d.store.ListChannels(ctx)
	if err != nil {
		return nil, err
	}
	wanted := make(map[int64]struct{}, len(channelIDs))
	for _, id := range channelIDs {
		wanted[id] = struct{}{}
	}
	outcomes := make([]TestOutcome, 0, len(channelIDs))
	for _, ch := range channels {
		if _, ok := wanted[ch.ID]; !ok || !ch.Enabled {
			continue
		}
		message, err := d.deliver(ctx, ch, event)
		if err != nil {
			message = err.Error()
		}
		outcomes = append(outcomes, TestOutcome{ChannelID: ch.ID, Name: ch.Name, OK: err == nil, Message: message})
	}
	return outcomes, nil
}

func (d *Dispatcher) enqueue(j job) {
	select {
	case d.queue <- j:
	default:
		d.logger.Warn("notification queue full, dropping event",
			"channel", j.channel.ID, "monitor", j.event.Monitor.ID)
	}
}

func (d *Dispatcher) workLoop(ctx context.Context) {
	defer d.waitDone.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case <-d.stop:
			return
		case j := <-d.queue:
			d.handle(ctx, j)
		}
	}
}

func (d *Dispatcher) flushLoop(ctx context.Context) {
	defer d.waitDone.Done()
	ticker := time.NewTicker(d.digestInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-d.stop:
			return
		case <-ticker.C:
			d.retryPending(ctx)
		}
	}
}

func (d *Dispatcher) handle(ctx context.Context, j job) {
	if !d.limiter.Allow(j.channel.ID, time.Now()) {
		d.limiter.Defer(j.channel.ID, j)
		d.logger.Debug("notification throttled",
			"channel", j.channel.ID, "monitor", j.event.Monitor.ID)
		return
	}
	if _, err := d.deliver(ctx, j.channel, j.event); err != nil {
		d.logger.Error("notification delivery failed",
			"channel", j.channel.ID, "channelName", j.channel.Name,
			"monitor", j.event.Monitor.ID, "error", err)
	}
}

func (d *Dispatcher) retryPending(ctx context.Context) {
	for _, j := range d.limiter.TakeReady(time.Now()) {
		if _, err := d.deliver(ctx, j.channel, j.event); err != nil {
			d.logger.Error("deferred notification delivery failed",
				"channel", j.channel.ID, "monitor", j.event.Monitor.ID, "error", err)
		}
	}
}

func (d *Dispatcher) deliver(ctx context.Context, ch model.NotificationChannel, event model.Event) (string, error) {
	switch ch.Type {
	case model.ChannelWebhook:
		if err := SendWebhook(ctx, d.client, ch.Config, event); err != nil {
			return "", err
		}
		return "webhook accepted", nil
	case model.ChannelPlugin:
		if d.plugins == nil {
			return "", fmt.Errorf("plugin runtime is not available")
		}
		cfg := ch.Config
		if d.secrets != nil {
			merged, err := d.secrets.Channel(ctx, ch)
			if err != nil {
				return "", err
			}
			cfg = merged
		}
		if err := d.plugins.Notify(ctx, ch.PluginID, event, cfg); err != nil {
			return "", err
		}
		return "plugin accepted", nil
	default:
		return "", fmt.Errorf("unknown channel type %q", ch.Type)
	}
}
