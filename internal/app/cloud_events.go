package app

// Cloud inbound event bridge. Meta webhook deliveries are normalized by
// internal/cloud and handed here so a Cloud API session emits exactly the same
// `message` / `receipt` webhook envelopes, runtime broadcast events and
// deduplication behaviour as a whatsapp_web session.
//
// This deliberately reuses the existing webhook Dispatcher and the per-session
// Runtime (broadcast subscribers + RecentIDs ring); it does not re-implement
// webhook signing, retries, circuit breaking or DLQ handling.

import (
	"context"
	"encoding/json"
	"time"
)

// DeliverCloudEvent broadcasts one normalized Cloud API event and enqueues it
// for every matching webhook. dedupeKey uses the same per-session recent-ID
// ring as inbound web messages; an empty key skips deduplication. It returns
// false when the event was a duplicate (and therefore not delivered).
func (a *App) DeliverCloudEvent(ctx context.Context, sessionID, eventName string, data any, dedupeKey string) bool {
	if a == nil || sessionID == "" || eventName == "" {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	}

	now := time.Now().UTC().Unix()
	rt := a.Sessions.Get(sessionID)
	if rt == nil {
		storagePath := ""
		if a.DB != nil {
			if path, ok, err := a.DB.GetStoragePath(ctx, sessionID); err == nil && ok {
				storagePath = path
			}
		}
		rt = a.Sessions.GetOrCreate(sessionID, storagePath)
	}

	if !rt.RecentIDs.FirstSighting(dedupeKey) {
		return false
	}

	if eventName == "message" {
		rt.MessagesForwarded.Add(1)
		rt.LastMessageForwardedAt.Store(now)
	}

	envelope, err := json.Marshal(map[string]any{
		"session_id": sessionID,
		"event":      eventName,
		"timestamp":  now,
		"offline":    false,
		"data":       data,
	})
	if err != nil {
		return false
	}
	payload := string(envelope)

	rt.BroadcastEvent(payload)

	webhooks := rt.GetWebhooks()
	if len(webhooks) == 0 && a.DB != nil {
		if loaded, err := a.DB.ListWebhooks(ctx, sessionID); err == nil && len(loaded) > 0 {
			webhooks = loaded
			rt.SetWebhooks(loaded)
		}
	}
	if a.Webhooks != nil {
		a.Webhooks.Enqueue(sessionID, eventName, webhooks, payload)
	}
	return true
}
