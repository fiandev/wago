package wa

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	_ "modernc.org/sqlite"

	"github.com/fiandev/wago/internal/model"
)

// EventKind identifies normalized WhatsApp Web client events consumed by internal/app.
type EventKind string

const (
	EventQRCode               EventKind = "qr_code"
	EventPairCode             EventKind = "pair_code"
	EventConnected            EventKind = "connected"
	EventDisconnected         EventKind = "disconnected"
	EventLoggedOut            EventKind = "logged_out"
	EventOfflineSyncCompleted EventKind = "offline_sync_completed"
	EventStreamError          EventKind = "stream_error"
	EventClientOutdated       EventKind = "client_outdated"
	EventMessage              EventKind = "message"
	EventChatSync             EventKind = "chat_sync"
	EventContactSync          EventKind = "contact_sync"
	EventIncomingCall         EventKind = "incoming_call"
)

// ChatSyncKind identifies an app-state chat/message sync update from WhatsApp.
type ChatSyncKind string

const (
	ChatSyncPin         ChatSyncKind = "pin"
	ChatSyncMute        ChatSyncKind = "mute"
	ChatSyncArchive     ChatSyncKind = "archive"
	ChatSyncMarkRead    ChatSyncKind = "mark_read"
	ChatSyncClear       ChatSyncKind = "clear"
	ChatSyncDelete      ChatSyncKind = "delete"
	ChatSyncStar        ChatSyncKind = "star"
	ChatSyncDeleteForMe ChatSyncKind = "delete_for_me"
)

// ChatSyncEvent carries an app-state mutation for chat metadata or message stars/deletions.
type ChatSyncEvent struct {
	Kind      ChatSyncKind
	ChatJID   string
	MessageID string
	Flag      bool
	Until     *int64
	Timestamp int64
}

// ContactSyncEvent carries a normalized contact metadata update from appstate or notifications.
type ContactSyncEvent struct {
	JID          string
	Phone        *string
	LIDJID       *string
	FullName     *string
	FirstName    *string
	PushName     *string
	BusinessName *string
	Source       string
}

// Event carries a normalized session lifecycle event from a SessionClient.
type Event struct {
	Kind            EventKind
	QRCode          string
	Timeout         time.Duration
	Phone           string
	PushName        string
	DeviceJID       string
	LID             string
	Reason          string
	IsAccountLocked bool
	CleanShutdown   bool
	Message         *model.MessageEventData
	ChatSync        *ChatSyncEvent
	ContactSync     *ContactSyncEvent
	Offline         bool
	StoreMsg        *model.StoreMessageInput
	Receipt         *model.StoreReceiptEvent
	ContactUpdate   *model.StoreContactEvent
	Undecryptable   *model.StoreUndecryptableEvent
	HistorySync     *model.StoreHistorySyncEvent
	Realtime        *model.WireEvent
	GroupNotice     *model.StoreGroupNoticeEvent
	Call            *model.IncomingCallEvent
}

// ClientStats holds diagnostic counters for a live SessionClient.
type ClientStats struct {
	LastDataReceivedMs uint64
	FramesReceived     uint64
	MessagesReceived   uint64
	Reconnects         uint64
	ReconnectErrors    uint32
}

// SessionClient abstracts a single WhatsApp Web session client for testability.
type SessionClient interface {
	Connect(ctx context.Context) error
	PairPhone(ctx context.Context, phone string, showPush bool, props model.DeviceProps) (string, error)
	Disconnect()
	Logout(ctx context.Context) error
	Close() error
	IsSocketConnected() bool
	IsLoggedIn() bool
	IsLinked() bool
	SetAutoReconnect(enabled bool)
	DeviceInfo() model.DeviceInfo
	Stats() ClientStats
	ResolveLID(ctx context.Context, jid string) string

	SendText(ctx context.Context, to string, params model.SendTextParams) (string, error)
	EditMessage(ctx context.Context, to, messageID, text string) (string, error)
	SendReaction(ctx context.Context, to, messageID, emoji string) (string, error)
	RevokeMessage(ctx context.Context, to, messageID string, originalSender *string) error
	MarkAsRead(ctx context.Context, chatJID string, sender *string, messageIDs []string) error
	SendPinMessage(ctx context.Context, chatJID, messageID string, durationSeconds int64) (string, error)
	ForwardTextMessage(ctx context.Context, to, text string) (string, error)
	SendLocation(ctx context.Context, to string, params model.SendLocationParams) (string, error)
	SendContact(ctx context.Context, to string, params model.SendContactParams) (string, error)
	SendPoll(ctx context.Context, to string, params model.SendPollParams) (string, error)
	SendComposing(ctx context.Context, to string) error
	GetGroupParticipants(ctx context.Context, groupJID string) ([]string, error)

	UploadMedia(ctx context.Context, data []byte, mediaType model.MediaType) (model.UploadedMedia, error)
	DownloadMedia(ctx context.Context, params model.DownloadMediaParams) ([]byte, error)
	SendImage(ctx context.Context, to string, params model.SendMediaPayload) (string, error)
	SendVideo(ctx context.Context, to string, params model.SendMediaPayload) (string, error)
	SendAudio(ctx context.Context, to string, params model.SendMediaPayload) (string, error)
	SendDocument(ctx context.Context, to string, params model.SendMediaPayload) (string, error)
	SendSticker(ctx context.Context, to string, params model.SendMediaPayload) (string, error)
	SendRichMessage(ctx context.Context, to string, payload any) (string, error)

	GetBlocklist(ctx context.Context) ([]string, error)
	UpdateBlocklist(ctx context.Context, jid string, block bool) error
	RejectCall(ctx context.Context, from, callID string) error

	SendChatState(ctx context.Context, to string, state model.ChatStateType) error
	ArchiveChat(ctx context.Context, chatJID string, archived bool, last *model.MessageKeyRef) error
	PinChat(ctx context.Context, chatJID string, pinned bool) error
	MuteChat(ctx context.Context, chatJID string, muted bool, untilUnix *int64) error
	MarkChatRead(ctx context.Context, chatJID string, read bool, last *model.MessageKeyRef) error
	ClearChat(ctx context.Context, chatJID string, keepStarred bool, last *model.MessageKeyRef) error
	DeleteChat(ctx context.Context, chatJID string, last *model.MessageKeyRef) error
	SetDisappearing(ctx context.Context, chatJID string, seconds uint32) error
	StarMessage(ctx context.Context, chatJID, senderJID, messageID string, fromMe, starred bool) error
	DeleteMessageForMe(ctx context.Context, chatJID, senderJID, messageID string, fromMe bool, ts int64) error
}

// Driver opens per-session WhatsApp Web clients and resets unlinked device stores.
type Driver interface {
	Open(ctx context.Context, sessionID, storageDir string, props model.DeviceProps, onEvent func(Event)) (SessionClient, error)
	ResetDevice(ctx context.Context, storageDir string) error
}

// WhatsmeowDriver implements Driver using go.mau.fi/whatsmeow and per-session modernc.org/sqlite stores.
type WhatsmeowDriver struct{}

// NewWhatsmeowDriver constructs the production whatsmeow Driver.
func NewWhatsmeowDriver() *WhatsmeowDriver {
	return &WhatsmeowDriver{}
}

// Open opens <storageDir>/store.db and constructs a configured whatsmeow client.
func (d *WhatsmeowDriver) Open(ctx context.Context, _ string, storageDir string, props model.DeviceProps, onEvent func(Event)) (SessionClient, error) {
	if err := os.MkdirAll(storageDir, 0o750); err != nil {
		return nil, fmt.Errorf("create session dir: %w", err)
	}
	dbPath := filepath.Join(storageDir, "store.db")
	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)", dbPath)

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open session sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)

	container := sqlstore.NewWithDB(db, "sqlite", waLog.Noop)
	if err := container.Upgrade(ctx); err != nil {
		if strings.Contains(err.Error(), "already exists") {
			_ = db.Close()
			if recErr := backupCorruptStoreDB(dbPath); recErr == nil {
				if db, err = sql.Open("sqlite", dsn); err == nil {
					db.SetMaxOpenConns(1)
					container = sqlstore.NewWithDB(db, "sqlite", waLog.Noop)
					err = container.Upgrade(ctx)
				}
			}
		}
		if err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("upgrade whatsmeow sqlstore: %w", err)
		}
	}

	device, err := container.GetFirstDevice(ctx)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("get first device: %w", err)
	}

	applyDeviceProps(props)

	client := whatsmeow.NewClient(device, waLog.Noop)
	client.EnableAutoReconnect = true
	client.InitialAutoReconnect = true

	wc := &whatsmeowClient{
		db:        db,
		container: container,
		client:    client,
		onEvent:   onEvent,
	}
	wc.installHandler()
	return wc, nil
}

// ResetDevice deletes the stored device identity from <storageDir>/store.db while keeping the directory.
func (d *WhatsmeowDriver) ResetDevice(ctx context.Context, storageDir string) error {
	dbPath := filepath.Join(storageDir, "store.db")
	if _, err := os.Stat(dbPath); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)

	container := sqlstore.NewWithDB(db, "sqlite", waLog.Noop)
	device, err := container.GetFirstDevice(ctx)
	if err != nil || device == nil || device.ID == nil {
		return nil
	}
	return device.Delete(ctx)
}

var devicePropsMu sync.Mutex

func applyDeviceProps(props model.DeviceProps) {
	devicePropsMu.Lock()
	defer devicePropsMu.Unlock()
	if props.OS != "" {
		osName := props.OS
		store.DeviceProps.Os = &osName
	}
	pt := mapPlatformType(props.Platform)
	store.DeviceProps.PlatformType = &pt
	if v := parseAppVersion(props.Version); v != nil {
		store.DeviceProps.Version = v
	}
}

type whatsmeowClient struct {
	db        *sql.DB
	container *sqlstore.Container
	client    *whatsmeow.Client
	onEvent   func(Event)

	handlerID    uint32
	closed       atomic.Bool
	lastDataMs   atomic.Uint64
	framesRecv   atomic.Uint64
	messagesRecv atomic.Uint64
	reconnects   atomic.Uint64
}

func (w *whatsmeowClient) installHandler() {
	w.handlerID = w.client.AddEventHandler(func(raw any) {
		w.lastDataMs.Store(uint64(time.Now().UnixMilli()))
		w.framesRecv.Add(1)
		if w.onEvent == nil {
			return
		}
		switch evt := raw.(type) {
		case *events.Connected:
			var phone, push, devJID, lid string
			if w.client.Store != nil {
				if w.client.Store.ID != nil {
					phone = w.client.Store.ID.User
					devJID = w.client.Store.ID.String()
				}
				if !w.client.Store.LID.IsEmpty() {
					lid = w.client.Store.LID.String()
				}
				push = w.client.Store.PushName
			}
			w.onEvent(Event{
				Kind:      EventConnected,
				Phone:     phone,
				PushName:  push,
				DeviceJID: devJID,
				LID:       lid,
			})
		case *events.Disconnected:
			w.onEvent(Event{Kind: EventDisconnected})
		case *events.LoggedOut:
			locked := evt.Reason == events.ConnectFailureMainDeviceGone
			w.onEvent(Event{
				Kind:            EventLoggedOut,
				Reason:          evt.Reason.String(),
				IsAccountLocked: locked,
			})
		case *events.OfflineSyncCompleted:
			w.onEvent(Event{Kind: EventOfflineSyncCompleted})
		case *events.ClientOutdated:
			w.onEvent(Event{Kind: EventClientOutdated})
		case *events.Message:
			w.messagesRecv.Add(1)
			msgData := normalizeInboundMessage(context.Background(), w.client, evt)
			storeMsg := normalizeStoreMessage(context.Background(), w.client, evt)
			w.onEvent(Event{
				Kind:     EventMessage,
				Message:  msgData,
				StoreMsg: storeMsg,
				Offline:  evt.Info.Timestamp.Before(time.Now().Add(-30 * time.Second)),
			})
		case *events.Receipt:
			if r := normalizeReceipt(evt); r != nil {
				w.onEvent(Event{Kind: EventReceipt, Receipt: r})
			}
		case *events.UndecryptableMessage:
			if u := normalizeUndecryptable(evt); u != nil {
				w.onEvent(Event{Kind: EventUndecryptable, Undecryptable: u})
			}
		case *events.HistorySync:
			if hs := normalizeHistorySync(context.Background(), w.client, evt); hs != nil {
				w.onEvent(Event{Kind: EventHistorySync, HistorySync: hs})
			}
		case *events.Contact:
			if c := normalizeContact(evt); c != nil {
				w.onEvent(Event{Kind: EventContactUpdate, ContactUpdate: c})
			}
			w.onEvent(Event{Kind: EventContactSync, ContactSync: contactSyncFromContact(evt)})
		case *events.PushName:
			if c := normalizePushName(evt); c != nil {
				w.onEvent(Event{Kind: EventContactUpdate, ContactUpdate: c})
			}
			if cs := contactSyncFromPushName(evt); cs != nil {
				w.onEvent(Event{Kind: EventContactSync, ContactSync: cs})
			}
		case *events.BusinessName:
			if c := normalizeBusinessName(evt); c != nil {
				w.onEvent(Event{Kind: EventContactUpdate, ContactUpdate: c})
			}
			if cs := contactSyncFromBusinessName(evt); cs != nil {
				w.onEvent(Event{Kind: EventContactSync, ContactSync: cs})
			}
		case *events.Presence:
			if rtEvt := normalizePresence(evt); rtEvt != nil {
				w.onEvent(Event{Kind: EventPresence, Realtime: rtEvt})
			}
		case *events.ChatPresence:
			if rtEvt := normalizeChatPresence(evt); rtEvt != nil {
				w.onEvent(Event{Kind: EventChatPresence, Realtime: rtEvt})
			}
		case *events.Picture:
			if rtEvt := normalizePicture(evt); rtEvt != nil {
				w.onEvent(Event{Kind: EventPicture, Realtime: rtEvt})
			}
		case *events.GroupInfo:
			if gn := normalizeGroupInfo(evt); gn != nil {
				w.onEvent(Event{Kind: EventGroupUpdate, GroupNotice: gn})
			}
		case *events.Pin:
			if evt.Action != nil {
				w.onEvent(Event{
					Kind: EventChatSync,
					ChatSync: &ChatSyncEvent{
						Kind: ChatSyncPin, ChatJID: evt.JID.String(),
						Flag: evt.Action.GetPinned(), Timestamp: evt.Timestamp.Unix(),
					},
				})
			}
		case *events.Mute:
			if evt.Action != nil {
				var until *int64
				if evt.Action.GetMuted() {
					v := evt.Action.GetMuteEndTimestamp()
					if v > 0 {
						sec := v / 1000
						until = &sec
					} else {
						neg := int64(-1)
						until = &neg
					}
				}
				w.onEvent(Event{
					Kind: EventChatSync,
					ChatSync: &ChatSyncEvent{
						Kind: ChatSyncMute, ChatJID: evt.JID.String(),
						Flag: evt.Action.GetMuted(), Until: until,
					},
				})
			}
		case *events.Archive:
			if evt.Action != nil {
				w.onEvent(Event{
					Kind: EventChatSync,
					ChatSync: &ChatSyncEvent{
						Kind: ChatSyncArchive, ChatJID: evt.JID.String(),
						Flag: evt.Action.GetArchived(),
					},
				})
			}
		case *events.MarkChatAsRead:
			if evt.Action != nil {
				w.onEvent(Event{
					Kind: EventChatSync,
					ChatSync: &ChatSyncEvent{
						Kind: ChatSyncMarkRead, ChatJID: evt.JID.String(),
						Flag: evt.Action.GetRead(),
					},
				})
			}
		case *events.ClearChat:
			w.onEvent(Event{
				Kind: EventChatSync,
				ChatSync: &ChatSyncEvent{
					Kind: ChatSyncClear, ChatJID: evt.JID.String(),
				},
			})
		case *events.DeleteChat:
			w.onEvent(Event{
				Kind: EventChatSync,
				ChatSync: &ChatSyncEvent{
					Kind: ChatSyncDelete, ChatJID: evt.JID.String(),
				},
			})
		case *events.Star:
			if evt.Action != nil {
				w.onEvent(Event{
					Kind: EventChatSync,
					ChatSync: &ChatSyncEvent{
						Kind: ChatSyncStar, ChatJID: evt.ChatJID.String(),
						MessageID: evt.MessageID, Flag: evt.Action.GetStarred(),
					},
				})
			}
		case *events.DeleteForMe:
			w.onEvent(Event{
				Kind: EventChatSync,
				ChatSync: &ChatSyncEvent{
					Kind: ChatSyncDeleteForMe, ChatJID: evt.ChatJID.String(),
					MessageID: evt.MessageID,
				},
			})
		case *events.CallOffer:
			w.onEvent(Event{
				Kind: EventIncomingCall,
				Call: callEventFromMeta(evt.BasicCallMeta, evt.RemotePlatform, evt.RemoteVersion, "offer", ""),
			})
		case *events.CallAccept:
			w.onEvent(Event{
				Kind: EventIncomingCall,
				Call: callEventFromMeta(evt.BasicCallMeta, evt.RemotePlatform, evt.RemoteVersion, "accept", ""),
			})
		case *events.CallTerminate:
			w.onEvent(Event{
				Kind: EventIncomingCall,
				Call: callEventFromMeta(evt.BasicCallMeta, "", "", "terminate", evt.Reason),
			})
		case *events.CallReject:
			w.onEvent(Event{
				Kind: EventIncomingCall,
				Call: callEventFromMeta(evt.BasicCallMeta, "", "", "reject", ""),
			})
		}
	})
}

func callEventFromMeta(meta types.BasicCallMeta, platform, version, action, reason string) *model.IncomingCallEvent {
	ev := &model.IncomingCallEvent{
		From:        meta.From.String(),
		CallID:      meta.CallID,
		CallCreator: meta.CallCreator.String(),
		Timestamp:   meta.Timestamp.UTC().Unix(),
		Action:      action,
	}
	if !meta.GroupJID.IsEmpty() {
		g := meta.GroupJID.String()
		ev.GroupJID = &g
	}
	if platform != "" {
		p := platform
		ev.Platform = &p
	}
	if version != "" {
		v := version
		ev.Version = &v
	}
	if reason != "" {
		r := reason
		ev.Reason = &r
	}
	return ev
}

func (w *whatsmeowClient) Connect(ctx context.Context) error {
	if w.client.Store.ID == nil {
		qrChan, err := w.client.GetQRChannel(ctx)
		if err != nil {
			return fmt.Errorf("get qr channel: %w", err)
		}
		go w.pumpQR(ctx, qrChan)
	}
	if err := w.client.Connect(); err != nil {
		return fmt.Errorf("whatsmeow connect: %w", err)
	}
	return nil
}

func (w *whatsmeowClient) pumpQR(ctx context.Context, ch <-chan whatsmeow.QRChannelItem) {
	for {
		select {
		case <-ctx.Done():
			return
		case item, ok := <-ch:
			if !ok {
				return
			}
			if item.Event == "code" && w.onEvent != nil {
				w.onEvent(Event{
					Kind:    EventQRCode,
					QRCode:  item.Code,
					Timeout: item.Timeout,
				})
			}
		}
	}
}

func (w *whatsmeowClient) PairPhone(ctx context.Context, phone string, showPush bool, props model.DeviceProps) (string, error) {
	digits := model.NormalizePhoneDigits(phone)
	if digits == "" {
		return "", &model.InvalidJIDError{Raw: phone}
	}
	if !w.client.IsConnected() {
		if err := w.Connect(ctx); err != nil {
			return "", err
		}
		// Give the login websocket a brief moment to complete handshake before PairPhone.
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(1200 * time.Millisecond):
		}
	}
	ct, displayName := mapPairClientType(props.Platform)
	code, err := w.client.PairPhone(ctx, digits, showPush, ct, displayName)
	if err != nil {
		return "", err
	}
	if w.onEvent != nil {
		w.onEvent(Event{
			Kind:    EventPairCode,
			QRCode:  code,
			Timeout: 180 * time.Second,
		})
	}
	return code, nil
}

func (w *whatsmeowClient) Disconnect() {
	w.client.Disconnect()
}

func (w *whatsmeowClient) Logout(ctx context.Context) error {
	return w.client.Logout(ctx)
}

func (w *whatsmeowClient) Close() error {
	if !w.closed.CompareAndSwap(false, true) {
		return nil
	}
	if w.handlerID != 0 {
		w.client.RemoveEventHandler(w.handlerID)
	}
	w.client.Disconnect()
	if w.db != nil {
		return w.db.Close()
	}
	return nil
}

func (w *whatsmeowClient) IsSocketConnected() bool {
	return w.client.IsConnected()
}

func (w *whatsmeowClient) IsLoggedIn() bool {
	return w.client.IsLoggedIn()
}

func (w *whatsmeowClient) IsLinked() bool {
	return w.client.Store != nil && w.client.Store.ID != nil
}

func (w *whatsmeowClient) SetAutoReconnect(enabled bool) {
	w.client.EnableAutoReconnect = enabled
}

func (w *whatsmeowClient) DeviceInfo() model.DeviceInfo {
	if w.client.Store == nil {
		return model.DeviceInfo{}
	}
	var pn, lid, push *string
	var devID *uint32
	if w.client.Store.ID != nil {
		s := w.client.Store.ID.String()
		pn = &s
		d := uint32(w.client.Store.ID.Device)
		devID = &d
	}
	if !w.client.Store.LID.IsEmpty() {
		s := w.client.Store.LID.String()
		lid = &s
	}
	if w.client.Store.PushName != "" {
		s := w.client.Store.PushName
		push = &s
	}
	return model.DeviceInfo{
		DeviceID:    devID,
		PhoneNumber: pn,
		LID:         lid,
		PushName:    push,
	}
}

func (w *whatsmeowClient) Stats() ClientStats {
	return ClientStats{
		LastDataReceivedMs: w.lastDataMs.Load(),
		FramesReceived:     w.framesRecv.Load(),
		MessagesReceived:   w.messagesRecv.Load(),
		Reconnects:         w.reconnects.Load(),
		ReconnectErrors:    uint32(w.client.AutoReconnectErrors),
	}
}

func (w *whatsmeowClient) ResolveLID(ctx context.Context, raw string) string {
	jid, err := types.ParseJID(raw)
	if err != nil || jid.Server != types.DefaultUserServer {
		return raw
	}
	if w.client.Store != nil && w.client.Store.LIDs != nil {
		if lid, err := w.client.Store.LIDs.GetLIDForPN(ctx, jid); err == nil && !lid.IsEmpty() {
			return lid.String()
		}
	}
	return raw
}

func backupCorruptStoreDB(dbPath string) error {
	if err := os.Rename(dbPath, dbPath+".bak"); err != nil {
		return err
	}
	_ = os.Remove(dbPath + "-wal")
	_ = os.Remove(dbPath + "-shm")
	return nil
}
