package app

import (
	"context"
	"path/filepath"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/wa"
)

func (a *App) initOperations() {}

func (a *App) configRuntime(ctx context.Context, sessionID string) (*SessionRuntime, error) {
	if err := a.ensureSessionExists(ctx, sessionID); err != nil {
		return nil, err
	}
	if rt := a.Sessions.Get(sessionID); rt != nil {
		return rt, nil
	}
	storagePath, ok, err := a.DB.GetStoragePath(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if !ok || storagePath == "" {
		storagePath = filepath.Join(a.Config.WhatsAppStoragePath, sessionID)
	}
	return a.Sessions.GetOrCreate(sessionID, storagePath), nil
}

// GetAutoReconnect returns the stored auto-reconnect preference and current reconnect error count.
func (a *App) GetAutoReconnect(ctx context.Context, sessionID string) (model.AutoReconnectStatus, error) {
	rt, err := a.configRuntime(ctx, sessionID)
	if err != nil {
		return model.AutoReconnectStatus{}, err
	}
	var errCount uint32
	if c := rt.GetClient(); c != nil {
		errCount = c.Stats().ReconnectErrors
	}
	return model.AutoReconnectStatus{
		Enabled:    rt.AutoReconnectPref.Load(),
		ErrorCount: errCount,
	}, nil
}

// SetAutoReconnect updates the session auto-reconnect preference and applies it to any installed client.
func (a *App) SetAutoReconnect(ctx context.Context, sessionID string, enabled bool) (model.AutoReconnectStatus, error) {
	rt, err := a.configRuntime(ctx, sessionID)
	if err != nil {
		return model.AutoReconnectStatus{}, err
	}
	rt.AutoReconnectPref.Store(enabled)
	var errCount uint32
	if c := rt.GetClient(); c != nil {
		c.SetAutoReconnect(enabled)
		errCount = c.Stats().ReconnectErrors
	}
	return model.AutoReconnectStatus{
		Enabled:    enabled,
		ErrorCount: errCount,
	}, nil
}

// GetHistorySync returns whether history sync download is skipped for the session.
func (a *App) GetHistorySync(ctx context.Context, sessionID string) (bool, error) {
	rt, err := a.configRuntime(ctx, sessionID)
	if err != nil {
		return false, err
	}
	return rt.SkipHistorySyncPref.Load(), nil
}

// SetHistorySync updates the skip-history-sync preference and applies it to any installed client.
func (a *App) SetHistorySync(ctx context.Context, sessionID string, skip bool) (bool, error) {
	rt, err := a.configRuntime(ctx, sessionID)
	if err != nil {
		return false, err
	}
	rt.SkipHistorySyncPref.Store(skip)
	if c := rt.GetClient(); c != nil {
		if oc, ok := c.(wa.OperationsClient); ok {
			oc.SetSkipHistorySync(skip)
		}
	}
	return skip, nil
}

// PauseSession disconnects the installed client without unlinking and marks the session paused.
func (a *App) PauseSession(ctx context.Context, sessionID string) (bool, error) {
	if err := a.ensureSessionExists(ctx, sessionID); err != nil {
		return false, err
	}
	rt := a.Sessions.Get(sessionID)
	if rt == nil {
		return false, model.ErrNotConnected
	}
	c := rt.GetClient()
	if c == nil {
		return false, model.ErrNotConnected
	}
	rt.Paused.Store(true)
	c.SetAutoReconnect(false)
	c.Disconnect()
	return rt.Paused.Load(), nil
}

// ResumeSession clears the pause state, restores auto-reconnect, and reconnects the installed client.
func (a *App) ResumeSession(ctx context.Context, sessionID string) (bool, error) {
	if err := a.ensureSessionExists(ctx, sessionID); err != nil {
		return false, err
	}
	rt := a.Sessions.Get(sessionID)
	if rt == nil {
		return false, model.ErrNotConnected
	}
	c := rt.GetClient()
	if c == nil {
		return false, model.ErrNotConnected
	}
	rt.Paused.Store(false)
	c.SetAutoReconnect(rt.AutoReconnectPref.Load())
	if !c.IsSocketConnected() {
		if err := c.Connect(a.sessionRootContext()); err != nil {
			a.Logger.Warn("resume session connect", "session_id", sessionID, "error", err)
		}
	}
	return rt.Paused.Load(), nil
}

// ResyncAppState re-fetches the named app-state collections in incremental or snapshot mode.
func (a *App) ResyncAppState(ctx context.Context, sessionID string, collections []string, mode *string) (model.AppStateResyncReport, error) {
	normalized, err := wa.NormalizeAppStateCollections(collections)
	if err != nil {
		return model.AppStateResyncReport{}, err
	}
	fullSync, err := wa.ParseAppStateResyncMode(mode)
	if err != nil {
		return model.AppStateResyncReport{}, err
	}
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.AppStateResyncReport{}, err
	}
	oc, err := featureClient[wa.OperationsClient](c, "appstate resync")
	if err != nil {
		return model.AppStateResyncReport{}, err
	}
	return oc.ResyncAppState(ctx, normalized, fullSync)
}
