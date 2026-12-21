package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/store"
	"github.com/fiandev/wago/internal/wa"
)

// CreateSessionInput holds parameters for creating or reusing a session.
type CreateSessionInput struct {
	ID      *string
	Name    *string
	Reuse   bool
	Webhook *model.WebhookConfig
	Device  *model.DeviceProps
}

// CreateSession creates a new session (or re-connects when Reuse=true) and starts connecting.
func (a *App) CreateSession(ctx context.Context, in CreateSessionInput) (model.SessionInfo, error) {
	sessionID := ""
	if in.ID != nil && *in.ID != "" {
		sessionID = *in.ID
	} else {
		sessionID = uuid.NewString()
	}

	existing, err := a.DB.GetSession(ctx, sessionID)
	if err != nil {
		return model.SessionInfo{}, err
	}
	if existing != nil {
		if !in.Reuse {
			return model.SessionInfo{}, model.ErrAlreadyConnected
		}
		if err := a.ConnectSession(ctx, sessionID, in.Device); err != nil {
			return model.SessionInfo{}, err
		}
		return *existing, nil
	}

	storagePath := filepath.Join(a.Config.WhatsAppStoragePath, sessionID)
	if err := os.MkdirAll(storagePath, 0o750); err != nil {
		return model.SessionInfo{}, fmt.Errorf("create session storage dir: %w", err)
	}

	sess, err := a.DB.CreateSession(ctx, sessionID, in.Name, storagePath)
	if err != nil {
		return model.SessionInfo{}, err
	}

	if in.Webhook != nil {
		wh := *in.Webhook
		wh.ID = uuid.NewString()
		wh.Enabled = true
		if len(wh.Events) == 0 {
			wh.Events = []model.WebhookEvent{model.EventAll}
		}
		if err := a.DB.CreateWebhook(ctx, wh.ID, sessionID, wh); err != nil {
			return model.SessionInfo{}, err
		}
		rt := a.Sessions.GetOrCreate(sessionID, storagePath)
		rt.AddWebhook(wh)
	}

	rt := a.Sessions.GetOrCreate(sessionID, storagePath)
	rt.SetStatus(model.StatusConnecting)
	a.spawnConnect(sessionID, storagePath, in.Device)
	return sess, nil
}

// ConnectSession forces a clean client rebuild and initiates connection for an existing Web session.
func (a *App) ConnectSession(ctx context.Context, sessionID string, deviceOverride *model.DeviceProps) error {
	sess, err := a.DB.GetSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if sess == nil {
		return &model.NotFoundError{Kind: "Session", ID: sessionID}
	}
	if sess.IsCloud() {
		return &model.BadRequestError{
			Message: "connect is not applicable to a whatsapp_cloud session; it is connected through its Cloud API credentials",
		}
	}

	if rt := a.Sessions.Get(sessionID); rt != nil {
		if rt.IsAlive() {
			return model.ErrAlreadyConnected
		}
		st := rt.GetStatus()
		if st == model.StatusWaitingForQR || st == model.StatusWaitingForPairCode {
			return model.ErrAlreadyConnected
		}
		a.teardownClient(rt)
		rt.SetStatus(model.StatusDisconnected)
		rt.ClearReconnecting()
		rt.ClearLockCooldown()
	}

	storagePath, ok, err := a.DB.GetStoragePath(ctx, sessionID)
	if err != nil {
		return err
	}
	if !ok || storagePath == "" {
		storagePath = filepath.Join(a.Config.WhatsAppStoragePath, sessionID)
	}

	rt := a.Sessions.GetOrCreate(sessionID, storagePath)
	rt.SetStatus(model.StatusConnecting)
	a.spawnConnect(sessionID, storagePath, deviceOverride)
	return nil
}

// EnsureConnectingForWait creates or connects a session for GET /connect/wait SSE.
func (a *App) EnsureConnectingForWait(ctx context.Context, sessionID string, name *string, deviceOverride *model.DeviceProps) (*SessionRuntime, error) {
	existing, err := a.DB.GetSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	var storagePath string
	if existing != nil {
		if existing.IsCloud() {
			return nil, &model.BadRequestError{
				Message: "connect/wait is not applicable to a whatsapp_cloud session; it is connected through its Cloud API credentials",
			}
		}
		sp, ok, err := a.DB.GetStoragePath(ctx, sessionID)
		if err != nil {
			return nil, err
		}
		if ok && sp != "" {
			storagePath = sp
		} else {
			storagePath = filepath.Join(a.Config.WhatsAppStoragePath, sessionID)
		}
	} else {
		storagePath = filepath.Join(a.Config.WhatsAppStoragePath, sessionID)
		if err := os.MkdirAll(storagePath, 0o750); err != nil {
			return nil, fmt.Errorf("create session dir: %w", err)
		}
		if _, err := a.DB.CreateSession(ctx, sessionID, name, storagePath); err != nil {
			return nil, err
		}
	}

	rt := a.Sessions.GetOrCreate(sessionID, storagePath)
	if rt.IsAlive() && rt.GetStatus() == model.StatusLoggedIn {
		return rt, nil
	}
	if rt.GetStatus().IsConnecting() {
		return rt, nil
	}

	a.teardownClient(rt)
	rt.SetStatus(model.StatusConnecting)
	rt.ClearReconnecting()
	rt.ClearLockCooldown()
	a.spawnConnect(sessionID, storagePath, deviceOverride)
	return rt, nil
}

// PairSession requests an 8-character phone pairing code for an unlinked Web session.
func (a *App) PairSession(ctx context.Context, sessionID, phone string, showPush bool, deviceOverride *model.DeviceProps) (string, error) {
	sess, err := a.DB.GetSession(ctx, sessionID)
	if err != nil {
		return "", err
	}
	if sess == nil {
		return "", &model.NotFoundError{Kind: "Session", ID: sessionID}
	}
	if sess.IsCloud() {
		return "", &model.BadRequestError{
			Message: "pair is not applicable to a whatsapp_cloud session; it is connected through its Cloud API credentials",
		}
	}

	storagePath, ok, err := a.DB.GetStoragePath(ctx, sessionID)
	if err != nil {
		return "", err
	}
	if !ok || storagePath == "" {
		storagePath = filepath.Join(a.Config.WhatsAppStoragePath, sessionID)
	}

	rt := a.Sessions.GetOrCreate(sessionID, storagePath)
	if rt.GetStatus() == model.StatusLoggedIn && rt.IsAlive() {
		return "", model.ErrAlreadyConnected
	}

	props := a.resolveDeviceProps(deviceOverride)
	if c := rt.GetClient(); c != nil {
		if c.IsLinked() {
			return "", model.ErrAlreadyConnected
		}
		code, err := c.PairPhone(ctx, phone, showPush, props)
		if err != nil {
			return "", fmt.Errorf("pair_with_code failed: %w", err)
		}
		rt.SetPairCode(&code)
		return code, nil
	}

	rt.SetStatus(model.StatusWaitingForPairCode)
	c, err := a.openAndInstallClient(rt, props)
	if err != nil {
		rt.SetStatus(model.StatusDisconnected)
		return "", err
	}
	if c.IsLinked() {
		return "", model.ErrAlreadyConnected
	}
	code, err := c.PairPhone(ctx, phone, showPush, props)
	if err != nil {
		a.teardownClient(rt)
		rt.SetStatus(model.StatusDisconnected)
		return "", fmt.Errorf("pair_with_code failed: %w", err)
	}
	rt.SetPairCode(&code)
	return code, nil
}

// DisconnectSession disconnects the live client for sessionID without unlinking device keys.
func (a *App) DisconnectSession(ctx context.Context, sessionID string) error {
	sess, err := a.DB.GetSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if sess == nil {
		return &model.NotFoundError{Kind: "Session", ID: sessionID}
	}
	rt := a.Sessions.Get(sessionID)
	if rt == nil || rt.GetClient() == nil {
		return model.ErrNotConnected
	}

	a.teardownClient(rt)
	rt.SetStatus(model.StatusDisconnected)
	rt.SetQRCodes(nil)
	rt.SetPairCode(nil)
	rt.ClearReconnecting()
	_ = a.DB.UpdateSessionStatus(ctx, sessionID, model.StatusDisconnected, false)
	return nil
}

// LogoutSession logs out of WhatsApp and resets the device store while keeping session metadata/history.
func (a *App) LogoutSession(ctx context.Context, sessionID string) error {
	sess, err := a.DB.GetSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if sess == nil {
		return &model.NotFoundError{Kind: "Session", ID: sessionID}
	}
	if sess.IsCloud() {
		return &model.BadRequestError{
			Message: "logout is not applicable to a whatsapp_cloud session; it is connected through its Cloud API credentials",
		}
	}

	if rt := a.Sessions.Get(sessionID); rt != nil {
		if c := rt.GetClient(); c != nil {
			c.SetAutoReconnect(false)
			logoutCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			if err := c.Logout(logoutCtx); err != nil {
				a.Logger.Warn("logout did not complete cleanly; unlinking locally", "session_id", sessionID, "error", err)
			}
			cancel()
		}
		a.teardownClient(rt)
	}

	a.unlinkSession(ctx, sessionID)
	return nil
}

// DeleteSession stops any live client, removes storage and DB rows, and deletes the session.
func (a *App) DeleteSession(ctx context.Context, sessionID string) error {
	if rt := a.Sessions.Get(sessionID); rt != nil {
		a.teardownClient(rt)
	}
	a.Sessions.Remove(sessionID)
	if a.Webhooks != nil {
		a.Webhooks.PurgeSession(sessionID)
	}

	if sp, ok, err := a.DB.GetStoragePath(ctx, sessionID); err == nil && ok && sp != "" {
		_ = os.RemoveAll(sp)
	}
	deleted, err := a.DB.DeleteSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if !deleted {
		return &model.NotFoundError{Kind: "Session", ID: sessionID}
	}
	return nil
}

func (a *App) resolveDeviceProps(override *model.DeviceProps) model.DeviceProps {
	base := model.DeviceProps{
		OS:       a.Config.DeviceOS,
		Platform: a.Config.DevicePlatform,
		Version:  a.Config.DeviceVersion,
	}
	return wa.ResolveDeviceProps(base, override)
}

func (a *App) spawnConnect(sessionID, storagePath string, deviceOverride *model.DeviceProps) {
	props := a.resolveDeviceProps(deviceOverride)
	go func() {
		rt := a.Sessions.Get(sessionID)
		if rt == nil {
			return
		}
		c, err := a.openAndInstallClient(rt, props)
		if err != nil {
			a.Logger.Error("session connect open failed", "session_id", sessionID, "error", err)
			msg := err.Error()
			rt.SetStatus(model.StatusDisconnected)
			rt.UpdatePairState(func(ps *model.PairStatus) { ps.LastError = &msg })
			return
		}
		clientCtx := a.sessionRootContext()
		if err := c.Connect(clientCtx); err != nil && !errors.Is(err, context.Canceled) {
			a.Logger.Error("session connect failed", "session_id", sessionID, "error", err)
			msg := err.Error()
			if rt.IsCurrentClient(c) {
				rt.SetStatus(model.StatusDisconnected)
				rt.UpdatePairState(func(ps *model.PairStatus) { ps.LastError = &msg })
			}
		}
	}()
}

func (a *App) openAndInstallClient(rt *SessionRuntime, props model.DeviceProps) (wa.SessionClient, error) {
	clientCtx, cancel := context.WithCancel(a.sessionRootContext())
	var clientRef wa.SessionClient
	c, err := a.Driver.Open(clientCtx, rt.ID, rt.StoragePath, props, func(evt wa.Event) {
		a.handleWAEvent(rt, clientRef, evt)
	})
	if err != nil {
		cancel()
		return nil, err
	}
	clientRef = c
	c.SetAutoReconnect(rt.AutoReconnectPref.Load())
	if oc, ok := c.(wa.OperationsClient); ok {
		oc.SetSkipHistorySync(rt.SkipHistorySyncPref.Load())
	}
	rt.SetClient(c, cancel)
	return c, nil
}

func (a *App) teardownClient(rt *SessionRuntime) {
	c := rt.GetClient()
	rt.SetClient(nil, nil)
	if c != nil {
		c.SetAutoReconnect(false)
		_ = c.Close()
	}
}

func (a *App) unlinkSession(ctx context.Context, sessionID string) {
	var storagePath string
	if rt := a.Sessions.Get(sessionID); rt != nil {
		storagePath = rt.StoragePath
		rt.SetClient(nil, nil)
		rt.SetStatus(model.StatusDisconnected)
		rt.SetQRCodes(nil)
		rt.SetPairCode(nil)
		rt.ClearReconnecting()
		rt.ClearPairState()
		rt.ClearLogoutHistory()
	}
	if storagePath == "" {
		if sp, ok, err := a.DB.GetStoragePath(ctx, sessionID); err == nil && ok {
			storagePath = sp
		}
	}
	if storagePath != "" && a.Driver != nil {
		if err := a.Driver.ResetDevice(ctx, storagePath); err != nil {
			a.Logger.Warn("failed to reset device store", "session_id", sessionID, "error", err)
		}
	}
	_ = a.DB.UpdateSessionStatus(ctx, sessionID, model.StatusDisconnected, false)
}

func (a *App) handleWAEvent(rt *SessionRuntime, emitter wa.SessionClient, evt wa.Event) {
	if emitter != nil && !rt.IsCurrentClient(emitter) {
		return
	}
	ctx := a.sessionRootContext()
	now := time.Now().UTC().Unix()

	switch evt.Kind {
	case wa.EventQRCode:
		rt.SetQRCodes([]string{evt.QRCode})
		rt.SetStatus(model.StatusWaitingForQR)
		rt.UpdatePairState(func(ps *model.PairStatus) {
			ps.LastQRAt = &now
			ps.Attempts++
			ps.LastError = nil
		})
		_ = a.DB.UpdateSessionStatus(ctx, rt.ID, model.StatusWaitingForQR, false)
		a.broadcastJSONEvent(rt, "qr_code", map[string]any{"code": evt.QRCode})

	case wa.EventPairCode:
		code := evt.QRCode
		rt.SetPairCode(&code)
		rt.SetStatus(model.StatusWaitingForPairCode)
		exp := now + int64(evt.Timeout.Seconds())
		if exp <= now {
			exp = now + 180
		}
		rt.UpdatePairState(func(ps *model.PairStatus) {
			ps.LastPairCodeAt = &now
			ps.PairCodeExpiresAt = &exp
			ps.LastError = nil
		})
		a.broadcastJSONEvent(rt, "pair_code", map[string]any{"code": code})

	case wa.EventConnected:
		if _, wasReconnecting := rt.ReconnectingForSecs(); wasReconnecting && a.Metrics != nil {
			a.Metrics.RecordSessionReconnect(rt.ID)
		}
		rt.SetStatus(model.StatusLoggedIn)
		rt.SetQRCodes(nil)
		rt.SetPairCode(nil)
		rt.ClearPairState()
		rt.ClearReconnecting()

		var phonePtr, pushPtr, devPtr, lidPtr *string
		if evt.Phone != "" {
			p := evt.Phone
			phonePtr = &p
		}
		if evt.PushName != "" {
			p := evt.PushName
			pushPtr = &p
		}
		if evt.DeviceJID != "" {
			p := evt.DeviceJID
			devPtr = &p
		}
		if evt.LID != "" {
			p := evt.LID
			lidPtr = &p
		}
		_ = a.DB.UpdateSessionStatus(ctx, rt.ID, model.StatusLoggedIn, true)
		_ = a.DB.UpdateSessionIdentity(ctx, rt.ID, phonePtr, pushPtr, devPtr, lidPtr)
		_ = a.DB.UpdateLastConnected(ctx, rt.ID)
		a.PublishStoreEvent(rt.ID, model.WireEvent{Type: "chats"})
		a.broadcastJSONEvent(rt, "connected", map[string]any{
			"phone_number": phonePtr,
			"push_name":    pushPtr,
		})

	case wa.EventDisconnected:
		rt.SetStatus(model.StatusConnecting)
		rt.MarkReconnectingNow()
		if a.Metrics != nil {
			a.Metrics.RecordSessionDrop(rt.ID)
		}
		_ = a.DB.UpdateSessionStatus(ctx, rt.ID, model.StatusConnecting, false)
		a.broadcastJSONEvent(rt, "disconnected", map[string]any{"reason": evt.Reason})

	case wa.EventIncomingCall:
		if evt.Call != nil {
			a.broadcastJSONEvent(rt, string(model.EventIncomingCall), evt.Call)
		}

	case wa.EventLoggedOut:
		reason := evt.Reason
		if reason == "" {
			reason = "LoggedOut"
		}
		if evt.IsAccountLocked {
			reason = "AccountLocked"
		}
		counts := a.SnapshotOnLogout(ctx, rt.ID, reason)
		a.teardownClient(rt)
		rt.SetStatus(model.StatusDisconnected)
		rt.ClearReconnecting()
		_ = a.DB.UpdateSessionStatus(ctx, rt.ID, model.StatusDisconnected, false)

		if evt.IsAccountLocked {
			secs, until := rt.RecordLockCooldown(a.Config.AccountLockBackoff)
			a.Logger.Warn("account locked; auto-reconnect paused", "session_id", rt.ID, "cooldown_secs", secs)
			a.broadcastJSONEvent(rt, "account_locked", map[string]any{
				"reason":         reason,
				"cooldown_secs":  secs,
				"cooldown_until": until,
				"new_chats":      counts,
			})
			return
		}

		a.broadcastJSONEvent(rt, "logged_out", map[string]any{"reason": reason, "new_chats": counts})
		if rt.RecordLogoutAndShouldPurge() {
			a.Logger.Warn("repeated logouts; unlinking device", "session_id", rt.ID, "reason", reason)
			a.unlinkSession(ctx, rt.ID)
		}

	case wa.EventOfflineSyncCompleted:
		a.broadcastJSONEvent(rt, "offline_sync_completed", map[string]any{})

	case wa.EventMessage:
		if evt.Message == nil {
			return
		}
		dedupeKey := evt.Message.Chat + "|" + evt.Message.MessageID
		if !rt.RecentIDs.FirstSighting(dedupeKey) {
			return
		}
		if a.DB != nil {
			dir := "in"
			if evt.Message.IsFromMe {
				dir = "out"
			}
			sender := evt.Message.From
			if evt.Message.Participant != nil && *evt.Message.Participant != "" {
				sender = *evt.Message.Participant
			}
			rec := store.MessageRecord{
				MessageID:       evt.Message.MessageID,
				SessionID:       rt.ID,
				ChatJID:         evt.Message.Chat,
				SenderJID:       sender,
				Direction:       dir,
				MsgType:         evt.Message.Type,
				Body:            evt.Message.Text,
				MsgTimestamp:    time.Unix(evt.Message.Timestamp, 0).UTC(),
				QuotedMessageID: evt.Message.QuotedMessageID,
				QuotedSenderJID: evt.Message.QuotedSenderJID,
			}
			if evt.Message.Media != nil {
				rec.MediaKey = evt.Message.Media.MediaKey
				rec.FileSHA256 = evt.Message.Media.FileSHA256
				rec.FileEncSHA256 = evt.Message.Media.FileEncSHA256
				rec.DirectPath = evt.Message.Media.DirectPath
				if evt.Message.Media.FileLength != nil {
					fl := int64(*evt.Message.Media.FileLength)
					rec.FileLength = &fl
				}
				rec.MediaType = evt.Message.Media.MediaType
				rec.Mimetype = evt.Message.Media.Mimetype
			}
			if evt.StoreMsg != nil {
				changes, err := a.DB.StoreApplyInboundMessage(ctx, rt.ID, rec, evt.StoreMsg, !evt.Offline)
				if err != nil {
					a.Logger.Warn("apply inbound store message", "session_id", rt.ID, "error", err)
				} else {
					a.emitStoreChanges(rt.ID, changes)
				}
			} else if a.Config.MessageHistoryEnabled {
				if err := a.DB.InsertMessage(ctx, rec); err != nil {
					a.Logger.Warn("insert inbound message history", "session_id", rt.ID, "error", err)
				}
				if !evt.Message.IsFromMe && !evt.Offline {
					if err := a.DB.IncrementChatUnread(ctx, rt.ID, evt.Message.Chat); err != nil {
						a.Logger.Warn("increment chat unread", "session_id", rt.ID, "error", err)
					}
				}
				a.PublishStoreEvent(rt.ID, model.WireEvent{Type: "messages", Chat: evt.Message.Chat})
				a.PublishStoreEvent(rt.ID, model.WireEvent{Type: "chats"})
			}
		}
		if !evt.Message.IsFromMe && a.DB != nil {
			a.upsertContactFromMessage(ctx, rt.ID, evt.Message)
		}
		rt.MessagesForwarded.Add(1)
		rt.LastMessageForwardedAt.Store(now)
		b, err := json.Marshal(map[string]any{
			"session_id": rt.ID,
			"event":      "message",
			"timestamp":  now,
			"offline":    evt.Offline,
			"data":       evt.Message,
		})
		if err == nil {
			payload := string(b)
			rt.BroadcastEvent(payload)
			if a.Webhooks != nil {
				a.Webhooks.Enqueue(rt.ID, "message", rt.GetWebhooks(), payload)
			}
			a.publishNATS(rt.ID, "message", payload)
		}

	case wa.EventReceipt:
		if evt.Receipt != nil && a.DB != nil {
			if changes, err := a.DB.StoreApplyReceipt(ctx, rt.ID, evt.Receipt); err != nil {
				a.Logger.Warn("apply receipt", "session_id", rt.ID, "error", err)
			} else {
				a.emitStoreChanges(rt.ID, changes)
			}
		}

	case wa.EventContactUpdate:
		if evt.ContactUpdate != nil && a.DB != nil {
			if err := a.DB.StoreUpsertContact(ctx, rt.ID, evt.ContactUpdate); err != nil {
				a.Logger.Warn("upsert contact", "session_id", rt.ID, "error", err)
			} else {
				a.PublishStoreEvent(rt.ID, model.WireEvent{Type: "contacts"})
			}
		}

	case wa.EventUndecryptable:
		if evt.Undecryptable != nil && a.DB != nil {
			if changes, err := a.DB.StoreApplyUndecryptable(ctx, rt.ID, evt.Undecryptable); err != nil {
				a.Logger.Warn("apply undecryptable", "session_id", rt.ID, "error", err)
			} else {
				a.emitStoreChanges(rt.ID, changes)
			}
		}

	case wa.EventHistorySync:
		if evt.HistorySync != nil && a.DB != nil {
			if changes, err := a.DB.StoreApplyHistorySync(ctx, rt.ID, evt.HistorySync); err != nil {
				a.Logger.Warn("apply history sync", "session_id", rt.ID, "error", err)
			} else {
				a.emitStoreChanges(rt.ID, changes)
			}
		}

	case wa.EventGroupUpdate:
		if evt.GroupNotice != nil && a.DB != nil {
			if changes, err := a.DB.StoreApplyGroupNotice(ctx, rt.ID, evt.GroupNotice); err != nil {
				a.Logger.Warn("apply group notice", "session_id", rt.ID, "error", err)
			} else {
				a.emitStoreChanges(rt.ID, changes)
			}
		}

	case wa.EventPresence, wa.EventChatPresence, wa.EventPicture:
		if evt.Realtime != nil {
			a.PublishStoreEvent(rt.ID, *evt.Realtime)
		}

	case wa.EventChatSync:
		if evt.ChatSync != nil && a.DB != nil {
			a.applyChatSyncEvent(ctx, rt.ID, evt.ChatSync)
		}

	case wa.EventContactSync:
		if evt.ContactSync != nil && a.DB != nil {
			a.applyContactSyncEvent(ctx, rt.ID, evt.ContactSync)
		}
	}
}

func (a *App) applyChatSyncEvent(ctx context.Context, sessionID string, ev *wa.ChatSyncEvent) {
	var err error
	switch ev.Kind {
	case wa.ChatSyncPin:
		err = a.DB.SetChatPinned(ctx, sessionID, ev.ChatJID, ev.Flag, ev.Timestamp)
	case wa.ChatSyncMute:
		err = a.DB.SetChatMuted(ctx, sessionID, ev.ChatJID, ev.Until)
	case wa.ChatSyncArchive:
		err = a.DB.SetChatArchived(ctx, sessionID, ev.ChatJID, ev.Flag)
	case wa.ChatSyncMarkRead:
		var n int32
		if !ev.Flag {
			n = -1
		}
		err = a.DB.SetChatUnread(ctx, sessionID, ev.ChatJID, n)
	case wa.ChatSyncClear:
		err = a.DB.ClearChatMessages(ctx, sessionID, ev.ChatJID, true)
	case wa.ChatSyncDelete:
		err = a.DB.DeleteChatData(ctx, sessionID, ev.ChatJID)
	case wa.ChatSyncStar:
		err = a.DB.SetMessageStar(ctx, sessionID, ev.ChatJID, ev.MessageID, ev.Flag)
	case wa.ChatSyncDeleteForMe:
		err = a.DB.DeleteMessageRow(ctx, sessionID, ev.ChatJID, ev.MessageID)
	}
	if err != nil {
		a.Logger.Warn("apply chat sync event", "session_id", sessionID, "kind", ev.Kind, "error", err)
		return
	}
	a.PublishStoreEvent(sessionID, model.WireEvent{Type: "chats"})
	if ev.ChatJID != "" {
		a.PublishStoreEvent(sessionID, model.WireEvent{Type: "messages", Chat: ev.ChatJID})
	}
}

func (a *App) broadcastJSONEvent(rt *SessionRuntime, eventName string, data any) {
	b, err := json.Marshal(map[string]any{
		"session_id": rt.ID,
		"event":      eventName,
		"timestamp":  time.Now().UTC().Unix(),
		"data":       data,
	})
	if err == nil {
		payload := string(b)
		rt.BroadcastEvent(payload)
		if a.Webhooks != nil {
			a.Webhooks.Enqueue(rt.ID, eventName, rt.GetWebhooks(), payload)
		}
		a.publishNATS(rt.ID, eventName, payload)
	}
}

// NewChatCountsData mirrors the OpenAPI NewChatCounts schema.
type NewChatCountsData struct {
	Last3h  int64 `json:"last_3h"`
	Last6h  int64 `json:"last_6h"`
	Last12h int64 `json:"last_12h"`
	Last24h int64 `json:"last_24h"`
}

// NewChatCounts computes rolling 3/6/12/24h new-chat counts for sessionID.
func (a *App) NewChatCounts(ctx context.Context, sessionID string) NewChatCountsData {
	now := time.Now().UTC().Unix()
	started, err := a.DB.NewChatsStartedSince(ctx, sessionID, now-24*3600)
	if err != nil {
		return NewChatCountsData{}
	}
	return computeNewChatCounts(started, now)
}

func computeNewChatCounts(started []int64, now int64) NewChatCountsData {
	within := func(hours int64) int64 {
		var c int64
		cutoff := now - hours*3600
		for _, ts := range started {
			if ts > cutoff {
				c++
			}
		}
		return c
	}
	return NewChatCountsData{
		Last3h:  within(3),
		Last6h:  within(6),
		Last12h: within(12),
		Last24h: within(24),
	}
}

// RetryAfterNewChat computes seconds until the next slot frees up, or (0, false) when room exists.
func RetryAfterNewChat(started []int64, now, maxNewChats, windowHours int64) (int64, bool) {
	window := windowHours * 3600
	var inWindow []int64
	for _, ts := range started {
		if ts > now-window {
			inWindow = append(inWindow, ts)
		}
	}
	if int64(len(inWindow)) < maxNewChats {
		return 0, false
	}
	capIdx := maxNewChats
	if capIdx < 1 {
		capIdx = 1
	}
	freesSlot := inWindow[len(inWindow)-int(capIdx)]
	rem := freesSlot + window - now
	if rem < 1 {
		rem = 1
	}
	return rem, true
}

// RemainingNewChats returns how many new chats are still allowed in the window.
func RemainingNewChats(started []int64, now, maxNewChats, windowHours int64) int64 {
	var used int64
	cutoff := now - windowHours*3600
	for _, ts := range started {
		if ts > cutoff {
			used++
		}
	}
	rem := maxNewChats - used
	if rem < 0 {
		return 0
	}
	return rem
}

// SnapshotOnLogout records a new_chat_incidents row and returns the rolling counts.
func (a *App) SnapshotOnLogout(ctx context.Context, sessionID, reason string) NewChatCountsData {
	counts := a.NewChatCounts(ctx, sessionID)
	_ = a.DB.RecordNewChatIncident(ctx, sessionID, store.NewChatIncidentRow{
		OccurredAt: time.Now().UTC().Unix(),
		Reason:     reason,
		Last3h:     counts.Last3h,
		Last6h:     counts.Last6h,
		Last12h:    counts.Last12h,
		Last24h:    counts.Last24h,
	})
	return counts
}

// AdmitNewChat enforces the per-session new-chat limit for direct chats and records new ones.
func (a *App) AdmitNewChat(ctx context.Context, sessionID, resolvedJID, requested string) error {
	_, err := a.admitNewChatForSend(ctx, sessionID, resolvedJID, requested)
	return err
}

func (a *App) admitNewChatForSend(ctx context.Context, sessionID, resolvedJID, requested string) (bool, error) {
	if !model.IsDirectChat(resolvedJID) {
		return false, nil
	}
	jids := []string{resolvedJID}
	if parsed, err := model.ParseJID(requested); err == nil && parsed.String() != resolvedJID {
		jids = append(jids, parsed.String())
	}

	rt := a.Sessions.GetOrCreate(sessionID, filepath.Join(a.Config.WhatsAppStoragePath, sessionID))
	rt.newChatMu.Lock()
	defer rt.newChatMu.Unlock()

	known, err := a.DB.ChatKnown(ctx, sessionID, jids)
	if err != nil {
		a.Logger.Warn("new-chat lookup failed; allowing send", "session_id", sessionID, "error", err)
		return false, nil
	}
	if known {
		return false, nil
	}

	now := time.Now().UTC().Unix()
	if maxNew, winHours, ok, err := a.DB.GetNewChatLimit(ctx, sessionID); err == nil && ok {
		started, err := a.DB.NewChatsStartedSince(ctx, sessionID, now-winHours*3600)
		if err == nil {
			if retryAfter, exceeded := RetryAfterNewChat(started, now, maxNew, winHours); exceeded {
				return false, &model.NewChatLimitError{
					MaxNewChats:    maxNew,
					WindowHours:    winHours,
					RetryAfterSecs: retryAfter,
				}
			}
		}
	}

	_ = a.DB.RecordNewChat(ctx, sessionID, resolvedJID, now)
	return true, nil
}

// CheckChatExists checks whether sessionID has stored history with rawJID.
func (a *App) CheckChatExists(ctx context.Context, sessionID, rawJID string) (jid string, exists bool, countsAsNew bool, err error) {
	sess, err := a.DB.GetSession(ctx, sessionID)
	if err != nil {
		return "", false, false, err
	}
	if sess == nil {
		return "", false, false, &model.NotFoundError{Kind: "Session", ID: sessionID}
	}

	parsed, err := model.ParseJID(rawJID)
	if err != nil {
		return "", false, false, err
	}
	parsedStr := parsed.String()
	resolvedStr := parsedStr
	if rt := a.Sessions.Get(sessionID); rt != nil && rt.IsAlive() {
		if c := rt.GetClient(); c != nil {
			resolvedStr = c.ResolveLID(ctx, parsedStr)
		}
	}

	jids := []string{resolvedStr}
	if parsedStr != resolvedStr {
		jids = append(jids, parsedStr)
	}
	known, err := a.DB.ChatKnown(ctx, sessionID, jids)
	if err != nil {
		return "", false, false, err
	}
	return resolvedStr, known, !known && model.IsDirectChat(resolvedStr), nil
}
