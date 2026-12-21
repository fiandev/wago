package model

// SessionStatus represents the coarse connection state of a session.
type SessionStatus string

const (
	StatusDisconnected       SessionStatus = "disconnected"
	StatusConnecting         SessionStatus = "connecting"
	StatusWaitingForQR       SessionStatus = "waiting_for_qr"
	StatusWaitingForPairCode SessionStatus = "waiting_for_pair_code"
	StatusConnected          SessionStatus = "connected"
	StatusLoggedIn           SessionStatus = "logged_in"
)

// Provider constants for sessions.
const (
	ProviderWeb   = "whatsapp_web"
	ProviderCloud = "whatsapp_cloud"
)

// ParseSessionStatus converts a raw DB/string status into a SessionStatus.
func ParseSessionStatus(s string) SessionStatus {
	switch SessionStatus(s) {
	case StatusConnecting, StatusWaitingForQR, StatusWaitingForPairCode, StatusConnected, StatusLoggedIn:
		return SessionStatus(s)
	default:
		return StatusDisconnected
	}
}

// IsConnected reports whether the status represents an authenticated session.
func (s SessionStatus) IsConnected() bool {
	return s == StatusLoggedIn || s == StatusConnected
}

// IsConnecting reports whether the status represents an in-flight connection or pairing flow.
func (s SessionStatus) IsConnecting() bool {
	return s == StatusConnecting || s == StatusWaitingForQR || s == StatusWaitingForPairCode
}

// SessionInfo matches the OpenAPI SessionInfo schema.
type SessionInfo struct {
	ID                 string        `json:"id"`
	Name               *string       `json:"name"`
	PhoneNumber        *string       `json:"phone_number"`
	PushName           *string       `json:"push_name"`
	Status             SessionStatus `json:"status"`
	CreatedAt          int64         `json:"created_at"`
	UpdatedAt          int64         `json:"updated_at"`
	LastConnectedAt    *int64        `json:"last_connected_at"`
	IsLoggedIn         bool          `json:"is_logged_in"`
	Provider           string        `json:"provider"`
	CloudWabaID        *string       `json:"cloud_waba_id"`
	CloudPhoneNumberID *string       `json:"cloud_phone_number_id"`
	CloudBusinessID    *string       `json:"cloud_business_id"`
	CloudAppID         *string       `json:"cloud_app_id"`
}

// IsCloud reports whether this session uses the Meta WhatsApp Cloud API.
func (s SessionInfo) IsCloud() bool {
	return s.Provider == ProviderCloud
}

// DeviceProps holds optional first-pair device identity overrides.
type DeviceProps struct {
	OS       string
	Platform string
	Version  string
}

// DeviceInfo matches the OpenAPI DeviceInfo schema.
type DeviceInfo struct {
	DeviceID    *uint32 `json:"device_id"`
	PhoneNumber *string `json:"phone_number"`
	LID         *string `json:"lid"`
	PushName    *string `json:"push_name"`
}

// PairStatus holds in-memory pairing flow telemetry for /status.
type PairStatus struct {
	LastQRAt         *int64  `json:"last_qr_at"`
	LastPairCodeAt   *int64  `json:"last_pair_code_at"`
	PairCodeExpiresAt *int64 `json:"pair_code_expires_at"`
	LastError        *string `json:"last_error"`
	Attempts         uint32  `json:"attempts"`
}

// WebhookEvent identifies a subscribed webhook event name.
type WebhookEvent string

const (
	EventAll                  WebhookEvent = "all"
	EventMessage              WebhookEvent = "message"
	EventReceipt              WebhookEvent = "receipt"
	EventPresence             WebhookEvent = "presence"
	EventChatPresence         WebhookEvent = "chat_presence"
	EventGroupUpdate          WebhookEvent = "group_update"
	EventJoinedGroup          WebhookEvent = "joined_group"
	EventQRCode               WebhookEvent = "qr_code"
	EventPairCode             WebhookEvent = "pair_code"
	EventConnected            WebhookEvent = "connected"
	EventDisconnected         WebhookEvent = "disconnected"
	EventLoggedOut            WebhookEvent = "logged_out"
	EventAccountLocked        WebhookEvent = "account_locked"
	EventPictureUpdate        WebhookEvent = "picture_update"
	EventUserAboutUpdate      WebhookEvent = "user_about_update"
	EventPushNameUpdate       WebhookEvent = "push_name_update"
	EventContactUpdate        WebhookEvent = "contact_update"
	EventDeviceListUpdate     WebhookEvent = "device_list_update"
	EventPinUpdate            WebhookEvent = "pin_update"
	EventMuteUpdate           WebhookEvent = "mute_update"
	EventArchiveUpdate        WebhookEvent = "archive_update"
	EventMarkChatAsRead       WebhookEvent = "mark_chat_as_read"
	EventUndecryptableMessage WebhookEvent = "undecryptable_message"
	EventClientOutdated       WebhookEvent = "client_outdated"
	EventOfflineSyncPreview   WebhookEvent = "offline_sync_preview"
	EventOfflineSyncCompleted WebhookEvent = "offline_sync_completed"
	EventScheduledSent        WebhookEvent = "scheduled_sent"
	EventScheduledFailed      WebhookEvent = "scheduled_failed"
	EventBlastProgress        WebhookEvent = "blast_progress"
	EventBlastCompleted       WebhookEvent = "blast_completed"
	EventIncomingCall         WebhookEvent = "incoming_call"
	EventCallLogSync          WebhookEvent = "call_log_sync"
	EventStreamError          WebhookEvent = "stream_error"
	EventEncDecryptFailed     WebhookEvent = "enc_decrypt_failed"
)

// Matches reports whether this event subscription matches the emitted event name.
func (e WebhookEvent) Matches(event string) bool {
	return e == EventAll || string(e) == event
}

// WebhookConfig represents a registered webhook configuration for a session.
type WebhookConfig struct {
	ID      string         `json:"id"`
	URL     string         `json:"url"`
	Events  []WebhookEvent `json:"events"`
	Secret  *string        `json:"secret"`
	Enabled bool           `json:"enabled"`
}
