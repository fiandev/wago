package app

import (
	"context"
	"log/slog"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fiandev/wago/internal/cloud"
	"github.com/fiandev/wago/internal/config"
	"github.com/fiandev/wago/internal/metrics"
	"github.com/fiandev/wago/internal/natsbus"
	"github.com/fiandev/wago/internal/security"
	"github.com/fiandev/wago/internal/store"
	"github.com/fiandev/wago/internal/wa"
	"github.com/fiandev/wago/internal/webhook"
)

// App holds shared process dependencies wired into HTTP handlers and workers.
type App struct {
	Config   *config.Config
	Logger   *slog.Logger
	DB       *store.DB
	Metrics  *metrics.Registry
	Auth     *security.JWTAuth
	Driver   wa.Driver
	Cloud    *cloud.Factory
	Sessions *SessionRegistry
	Webhooks *webhook.Dispatcher
	Version  string

	sendMu       sync.RWMutex
	sendHandlers map[string]SendHandler

	rootMu     sync.Mutex
	rootCtx    context.Context
	rootCancel context.CancelFunc

	natsMu sync.RWMutex
	nats   natsbus.Backend

	callsMu sync.RWMutex
	calls   CallBackend

	schedMu   sync.Mutex
	schedDone chan struct{}
}

// New constructs an App using the production whatsmeow driver.
func New(cfg *config.Config, logger *slog.Logger, db *store.DB, reg *metrics.Registry, version string) *App {
	return NewWithDriver(cfg, logger, db, reg, wa.NewWhatsmeowDriver(), version)
}

// NewWithDriver constructs an App with an explicit wa.Driver (production or test fake).
func NewWithDriver(cfg *config.Config, logger *slog.Logger, db *store.DB, reg *metrics.Registry, driver wa.Driver, version string) *App {
	ctx, cancel := context.WithCancel(context.Background())
	a := &App{
		Config:  cfg,
		Logger:  logger,
		DB:      db,
		Metrics: reg,
		Auth:    security.NewJWTAuth(cfg.JWTSecret, cfg.SuperadminToken),
		Driver:  driver,
		Cloud: cloud.NewFactory(cloud.Config{
			BaseURL:          cfg.WhatsAppCloudGraphBaseURL,
			Version:          cfg.WhatsAppCloudAPIVersion,
			Timeout:          time.Duration(cfg.WhatsAppCloudTimeoutMS) * time.Millisecond,
			MaxResponseBytes: cfg.WhatsAppCloudMaxResponseBytes,
		}),
		Sessions:   NewSessionRegistry(),
		Version:    version,
		rootCtx:    ctx,
		rootCancel: cancel,
	}
	a.Webhooks = webhook.NewDispatcher(webhook.Config{
		MaxAttempts:   cfg.WebhookRetryMaxAttempts,
		RetryOn4xx:    cfg.WebhookRetryOn4xx,
		DLQCapacity:   cfg.WebhookDLQCapacity,
		Workers:       cfg.WebhookWorkers,
		AllowInternal: cfg.AllowInternalWebhook,
		Logger:        logger,
		OnDLQ: func(dlqCtx context.Context, sessionID, url, event, payload, lastErr string, attempts int) {
			if db != nil {
				if err := db.RecordWebhookDLQ(dlqCtx, sessionID, url, event, payload, lastErr, attempts); err != nil {
					logger.Warn("record webhook dlq", "session_id", sessionID, "error", err)
				}
			}
		},
		OnEvent: func(sessionID, _ string, noteJSON string) {
			if rt := a.Sessions.Get(sessionID); rt != nil {
				rt.BroadcastEvent(noteJSON)
			}
		},
		OnDelivered: func(result string) {
			if reg != nil {
				reg.WebhookDeliveriesTotal.WithLabelValues(result).Inc()
			}
		},
		OnDropped: func(reason string) {
			if reg != nil {
				reg.WebhookDeliveriesTotal.WithLabelValues("dropped_" + reason).Inc()
			}
		},
		OnQueueDepth: func(depth int) {
			if reg != nil {
				reg.WebhookQueueDepth.Set(float64(depth))
			}
		},
	})
	a.initFeatures()
	if reg != nil {
		reg.SetScrapeHook(a.refreshMetrics)
	}
	return a
}

func (a *App) sessionRootContext() context.Context {
	a.rootMu.Lock()
	defer a.rootMu.Unlock()
	return a.rootCtx
}

func (a *App) refreshMetrics(reg *metrics.Registry) {
	snap := a.Sessions.Snapshot()
	var total, live float64
	current := make(map[string]struct{}, len(snap))
	for _, rt := range snap {
		total++
		if rt.IsAlive() {
			live++
		}
		alive := 0.0
		if rt.SocketAlive() {
			alive = 1.0
		}
		reg.SessionSocketAlive.WithLabelValues(rt.ID).Set(alive)
		current[rt.ID] = struct{}{}
	}
	reg.SessionsTotal.Set(total)
	reg.SessionsLive.Set(live)
	reg.PruneStaleSessions(current)
	if a.Webhooks != nil {
		reg.WebhookCircuitsOpen.Set(float64(a.Webhooks.OpenCircuitsCount()))
		reg.WebhookQueueDepth.Set(float64(a.Webhooks.QueueDepth()))
	}

	if threads, ok := readProcThreads(); ok {
		reg.ProcessThreads.Set(float64(threads))
	} else {
		reg.ProcessThreads.Set(float64(runtime.GOMAXPROCS(0)))
	}
	if fds, ok := readProcOpenFDs(); ok {
		reg.ProcessOpenFDs.Set(float64(fds))
	}
}

func readProcThreads() (int, bool) {
	raw, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0, false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "Threads:") {
			n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "Threads:")))
			if err == nil {
				return n, true
			}
		}
	}
	return 0, false
}

func readProcOpenFDs() (int, bool) {
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return 0, false
	}
	return len(entries), true
}
