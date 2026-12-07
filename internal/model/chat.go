package model

// ChatStateType is the typing/recording presence state sent to a chat.
type ChatStateType string

const (
	ChatStateComposing ChatStateType = "composing"
	ChatStateRecording ChatStateType = "recording"
	ChatStatePaused    ChatStateType = "paused"
)

// MessageKeyRef identifies a stored message for WhatsApp app-state mutations.
type MessageKeyRef struct {
	ChatJID   string
	SenderJID string
	MessageID string
	FromMe    bool
	Timestamp int64
}

// ChatSummary matches the OpenAPI ChatSummary schema.
type ChatSummary struct {
	JID                 string  `json:"jid"`
	Name                *string `json:"name"`
	LastMessageAt       *int64  `json:"last_message_at"`
	LastMessagePreview  *string `json:"last_message_preview"`
	LastMessageKind     *string `json:"last_message_kind"`
	UnreadCount         int32   `json:"unread_count"`
	Pinned              bool    `json:"pinned"`
	MutedUntil          *int64  `json:"muted_until"`
	Archived            bool    `json:"archived"`
	EphemeralExpiration *int32  `json:"ephemeral_expiration" minimum:"0"`
}

// StarredMessage matches the OpenAPI StarredMessage schema.
type StarredMessage struct {
	ChatJID   string  `json:"chat_jid"`
	MessageID string  `json:"message_id"`
	SenderJID string  `json:"sender_jid"`
	FromMe    bool    `json:"from_me"`
	Timestamp int64   `json:"timestamp"`
	Kind      string  `json:"kind"`
	Text      *string `json:"text"`
}
