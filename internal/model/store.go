package model

import "encoding/json"

// MessageStatus represents the delivery/read state of a stored message (WhatsApp WebMessageInfo.Status scale).
type MessageStatus int32

const (
	MessageStatusError     MessageStatus = 0
	MessageStatusPending   MessageStatus = 1
	MessageStatusServerAck MessageStatus = 2
	MessageStatusDelivered MessageStatus = 3
	MessageStatusRead      MessageStatus = 4
	MessageStatusPlayed    MessageStatus = 5
)

// WireChat is the JSON representation of a chat row returned by /store/chats.
type WireChat struct {
	JID                 string  `json:"jid"`
	Name                *string `json:"name"`
	LastMessageAtMs     *int64  `json:"last_message_at_ms"`
	LastMessagePreview  *string `json:"last_message_preview"`
	LastMessageKind     *string `json:"last_message_kind"`
	UnreadCount         int32   `json:"unread_count"`
	PinnedAtMs          *int64  `json:"pinned_at_ms"`
	MutedUntilMs        *int64  `json:"muted_until_ms"`
	Archived            bool    `json:"archived"`
	EphemeralExpiration *uint32 `json:"ephemeral_expiration"`
}

// WireMessage is the JSON representation of a message row returned by /store/... endpoints.
type WireMessage struct {
	ChatJID     string  `json:"chat_jid"`
	ID          string  `json:"id"`
	SenderJID   string  `json:"sender_jid"`
	FromMe      bool    `json:"from_me"`
	TimestampMs int64   `json:"timestamp_ms"`
	Kind        string  `json:"kind"`
	Text        *string `json:"text"`
	Proto       *string `json:"proto"`
	Status      int32   `json:"status"`
	Starred     bool    `json:"starred"`
	EditedAtMs  *int64  `json:"edited_at_ms"`
	Revoked     bool    `json:"revoked"`
	Seq         int64   `json:"seq"`
}

// WireReaction is the JSON representation of a reaction row.
type WireReaction struct {
	SenderJID   string `json:"sender_jid"`
	Emoji       string `json:"emoji"`
	TimestampMs int64  `json:"timestamp_ms"`
}

// WireReceipt is the JSON representation of a per-user receipt row.
type WireReceipt struct {
	UserJID     string `json:"user_jid"`
	Status      int32  `json:"status"`
	TimestampMs int64  `json:"timestamp_ms"`
}

// WireContact is the JSON representation of a stored contact row.
type WireContact struct {
	JID          string  `json:"jid"`
	PushName     *string `json:"push_name"`
	FullName     *string `json:"full_name"`
	FirstName    *string `json:"first_name"`
	BusinessName *string `json:"business_name"`
}

// WireEvent is a tagged real-time event emitted by GET /store/events SSE.
type WireEvent struct {
	Type       string `json:"type"`
	Chat       string `json:"chat,omitempty"`
	JID        string `json:"jid,omitempty"`
	Available  *bool  `json:"available,omitempty"`
	LastSeenMs *int64 `json:"last_seen_ms,omitempty"`
	Sender     string `json:"sender,omitempty"`
	Group      *bool  `json:"group,omitempty"`
	State      string `json:"state,omitempty"`
	Audio      *bool  `json:"audio,omitempty"`
}

// MarshalJSON formats WireEvent matching the Rust tagged enum wire representation.
func (e WireEvent) MarshalJSON() ([]byte, error) {
	switch e.Type {
	case "chats", "contacts":
		return json.Marshal(struct {
			Type string `json:"type"`
		}{Type: e.Type})
	case "messages":
		return json.Marshal(struct {
			Type string `json:"type"`
			Chat string `json:"chat"`
		}{Type: e.Type, Chat: e.Chat})
	case "presence":
		avail := false
		if e.Available != nil {
			avail = *e.Available
		}
		return json.Marshal(struct {
			Type       string `json:"type"`
			JID        string `json:"jid"`
			Available  bool   `json:"available"`
			LastSeenMs *int64 `json:"last_seen_ms"`
		}{Type: e.Type, JID: e.JID, Available: avail, LastSeenMs: e.LastSeenMs})
	case "typing":
		grp := false
		if e.Group != nil {
			grp = *e.Group
		}
		aud := false
		if e.Audio != nil {
			aud = *e.Audio
		}
		return json.Marshal(struct {
			Type   string `json:"type"`
			Chat   string `json:"chat"`
			Sender string `json:"sender"`
			Group  bool   `json:"group"`
			State  string `json:"state"`
			Audio  bool   `json:"audio"`
		}{Type: e.Type, Chat: e.Chat, Sender: e.Sender, Group: grp, State: e.State, Audio: aud})
	case "picture":
		return json.Marshal(struct {
			Type string `json:"type"`
			JID  string `json:"jid"`
		}{Type: e.Type, JID: e.JID})
	default:
		type raw WireEvent
		return json.Marshal(raw(e))
	}
}

// StoreMessageOp classifies how an inbound message mutates the chat store.
type StoreMessageOp string

const (
	StoreOpStore  StoreMessageOp = "store"
	StoreOpReact  StoreMessageOp = "reaction"
	StoreOpEdit   StoreMessageOp = "edit"
	StoreOpRevoke StoreMessageOp = "revoke"
	StoreOpIgnore StoreMessageOp = "ignore"
)

// PollCreationData holds decoded poll creation metadata.
type PollCreationData struct {
	Question        string
	Options         []string
	SelectableCount uint32
	Secret          []byte
}

// StorePollVoteData holds a decrypted or raw poll vote update.
type StorePollVoteData struct {
	PollMsgID      string
	VoterJID       string
	SelectedHashes [][]byte
	SenderTsMs     int64
}

// StoreMessageInput carries normalized chat-store materialization data for one message.
type StoreMessageInput struct {
	Op                StoreMessageOp
	ChatJID           string
	MessageID         string
	SenderJID         string
	SenderAltJID      string
	FromMe            bool
	TimestampMs       int64
	Kind              string
	Text              *string
	ProtoBytes        []byte
	Status            MessageStatus
	Starred           bool
	PushName          string
	BusinessName      string
	TargetID          string
	TargetFromMe      bool
	TargetParticipant *string
	ReactionEmoji     string
	PollCreation      *PollCreationData
	PollVote          *StorePollVoteData
}

// StoreReceiptEvent carries a normalized delivery/read/played receipt.
type StoreReceiptEvent struct {
	ChatJID     string
	SenderJID   string
	MessageIDs  []string
	Status      MessageStatus
	ReadSelf    bool
	TimestampMs int64
}

// StoreContactEvent carries a contact name, push name, or business name update.
type StoreContactEvent struct {
	JID          string
	AltJID       string
	PushName     *string
	FullName     *string
	FirstName    *string
	BusinessName *string
}

// StoreUndecryptableEvent carries an undecryptable or unavailable message placeholder.
type StoreUndecryptableEvent struct {
	ChatJID     string
	MessageID   string
	SenderJID   string
	FromMe      bool
	TimestampMs int64
	Kind        string
}

// StoreHistoryConversation carries one conversation from a history sync payload.
type StoreHistoryConversation struct {
	ChatJID             string
	Name                *string
	LastMessageTsMs     int64
	UnreadCount         int32
	PinnedAtMs          *int64
	MutedUntilMs        *int64
	Archived            bool
	EphemeralExpiration *uint32
	Messages            []StoreMessageInput
	ExtraReactions      []StoreHistoryReaction
}

// StoreHistoryReaction carries an embedded reaction from a WebMessageInfo in history sync.
type StoreHistoryReaction struct {
	MsgID       string
	SenderJID   string
	Emoji       string
	TimestampMs int64
}

// StoreHistorySyncEvent carries normalized conversations and push names from HistorySync.
type StoreHistorySyncEvent struct {
	Conversations []StoreHistoryConversation
	PushNames     []StoreContactEvent
}

// StoreGroupNoticeEvent carries a group update notice for insertion as a system message.
type StoreGroupNoticeEvent struct {
	ChatJID     string
	MessageID   string
	SenderJID   string
	Text        string
	TimestampMs int64
}

// PollVoteRequest matches the OpenAPI PollVoteRequest schema.
type PollVoteRequest struct {
	Options []string `json:"options"`
}

// PollOptionTally matches the OpenAPI PollOptionTally schema.
type PollOptionTally struct {
	Name   string   `json:"name"`
	Voters []string `json:"voters"`
}

// PollResultsResponse matches the OpenAPI PollResultsResponse schema.
type PollResultsResponse struct {
	Question        string            `json:"question"`
	SelectableCount uint32            `json:"selectable_count"`
	Options         []PollOptionTally `json:"options"`
	MyVotes         []string          `json:"my_votes"`
}

// PollVoteResponse matches the OpenAPI PollVoteResponse schema.
type PollVoteResponse struct {
	MessageID string `json:"message_id"`
}

// SendPollVoteParams holds parameters for sending an encrypted poll vote.
type SendPollVoteParams struct {
	ChatJID        string
	CreatorJID     string
	PollMsgID      string
	CreatorIsMe    bool
	Options        []string
	FallbackSecret []byte
}

// SendPollVoteResult holds the sent vote metadata returned by PollsClient.
type SendPollVoteResult struct {
	MessageID      string
	VoterJID       string
	SelectedHashes [][]byte
	ProtoBytes     []byte
	SenderTsMs     int64
}

// DecryptPollVoteParams holds ciphertext inputs for decrypting a stored poll update message.
type DecryptPollVoteParams struct {
	ChatJID        string
	CreatorJID     string
	PollMsgID      string
	VoterJID       string
	CreatorIsMe    bool
	FallbackSecret []byte
	ProtoBytes     []byte
}
