package app

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/netguard"
	"github.com/fiandev/wago/internal/webhook"
)

func (a *App) ensureSessionExists(ctx context.Context, sessionID string) error {
	sess, err := a.DB.GetSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if sess == nil {
		return &model.NotFoundError{Kind: "Session", ID: sessionID}
	}
	return nil
}

// ListWebhooks returns all persisted webhooks for a session.
func (a *App) ListWebhooks(ctx context.Context, sessionID string) ([]model.WebhookConfig, error) {
	if err := a.ensureSessionExists(ctx, sessionID); err != nil {
		return nil, err
	}
	return a.DB.ListWebhooks(ctx, sessionID)
}

// RegisterWebhook validates the URL against SSRF rules, rejects duplicates, persists, and updates runtime state.
func (a *App) RegisterWebhook(ctx context.Context, sessionID string, cfg model.WebhookConfig) (model.WebhookConfig, error) {
	if err := a.ensureSessionExists(ctx, sessionID); err != nil {
		return model.WebhookConfig{}, err
	}
	if a.Config != nil && a.Config.AllowInternalWebhook {
		if _, err := netguard.ValidateURL(cfg.URL); err != nil {
			return model.WebhookConfig{}, &model.BadRequestError{Message: fmt.Sprintf("Invalid webhook URL: %v", err)}
		}
	} else {
		if _, err := netguard.ValidatePublicURL(ctx, cfg.URL); err != nil {
			return model.WebhookConfig{}, &model.BadRequestError{Message: fmt.Sprintf("Invalid webhook URL: %v", err)}
		}
	}
	existing, err := a.DB.ListWebhooks(ctx, sessionID)
	if err != nil {
		return model.WebhookConfig{}, err
	}
	for _, wh := range existing {
		if wh.URL == cfg.URL {
			return model.WebhookConfig{}, &model.ConflictError{Message: "Webhook already registered for this URL"}
		}
	}

	id := uuid.NewString()
	cfg.ID = id
	cfg.Enabled = true
	if err := a.DB.CreateWebhook(ctx, id, sessionID, cfg); err != nil {
		return model.WebhookConfig{}, err
	}
	if rt := a.Sessions.Get(sessionID); rt != nil {
		rt.AddWebhook(cfg)
	}
	return cfg, nil
}

// UnregisterWebhook deletes a webhook from DB and refreshes runtime state.
func (a *App) UnregisterWebhook(ctx context.Context, sessionID, webhookID string) error {
	if err := a.ensureSessionExists(ctx, sessionID); err != nil {
		return err
	}
	deleted, err := a.DB.DeleteWebhook(ctx, webhookID)
	if err != nil {
		return err
	}
	if !deleted {
		return &model.NotFoundError{Kind: "Webhook", ID: webhookID}
	}
	if rt := a.Sessions.Get(sessionID); rt != nil {
		if list, err := a.DB.ListWebhooks(ctx, sessionID); err == nil {
			rt.SetWebhooks(list)
		}
	}
	return nil
}

// ReenableWebhook re-enables a webhook in DB, resets its circuit breaker, and refreshes runtime state.
func (a *App) ReenableWebhook(ctx context.Context, sessionID, webhookID string) error {
	if err := a.ensureSessionExists(ctx, sessionID); err != nil {
		return err
	}
	list, err := a.DB.ListWebhooks(ctx, sessionID)
	if err != nil {
		return err
	}
	var targetURL string
	found := false
	for _, wh := range list {
		if wh.ID == webhookID {
			targetURL = wh.URL
			found = true
			break
		}
	}
	if !found {
		return &model.NotFoundError{Kind: "Webhook", ID: webhookID}
	}
	if _, err := a.DB.EnableWebhook(ctx, webhookID); err != nil {
		return err
	}
	if a.Webhooks != nil && targetURL != "" {
		a.Webhooks.ResetCircuit(targetURL)
	}
	if rt := a.Sessions.Get(sessionID); rt != nil {
		if refreshed, err := a.DB.ListWebhooks(ctx, sessionID); err == nil {
			rt.SetWebhooks(refreshed)
		}
	}
	return nil
}

// ListWebhookDLQ returns the in-memory dead-letter queue entries for a session.
func (a *App) ListWebhookDLQ(ctx context.Context, sessionID string) ([]webhook.DLQEntry, error) {
	if err := a.ensureSessionExists(ctx, sessionID); err != nil {
		return nil, err
	}
	if a.Webhooks == nil {
		return nil, nil
	}
	return a.Webhooks.DLQList(sessionID), nil
}

// ReplayWebhookDLQEntry removes a DLQ entry and re-enqueues it for delivery if its circuit is closed.
func (a *App) ReplayWebhookDLQEntry(ctx context.Context, sessionID, entryID string) error {
	if err := a.ensureSessionExists(ctx, sessionID); err != nil {
		return err
	}
	if a.Webhooks == nil {
		return &model.NotFoundError{Kind: "DLQ entry", ID: entryID}
	}
	entry, ok := a.Webhooks.DLQTake(sessionID, entryID)
	if !ok {
		return &model.NotFoundError{Kind: "DLQ entry", ID: entryID}
	}
	if !a.Webhooks.CircuitAllows(entry.WebhookURL) {
		a.Webhooks.DLQPush(entry)
		return &model.BadRequestError{Message: "Webhook circuit breaker is open; wait for cooldown or re-enable the webhook first"}
	}
	if !a.Webhooks.EnqueueSingle(sessionID, entry.Event, entry.WebhookURL, entry.Secret, entry.Payload) {
		a.Webhooks.DLQPush(entry)
		return &model.BadRequestError{Message: "Webhook delivery queue is full; try again later"}
	}
	return nil
}
