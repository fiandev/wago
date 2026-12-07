package model

import "time"

// MediaPointer holds encrypted media metadata for /media/download.
type MediaPointer struct {
	Kind          string  `json:"kind,omitempty"`
	DirectPath    *string `json:"direct_path,omitempty"`
	MediaKey      *string `json:"media_key,omitempty"`
	FileSHA256    *string `json:"file_sha256,omitempty"`
	FileEncSHA256 *string `json:"file_enc_sha256,omitempty"`
	FileLength    *uint64 `json:"file_length,omitempty"`
	MediaType     *string `json:"media_type,omitempty"`
	Mimetype      *string `json:"mimetype,omitempty"`
	Width         *uint32 `json:"width,omitempty"`
	Height        *uint32 `json:"height,omitempty"`
}

// LocationPayload holds coordinates and optional metadata for location messages.
type LocationPayload struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Name      *string `json:"name,omitempty"`
	Address   *string `json:"address,omitempty"`
}

// MessageEventData matches the flat 24-field Rust inbound message webhook payload.
type MessageEventData struct {
	From            string           `json:"from"`
	FromPhone       *string          `json:"from_phone"`
	Chat            string           `json:"chat"`
	ChatPhone       *string          `json:"chat_phone"`
	QuotedMessageID *string          `json:"quoted_message_id"`
	QuotedSenderJID *string          `json:"quoted_sender_jid"`
	MessageID       string           `json:"message_id"`
	Timestamp       int64            `json:"timestamp"`
	IsFromMe        bool             `json:"is_from_me"`
	PushName        *string          `json:"push_name"`
	VerifiedName    *string          `json:"verified_name"`
	Type            string           `json:"type"`
	MediaType       *string          `json:"media_type"`
	MessageType     string           `json:"message_type"`
	Text            *string          `json:"text"`
	Caption         *string          `json:"caption"`
	MediaMimetype   *string          `json:"media_mimetype"`
	Media           *MediaPointer    `json:"media"`
	Location        *LocationPayload `json:"location"`
	SelectedID      *string          `json:"selected_id"`
	SelectedText    *string          `json:"selected_text"`
	NativeFlow      any              `json:"native_flow"`
	IsGroup         bool             `json:"is_group"`
	Participant     *string          `json:"participant"`
}

// MessageResponse represents an immediate message send result.
type MessageResponse struct {
	MessageID string `json:"message_id"`
	Timestamp int64  `json:"timestamp"`
	To        string `json:"to"`
}

// SendResponse is the unified response returned by every send endpoint.
type SendResponse struct {
	Status     string     `json:"status"`
	MessageID  *string    `json:"message_id,omitempty"`
	Timestamp  *int64     `json:"timestamp,omitempty"`
	To         *string    `json:"to,omitempty"`
	ScheduleID *string    `json:"schedule_id,omitempty"`
	SendAt     *time.Time `json:"send_at,omitempty"`
}

// FakeReplyConfig crafts a fictional quoted ContextInfo for outbound messages.
type FakeReplyConfig struct {
	Type        string  `json:"type"`
	Title       *string `json:"title,omitempty"`
	Body        *string `json:"body,omitempty"`
	Participant *string `json:"participant,omitempty"`
	StanzaID    *string `json:"stanza_id,omitempty"`
}

// ContactPhone holds one phone entry in a vCard contact.
type ContactPhone struct {
	Number    string `json:"number"`
	PhoneType string `json:"phone_type,omitempty"`
}

// ContactCard describes a vCard contact for send_contact.
type ContactCard struct {
	DisplayName  string         `json:"display_name"`
	Phones       []ContactPhone `json:"phones"`
	Organization *string        `json:"organization,omitempty"`
}

// SendTextParams carries normalized parameters for sending a text message.
type SendTextParams struct {
	Text        string
	ReplyTo     *string
	ReplyChat   *string
	Mentions    []string
	FakeReply   *FakeReplyConfig
	LinkPreview bool
}

// SendLocationParams carries parameters for sending a location message.
type SendLocationParams struct {
	Latitude  float64
	Longitude float64
	Name      *string
	Address   *string
	ReplyTo   *string
}

// SendContactParams carries parameters for sending a contact card.
type SendContactParams struct {
	Contact ContactCard
	ReplyTo *string
}

// SendPollParams carries parameters for sending a poll creation message.
type SendPollParams struct {
	Question        string
	Options         []string
	SelectableCount int
}
