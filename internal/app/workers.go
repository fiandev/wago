package app

import (
	"context"
	"path/filepath"
	"time"

	"github.com/fiandev/wago/internal/model"
)

// StartWorkers launches the webhook dispatcher, startup staggered reconnect, and the reconnect/stale-socket watchdog.
func (a *App) StartWorkers(ctx context.Context) {
	if a.Webhooks != nil {
		go a.Webhooks.Start(ctx)
	}
	go a.reconnectAllOnStartup(ctx)
	go a.runReconnectWatchdog(ctx)
	go a.RunBlastWorker(ctx)
	a.startFeatureWorkers(ctx)
}

// Shutdown cancels background/session contexts and disconnects all active WhatsApp clients.
func (a *App) Shutdown() {
	a.rootMu.Lock()
	cancel := a.rootCancel
	a.rootMu.Unlock()
	if cancel != nil {
		cancel()
	}
	for _, rt := range a.Sessions.Snapshot() {
		a.teardownClient(rt)
	}
	a.stopFeatures()
	a.stopScheduler()
}

func (a *App) reconnectAllOnStartup(ctx context.Context) {
	if n, err := a.DB.RestoreAutoDisabledWebhooks(ctx); err != nil {
		a.Logger.Warn("restore auto-disabled webhooks failed", "error", err)
	} else if n > 0 {
		a.Logger.Warn("re-enabled auto-disabled webhooks", "count", n)
	}

	sessions, err := a.DB.ListSessions(ctx)
	if err != nil {
		a.Logger.Error("startup list_sessions failed", "error", err)
		return
	}

	stagger := a.Config.SessionStartupStagger
	a.Logger.Info("startup auto-reconnect", "sessions", len(sessions), "stagger_ms", stagger.Milliseconds())

	for _, sess := range sessions {
		if ctx.Err() != nil {
			return
		}
		storagePath, ok, err := a.DB.GetStoragePath(ctx, sess.ID)
		if err != nil || !ok || storagePath == "" {
			storagePath = filepath.Join(a.Config.WhatsAppStoragePath, sess.ID)
		}
		rt := a.Sessions.GetOrCreate(sess.ID, storagePath)
		if wh, err := a.DB.ListWebhooks(ctx, sess.ID); err == nil {
			rt.SetWebhooks(wh)
		}

		if sess.IsCloud() {
			continue
		}
		shouldReconnect := sess.IsLoggedIn || sess.Status == model.StatusLoggedIn || sess.Status == model.StatusConnected || sess.Status == model.StatusConnecting
		if !shouldReconnect {
			continue
		}

		rt.SetStatus(model.StatusConnecting)
		a.spawnConnect(sess.ID, storagePath, nil)

		if stagger > 0 {
			timer := time.NewTimer(stagger)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}
}

func (a *App) runReconnectWatchdog(ctx context.Context) {
	poll := a.Config.ReconnectWatchdogPoll
	if poll <= 0 {
		poll = 30 * time.Second
	}
	ticker := time.NewTicker(poll)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.watchdogTick(ctx)
		}
	}
}

func (a *App) watchdogTick(ctx context.Context) {
	nowMs := uint64(time.Now().UTC().UnixMilli())
	for _, rt := range a.Sessions.Snapshot() {
		if ctx.Err() != nil {
			return
		}
		if _, locked := rt.LockCooldownRemaining(); locked {
			continue
		}
		c := rt.GetClient()
		if c == nil {
			continue
		}
		st := rt.GetStatus()
		var forcedBy string
		switch st {
		case model.StatusConnecting:
			stuckSecs, _ := rt.ReconnectingForSecs()
			stats := c.Stats()
			if stats.ReconnectErrors < a.Config.ReconnectMaxAttempts && stuckSecs < a.Config.ReconnectMaxStuckSecs {
				continue
			}
			forcedBy = "reconnect_watchdog"
		case model.StatusLoggedIn, model.StatusConnected:
			if rt.Paused.Load() {
				continue
			}
			if !StaleSocketExceeded(nowMs, c.Stats().LastDataReceivedMs, a.Config.StaleSocketSecs) {
				continue
			}
			forcedBy = "stale_socket_watchdog"
		default:
			continue
		}

		a.Logger.Warn("watchdog forcing client rebuild", "session_id", rt.ID, "forced_by", forcedBy)
		a.teardownClient(rt)
		rt.SetStatus(model.StatusDisconnected)
		rt.ClearReconnecting()
		_ = a.DB.UpdateSessionStatus(ctx, rt.ID, model.StatusDisconnected, false)
		a.broadcastJSONEvent(rt, "disconnected", map[string]any{"forced_by": forcedBy})

		rt.SetStatus(model.StatusConnecting)
		a.spawnConnect(rt.ID, rt.StoragePath, nil)
	}
}

// StaleSocketExceeded reports true when thresholdSecs > 0, lastDataMs > 0, and silence exceeds thresholdSecs.
func StaleSocketExceeded(nowMs, lastDataMs, thresholdSecs uint64) bool {
	if thresholdSecs == 0 || lastDataMs == 0 || nowMs <= lastDataMs {
		return false
	}
	return (nowMs-lastDataMs)/1000 > thresholdSecs
}
