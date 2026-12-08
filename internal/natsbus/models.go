package natsbus

import (
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/fiandev/wago/internal/model"
)

// Config holds NATS JetStream connection and stream retention settings.
type Config struct {
	URL              string
	EventsStream     string
	SendStream       string
	EventsMaxAgeDays int
	SendMaxAgeDays   int
	Token            string
	CredsFile        string
}

// LogValue implements slog.LogValuer so Token is never emitted to structured logs.
func (c Config) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("url", c.URL),
		slog.String("events_stream", c.EventsStream),
		slog.String("send_stream", c.SendStream),
		slog.Int("events_max_age_days", c.EventsMaxAgeDays),
		slog.Int("send_max_age_days", c.SendMaxAgeDays),
		slog.Bool("has_token", c.Token != ""),
		slog.Bool("has_creds_file", c.CredsFile != ""),
	)
}

// StreamInfo matches the OpenAPI NatsStreamInfo schema.
type StreamInfo struct {
	Name          string `json:"name"`
	Messages      uint64 `json:"messages"`
	Bytes         uint64 `json:"bytes"`
	ConsumerCount int    `json:"consumer_count"`
	FirstSeq      uint64 `json:"first_seq"`
	LastSeq       uint64 `json:"last_seq"`
}

// StatusResponse matches the OpenAPI NatsStatusResponse schema.
type StatusResponse struct {
	Enabled      bool        `json:"enabled"`
	Connected    bool        `json:"connected"`
	URL          *string     `json:"url"`
	EventsStream *StreamInfo `json:"events_stream"`
	SendStream   *StreamInfo `json:"send_stream"`
}

// DisabledStatus returns the NatsStatusResponse reported when NATS is disabled.
func DisabledStatus() StatusResponse {
	return StatusResponse{
		Enabled:   false,
		Connected: false,
	}
}

// SendResult is published to wa.events.{session_id}.send_result after processing
// an outbound command from wa.send.{session_id}.
type SendResult struct {
	RequestID *string `json:"request_id"`
	Success   bool    `json:"success"`
	MessageID *string `json:"message_id"`
	Error     *string `json:"error"`
	Timestamp int64   `json:"timestamp"`
}

// OutboundCommand represents a decoded outbound command from wa.send.{session_id}.
type OutboundCommand struct {
	Type            string                       `json:"type"`
	RequestID       *string                      `json:"request_id,omitempty"`
	To              string                       `json:"to,omitempty"`
	Text            string                       `json:"text,omitempty"`
	ReplyTo         *string                      `json:"reply_to,omitempty"`
	LinkPreview     *bool                        `json:"link_preview,omitempty"`
	Image           *model.MediaData             `json:"image,omitempty"`
	Video           *model.MediaData             `json:"video,omitempty"`
	Audio           *model.MediaData             `json:"audio,omitempty"`
	Document        *model.MediaData             `json:"document,omitempty"`
	Sticker         *model.MediaData             `json:"sticker,omitempty"`
	Caption         *string                      `json:"caption,omitempty"`
	PTT             bool                         `json:"ptt,omitempty"`
	Filename        string                       `json:"filename,omitempty"`
	Pack            *string                      `json:"pack,omitempty"`
	PackName        *string                      `json:"pack_name,omitempty"`
	Packname        *string                      `json:"packname,omitempty"`
	Author          *string                      `json:"author,omitempty"`
	Publisher       *string                      `json:"publisher,omitempty"`
	PackID          *string                      `json:"pack_id,omitempty"`
	ID              *string                      `json:"id,omitempty"`
	Emojis          []string                     `json:"emojis,omitempty"`
	Categories      []string                     `json:"categories,omitempty"`
	Latitude        float64                      `json:"latitude,omitempty"`
	Longitude       float64                      `json:"longitude,omitempty"`
	Name            string                       `json:"name,omitempty"`
	Address         *string                      `json:"address,omitempty"`
	Contact         *model.ContactCard           `json:"contact,omitempty"`
	MessageID       string                       `json:"message_id,omitempty"`
	Emoji           string                       `json:"emoji,omitempty"`
	Options         []string                     `json:"options,omitempty"`
	SelectableCount int                          `json:"selectable_count,omitempty"`
	ContentText     string                       `json:"content_text,omitempty"`
	Footer          *string                      `json:"footer,omitempty"`
	Buttons         []model.ButtonItem           `json:"-"`
	HeaderText      *string                      `json:"header_text,omitempty"`
	Title           string                       `json:"title,omitempty"`
	Description     string                       `json:"description,omitempty"`
	ButtonText      string                       `json:"button_text,omitempty"`
	Sections        []model.ListSection          `json:"sections,omitempty"`
	BodyText        string                       `json:"body_text,omitempty"`
	FooterText      *string                      `json:"footer_text,omitempty"`
	NativeButtons   []model.NativeFlowButtonItem `json:"-"`
	OriginalSender  *string                      `json:"original_sender,omitempty"`
	ChatJID         string                       `json:"chat_jid,omitempty"`
	Sender          *string                      `json:"sender,omitempty"`
	MessageIDs      []string                     `json:"message_ids,omitempty"`
}

// DecodeOutboundCommand parses a JSON outbound command payload from wa.send.{session_id}.
func DecodeOutboundCommand(raw []byte) (*OutboundCommand, error) {
	var envelope struct {
		Type    string          `json:"type"`
		Buttons json.RawMessage `json:"buttons"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("invalid command JSON: %w", err)
	}
	if envelope.Type == "" {
		return nil, fmt.Errorf("missing command type")
	}

	var cmd OutboundCommand
	if err := json.Unmarshal(raw, &cmd); err != nil {
		return nil, fmt.Errorf("decode %s command: %w", envelope.Type, err)
	}

	switch cmd.Type {
	case "text", "image", "video", "audio", "document", "location", "contact",
		"reaction", "poll", "list", "revoke", "edit", "read":
	case "sticker":
		if cmd.Pack == nil {
			cmd.Pack = firstNonNil(cmd.PackName, cmd.Packname)
		}
		if cmd.Author == nil {
			cmd.Author = cmd.Publisher
		}
		if cmd.PackID == nil {
			cmd.PackID = cmd.ID
		}
		if len(cmd.Emojis) == 0 && len(cmd.Categories) > 0 {
			cmd.Emojis = cmd.Categories
		}
	case "buttons":
		if len(envelope.Buttons) > 0 {
			if err := json.Unmarshal(envelope.Buttons, &cmd.Buttons); err != nil {
				return nil, fmt.Errorf("decode buttons field: %w", err)
			}
		}
	case "interactive":
		if len(envelope.Buttons) > 0 {
			if err := json.Unmarshal(envelope.Buttons, &cmd.NativeButtons); err != nil {
				return nil, fmt.Errorf("decode interactive buttons field: %w", err)
			}
		}
	default:
		return nil, fmt.Errorf("unknown command type: %s", cmd.Type)
	}

	return &cmd, nil
}

func firstNonNil(vals ...*string) *string {
	for _, v := range vals {
		if v != nil {
			return v
		}
	}
	return nil
}
