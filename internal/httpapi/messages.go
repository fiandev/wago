package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
)

// SendTextRequest matches the OpenAPI SendTextRequest schema.
type SendTextRequest struct {
	To          string                 `json:"to" required:"true"`
	Text        string                 `json:"text" required:"true"`
	ReplyTo     *string                `json:"reply_to,omitempty"`
	ReplyChat   *string                `json:"reply_chat,omitempty"`
	Mentions    []string               `json:"mentions,omitempty"`
	MentionAll  *bool                  `json:"mention_all,omitempty"`
	LinkPreview *bool                  `json:"link_preview,omitempty"`
	FakeReply   *model.FakeReplyConfig `json:"fake_reply,omitempty"`
	SendAt      *string                `json:"send_at,omitempty"`
}

// SendLocationRequest matches the OpenAPI SendLocationRequest schema.
type SendLocationRequest struct {
	To        string  `json:"to" required:"true"`
	Latitude  float64 `json:"latitude" required:"true"`
	Longitude float64 `json:"longitude" required:"true"`
	Name      *string `json:"name,omitempty"`
	Address   *string `json:"address,omitempty"`
	ReplyTo   *string `json:"reply_to,omitempty"`
	SendAt    *string `json:"send_at,omitempty"`
}

// SendContactRequest matches the OpenAPI SendContactRequest schema.
type SendContactRequest struct {
	To      string            `json:"to" required:"true"`
	Contact model.ContactCard `json:"contact" required:"true"`
	ReplyTo *string           `json:"reply_to,omitempty"`
	SendAt  *string           `json:"send_at,omitempty"`
}

// SendPollRequest matches the OpenAPI SendPollRequest schema.
type SendPollRequest struct {
	To              string   `json:"to" required:"true"`
	Name            string   `json:"name" required:"true"`
	Options         []string `json:"options" required:"true"`
	SelectableCount int      `json:"selectable_count,omitempty"`
	ReplyTo         *string  `json:"reply_to,omitempty"`
	SendAt          *string  `json:"send_at,omitempty"`
}

// EditMessageRequest matches the OpenAPI EditMessageRequest schema.
type EditMessageRequest struct {
	To        string `json:"to" required:"true"`
	MessageID string `json:"message_id" required:"true"`
	Text      string `json:"text" required:"true"`
}

// RevokeMessageRequest matches the OpenAPI RevokeMessageRequest schema.
// ChatJID is accepted as an alias for To.
type RevokeMessageRequest struct {
	To             string  `json:"to,omitempty"`
	ChatJID        string  `json:"chat_jid,omitempty"`
	MessageID      string  `json:"message_id" required:"true"`
	OriginalSender *string `json:"original_sender,omitempty"`
}

// SendReactionRequest matches the OpenAPI SendReactionRequest schema.
type SendReactionRequest struct {
	To        string `json:"to" required:"true"`
	MessageID string `json:"message_id" required:"true"`
	Emoji     string `json:"emoji" required:"true"`
}

// MarkAsReadRequest matches the OpenAPI MarkAsReadRequest schema.
type MarkAsReadRequest struct {
	ChatJID    string   `json:"chat_jid" required:"true"`
	Sender     *string  `json:"sender,omitempty"`
	MessageIDs []string `json:"message_ids" required:"true"`
}

// SendPinMessageRequest matches the OpenAPI SendPinMessageRequest schema.
type SendPinMessageRequest struct {
	Chat            string `json:"chat" required:"true"`
	MessageID       string `json:"message_id" required:"true"`
	DurationSeconds int64  `json:"duration_seconds,omitempty"`
}

// ForwardMessageRequest matches the OpenAPI ForwardMessageRequest schema.
type ForwardMessageRequest struct {
	To        string  `json:"to" required:"true"`
	Text      string  `json:"text,omitempty"`
	Chat      *string `json:"chat,omitempty"`
	MessageID *string `json:"message_id,omitempty"`
	ReplyTo   *string `json:"reply_to,omitempty"`
	SendAt    *string `json:"send_at,omitempty"`
}

// SendImageRequest matches the OpenAPI SendImageRequest schema.
type SendImageRequest struct {
	To        string                 `json:"to" required:"true"`
	Image     model.MediaData        `json:"image" required:"true"`
	Caption   *string                `json:"caption,omitempty"`
	ReplyTo   *string                `json:"reply_to,omitempty"`
	FakeReply *model.FakeReplyConfig `json:"fake_reply,omitempty"`
	SendAt    *string                `json:"send_at,omitempty"`
}

// SendVideoRequest matches the OpenAPI SendVideoRequest schema.
type SendVideoRequest struct {
	To        string                 `json:"to" required:"true"`
	Video     model.MediaData        `json:"video" required:"true"`
	Caption   *string                `json:"caption,omitempty"`
	ReplyTo   *string                `json:"reply_to,omitempty"`
	FakeReply *model.FakeReplyConfig `json:"fake_reply,omitempty"`
	SendAt    *string                `json:"send_at,omitempty"`
}

// SendAudioRequest matches the OpenAPI SendAudioRequest schema.
type SendAudioRequest struct {
	To       string          `json:"to" required:"true"`
	Audio    model.MediaData `json:"audio" required:"true"`
	PTT      bool            `json:"ptt,omitempty"`
	Seconds  *uint32         `json:"seconds,omitempty"`
	Waveform *string         `json:"waveform,omitempty"`
	ReplyTo  *string         `json:"reply_to,omitempty"`
	SendAt   *string         `json:"send_at,omitempty"`
}

// SendDocumentRequest matches the OpenAPI SendDocumentRequest schema.
type SendDocumentRequest struct {
	To        string                 `json:"to" required:"true"`
	Document  model.MediaData        `json:"document" required:"true"`
	Filename  string                 `json:"filename" required:"true"`
	Caption   *string                `json:"caption,omitempty"`
	ReplyTo   *string                `json:"reply_to,omitempty"`
	FakeReply *model.FakeReplyConfig `json:"fake_reply,omitempty"`
	SendAt    *string                `json:"send_at,omitempty"`
}

// SendStickerRequest matches the OpenAPI SendStickerRequest schema.
type SendStickerRequest struct {
	To      string          `json:"to" required:"true"`
	Sticker model.MediaData `json:"sticker" required:"true"`
	Pack    *string         `json:"pack,omitempty"`
	Author  *string         `json:"author,omitempty"`
	PackID  *string         `json:"pack_id,omitempty"`
	Emojis  []string        `json:"emojis,omitempty"`
	ReplyTo *string         `json:"reply_to,omitempty"`
	SendAt  *string         `json:"send_at,omitempty"`
}

func registerMessageRoutes(api huma.API, a *app.App) {
	registerBasicSendDispatch(api, a)
	sec := []map[string][]string{{"bearerAuth": {}}}

	// 1. POST /api/v1/sessions/{session_id}/messages/text
	huma.Register(api, huma.Operation{
		OperationID: "send_text",
		Method:      http.MethodPost,
		Path:        "/api/v1/sessions/{session_id}/messages/text",
		Tags:        []string{"messages"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Body      SendTextRequest
	}) (*struct {
		Body model.SendResponse
	}, error) {
		if sched, err := a.MaybeSchedule(ctx, input.SessionID, "text", input.Body.SendAt, input.Body); err != nil {
			return nil, MapError(a.Logger, err)
		} else if sched != nil {
			return &struct {
				Body model.SendResponse
			}{Body: *sched}, nil
		}
		mentionAll := input.Body.MentionAll != nil && *input.Body.MentionAll
		linkPreview := input.Body.LinkPreview != nil && *input.Body.LinkPreview
		resp, err := a.SendText(ctx, input.SessionID, input.Body.To, model.SendTextParams{
			Text:        input.Body.Text,
			ReplyTo:     input.Body.ReplyTo,
			ReplyChat:   input.Body.ReplyChat,
			Mentions:    input.Body.Mentions,
			FakeReply:   input.Body.FakeReply,
			LinkPreview: linkPreview,
		}, mentionAll)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body model.SendResponse
		}{Body: resp}, nil
	})

	// 2. POST /api/v1/sessions/{session_id}/messages/location
	huma.Register(api, huma.Operation{
		OperationID: "send_location",
		Method:      http.MethodPost,
		Path:        "/api/v1/sessions/{session_id}/messages/location",
		Tags:        []string{"messages"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Body      SendLocationRequest
	}) (*struct {
		Body model.SendResponse
	}, error) {
		if err := cloudDeferredMessageOp(ctx, a, input.SessionID, "send_location"); err != nil {
			return nil, MapError(a.Logger, err)
		}
		if sched, err := a.MaybeSchedule(ctx, input.SessionID, "location", input.Body.SendAt, input.Body); err != nil {
			return nil, MapError(a.Logger, err)
		} else if sched != nil {
			return &struct {
				Body model.SendResponse
			}{Body: *sched}, nil
		}
		resp, err := a.SendLocation(ctx, input.SessionID, input.Body.To, model.SendLocationParams{
			Latitude:  input.Body.Latitude,
			Longitude: input.Body.Longitude,
			Name:      input.Body.Name,
			Address:   input.Body.Address,
			ReplyTo:   input.Body.ReplyTo,
		})
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body model.SendResponse
		}{Body: resp}, nil
	})

	// 3. POST /api/v1/sessions/{session_id}/messages/contact
	huma.Register(api, huma.Operation{
		OperationID: "send_contact",
		Method:      http.MethodPost,
		Path:        "/api/v1/sessions/{session_id}/messages/contact",
		Tags:        []string{"messages"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Body      SendContactRequest
	}) (*struct {
		Body model.SendResponse
	}, error) {
		if err := cloudDeferredMessageOp(ctx, a, input.SessionID, "send_contact"); err != nil {
			return nil, MapError(a.Logger, err)
		}
		if sched, err := a.MaybeSchedule(ctx, input.SessionID, "contact", input.Body.SendAt, input.Body); err != nil {
			return nil, MapError(a.Logger, err)
		} else if sched != nil {
			return &struct {
				Body model.SendResponse
			}{Body: *sched}, nil
		}
		resp, err := a.SendContact(ctx, input.SessionID, input.Body.To, model.SendContactParams{
			Contact: input.Body.Contact,
			ReplyTo: input.Body.ReplyTo,
		})
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body model.SendResponse
		}{Body: resp}, nil
	})

	// 4. POST /api/v1/sessions/{session_id}/messages/poll
	huma.Register(api, huma.Operation{
		OperationID: "send_poll",
		Method:      http.MethodPost,
		Path:        "/api/v1/sessions/{session_id}/messages/poll",
		Tags:        []string{"messages"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Body      SendPollRequest
	}) (*struct {
		Body model.SendResponse
	}, error) {
		if err := cloudDeferredMessageOp(ctx, a, input.SessionID, "send_poll"); err != nil {
			return nil, MapError(a.Logger, err)
		}
		if sched, err := a.MaybeSchedule(ctx, input.SessionID, "poll", input.Body.SendAt, input.Body); err != nil {
			return nil, MapError(a.Logger, err)
		} else if sched != nil {
			return &struct {
				Body model.SendResponse
			}{Body: *sched}, nil
		}
		selCount := input.Body.SelectableCount
		if selCount <= 0 {
			selCount = 1
		}
		resp, err := a.SendPoll(ctx, input.SessionID, input.Body.To, model.SendPollParams{
			Question:        input.Body.Name,
			Options:         input.Body.Options,
			SelectableCount: selCount,
		})
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body model.SendResponse
		}{Body: resp}, nil
	})

	// 5. POST /api/v1/sessions/{session_id}/messages/edit
	huma.Register(api, huma.Operation{
		OperationID: "edit_message",
		Method:      http.MethodPost,
		Path:        "/api/v1/sessions/{session_id}/messages/edit",
		Tags:        []string{"messages"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Body      EditMessageRequest
	}) (*struct {
		Body model.MessageResponse
	}, error) {
		if err := cloudDeferredMessageOp(ctx, a, input.SessionID, "edit_message"); err != nil {
			return nil, MapError(a.Logger, err)
		}
		resp, err := a.EditMessage(ctx, input.SessionID, input.Body.To, input.Body.MessageID, input.Body.Text)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body model.MessageResponse
		}{Body: resp}, nil
	})

	// 6. POST /api/v1/sessions/{session_id}/messages/revoke
	huma.Register(api, huma.Operation{
		OperationID: "revoke_message",
		Method:      http.MethodPost,
		Path:        "/api/v1/sessions/{session_id}/messages/revoke",
		Tags:        []string{"messages"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Body      RevokeMessageRequest
	}) (*struct {
		Body SuccessResponse
	}, error) {
		if err := cloudDeferredMessageOp(ctx, a, input.SessionID, "revoke_message"); err != nil {
			return nil, MapError(a.Logger, err)
		}
		target := strings.TrimSpace(input.Body.To)
		if target == "" {
			target = strings.TrimSpace(input.Body.ChatJID)
		}
		if target == "" {
			return nil, apiErr(http.StatusBadRequest, "expected 'to' or 'chat_jid' to be present")
		}
		if err := a.RevokeMessage(ctx, input.SessionID, target, input.Body.MessageID, input.Body.OriginalSender); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body SuccessResponse
		}{Body: newSuccessMessage("Message revoked")}, nil
	})

	// 7. POST /api/v1/sessions/{session_id}/messages/react
	huma.Register(api, huma.Operation{
		OperationID: "send_reaction",
		Method:      http.MethodPost,
		Path:        "/api/v1/sessions/{session_id}/messages/react",
		Tags:        []string{"messages"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Body      SendReactionRequest
	}) (*struct {
		Body model.SendResponse
	}, error) {
		if err := cloudDeferredMessageOp(ctx, a, input.SessionID, "send_reaction"); err != nil {
			return nil, MapError(a.Logger, err)
		}
		resp, err := a.SendReaction(ctx, input.SessionID, input.Body.To, input.Body.MessageID, input.Body.Emoji)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body model.SendResponse
		}{Body: resp}, nil
	})

	// 8. POST /api/v1/sessions/{session_id}/messages/read
	huma.Register(api, huma.Operation{
		OperationID: "mark_as_read",
		Method:      http.MethodPost,
		Path:        "/api/v1/sessions/{session_id}/messages/read",
		Tags:        []string{"messages"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Body      MarkAsReadRequest
	}) (*struct {
		Body SuccessResponse
	}, error) {
		if err := cloudDeferredMessageOp(ctx, a, input.SessionID, "mark_as_read"); err != nil {
			return nil, MapError(a.Logger, err)
		}
		if err := a.MarkAsRead(ctx, input.SessionID, input.Body.ChatJID, input.Body.Sender, input.Body.MessageIDs); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body SuccessResponse
		}{Body: newSuccessMessage("Marked as read")}, nil
	})

	// 9. POST /api/v1/sessions/{session_id}/messages/pin
	huma.Register(api, huma.Operation{
		OperationID: "send_pin_message",
		Method:      http.MethodPost,
		Path:        "/api/v1/sessions/{session_id}/messages/pin",
		Tags:        []string{"messages"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Body      SendPinMessageRequest
	}) (*struct {
		Body model.SendResponse
	}, error) {
		if err := cloudDeferredMessageOp(ctx, a, input.SessionID, "send_pin_message"); err != nil {
			return nil, MapError(a.Logger, err)
		}
		dur := input.Body.DurationSeconds
		if dur <= 0 {
			dur = 7 * 24 * 3600
		}
		resp, err := a.SendPinMessage(ctx, input.SessionID, input.Body.Chat, input.Body.MessageID, dur)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body model.SendResponse
		}{Body: resp}, nil
	})

	// 10. POST /api/v1/sessions/{session_id}/messages/forward
	huma.Register(api, huma.Operation{
		OperationID: "forward_message",
		Method:      http.MethodPost,
		Path:        "/api/v1/sessions/{session_id}/messages/forward",
		Tags:        []string{"messages"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Body      ForwardMessageRequest
	}) (*struct {
		Body model.SendResponse
	}, error) {
		if err := cloudDeferredMessageOp(ctx, a, input.SessionID, "forward_message"); err != nil {
			return nil, MapError(a.Logger, err)
		}
		if sched, err := a.MaybeSchedule(ctx, input.SessionID, "forward", input.Body.SendAt, input.Body); err != nil {
			return nil, MapError(a.Logger, err)
		} else if sched != nil {
			return &struct {
				Body model.SendResponse
			}{Body: *sched}, nil
		}
		resp, err := a.ForwardMessage(ctx, input.SessionID, input.Body.To, input.Body.Text)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body model.SendResponse
		}{Body: resp}, nil
	})

	// 11. POST /api/v1/sessions/{session_id}/messages/image
	maxUploadBytes := a.Config.MaxMediaUploadBytes
	if maxUploadBytes <= 0 {
		maxUploadBytes = 100 << 20
	}
	huma.Register(api, huma.Operation{
		OperationID:  "send_image",
		Method:       http.MethodPost,
		Path:         "/api/v1/sessions/{session_id}/messages/image",
		Tags:         []string{"messages"},
		Security:     sec,
		MaxBodyBytes: maxUploadBytes,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Body      SendImageRequest
	}) (*struct {
		Body model.SendResponse
	}, error) {
		if sched, err := a.MaybeSchedule(ctx, input.SessionID, "image", input.Body.SendAt, input.Body); err != nil {
			return nil, MapError(a.Logger, err)
		} else if sched != nil {
			return &struct {
				Body model.SendResponse
			}{Body: *sched}, nil
		}
		resp, err := a.SendImage(ctx, input.SessionID, input.Body.To, input.Body.Image, input.Body.Caption, input.Body.ReplyTo, input.Body.FakeReply)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body model.SendResponse
		}{Body: resp}, nil
	})

	// 12. POST /api/v1/sessions/{session_id}/messages/video
	huma.Register(api, huma.Operation{
		OperationID:  "send_video",
		Method:       http.MethodPost,
		Path:         "/api/v1/sessions/{session_id}/messages/video",
		Tags:         []string{"messages"},
		Security:     sec,
		MaxBodyBytes: maxUploadBytes,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Body      SendVideoRequest
	}) (*struct {
		Body model.SendResponse
	}, error) {
		if sched, err := a.MaybeSchedule(ctx, input.SessionID, "video", input.Body.SendAt, input.Body); err != nil {
			return nil, MapError(a.Logger, err)
		} else if sched != nil {
			return &struct {
				Body model.SendResponse
			}{Body: *sched}, nil
		}
		resp, err := a.SendVideo(ctx, input.SessionID, input.Body.To, input.Body.Video, input.Body.Caption, input.Body.ReplyTo, input.Body.FakeReply)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body model.SendResponse
		}{Body: resp}, nil
	})

	// 13. POST /api/v1/sessions/{session_id}/messages/audio
	huma.Register(api, huma.Operation{
		OperationID:  "send_audio",
		Method:       http.MethodPost,
		Path:         "/api/v1/sessions/{session_id}/messages/audio",
		Tags:         []string{"messages"},
		Security:     sec,
		MaxBodyBytes: maxUploadBytes,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Body      SendAudioRequest
	}) (*struct {
		Body model.SendResponse
	}, error) {
		if sched, err := a.MaybeSchedule(ctx, input.SessionID, "audio", input.Body.SendAt, input.Body); err != nil {
			return nil, MapError(a.Logger, err)
		} else if sched != nil {
			return &struct {
				Body model.SendResponse
			}{Body: *sched}, nil
		}
		resp, err := a.SendAudio(ctx, input.SessionID, input.Body.To, input.Body.Audio, input.Body.PTT, input.Body.Seconds, input.Body.Waveform, input.Body.ReplyTo)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body model.SendResponse
		}{Body: resp}, nil
	})

	// 14. POST /api/v1/sessions/{session_id}/messages/document
	huma.Register(api, huma.Operation{
		OperationID:  "send_document",
		Method:       http.MethodPost,
		Path:         "/api/v1/sessions/{session_id}/messages/document",
		Tags:         []string{"messages"},
		Security:     sec,
		MaxBodyBytes: maxUploadBytes,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Body      SendDocumentRequest
	}) (*struct {
		Body model.SendResponse
	}, error) {
		if sched, err := a.MaybeSchedule(ctx, input.SessionID, "document", input.Body.SendAt, input.Body); err != nil {
			return nil, MapError(a.Logger, err)
		} else if sched != nil {
			return &struct {
				Body model.SendResponse
			}{Body: *sched}, nil
		}
		resp, err := a.SendDocument(ctx, input.SessionID, input.Body.To, input.Body.Document, input.Body.Filename, input.Body.Caption, input.Body.ReplyTo, input.Body.FakeReply)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body model.SendResponse
		}{Body: resp}, nil
	})

	// 15. POST /api/v1/sessions/{session_id}/messages/sticker
	huma.Register(api, huma.Operation{
		OperationID:  "send_sticker",
		Method:       http.MethodPost,
		Path:         "/api/v1/sessions/{session_id}/messages/sticker",
		Tags:         []string{"messages"},
		Security:     sec,
		MaxBodyBytes: maxUploadBytes,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Body      SendStickerRequest
	}) (*struct {
		Body model.SendResponse
	}, error) {
		if sched, err := a.MaybeSchedule(ctx, input.SessionID, "sticker", input.Body.SendAt, input.Body); err != nil {
			return nil, MapError(a.Logger, err)
		} else if sched != nil {
			return &struct {
				Body model.SendResponse
			}{Body: *sched}, nil
		}
		resp, err := a.SendSticker(ctx, input.SessionID, input.Body.To, input.Body.Sticker, input.Body.Pack, input.Body.Author, input.Body.PackID, input.Body.Emojis, input.Body.ReplyTo)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body model.SendResponse
		}{Body: resp}, nil
	})

	registerRichMessageRoutes(api, a)

	// GET /api/v1/messages/search
	huma.Register(api, huma.Operation{
		OperationID: "search_all_messages",
		Method:      http.MethodGet,
		Path:        "/api/v1/messages/search",
		Tags:        []string{"messages"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		Q       string `query:"q" required:"true"`
		Session string `query:"session"`
		Limit   int    `query:"limit"`
		Offset  int    `query:"offset"`
	}) (*struct {
		Body model.MessageSearchResponse
	}, error) {
		var sessPtr *string
		if input.Session != "" {
			sessPtr = &input.Session
		}
		resp, err := a.SearchAllMessages(ctx, input.Q, sessPtr, input.Limit, input.Offset)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body model.MessageSearchResponse
		}{Body: resp}, nil
	})

	// GET /api/v1/sessions/{session_id}/messages/search
	huma.Register(api, huma.Operation{
		OperationID: "search_session_messages",
		Method:      http.MethodGet,
		Path:        "/api/v1/sessions/{session_id}/messages/search",
		Tags:        []string{"messages"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Q         string `query:"q" required:"true"`
		Limit     int    `query:"limit"`
		Offset    int    `query:"offset"`
	}) (*struct {
		Body model.MessageSearchResponse
	}, error) {
		resp, err := a.SearchSessionMessages(ctx, input.SessionID, input.Q, input.Limit, input.Offset)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body model.MessageSearchResponse
		}{Body: resp}, nil
	})

	// GET /api/v1/sessions/{session_id}/messages
	huma.Register(api, huma.Operation{
		OperationID: "list_session_messages",
		Method:      http.MethodGet,
		Path:        "/api/v1/sessions/{session_id}/messages",
		Tags:        []string{"messages"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		After     int64  `query:"after"`
		Limit     int    `query:"limit"`
	}) (*struct {
		Body model.SessionMessagesResponse
	}, error) {
		var afterPtr *int64
		if input.After > 0 {
			afterPtr = &input.After
		}
		resp, err := a.ListSessionMessages(ctx, input.SessionID, afterPtr, input.Limit)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body model.SessionMessagesResponse
		}{Body: resp}, nil
	})

	// GET /api/v1/sessions/{session_id}/messages/chat/{chat_jid}
	huma.Register(api, huma.Operation{
		OperationID: "list_chat_messages",
		Method:      http.MethodGet,
		Path:        "/api/v1/sessions/{session_id}/messages/chat/{chat_jid}",
		Tags:        []string{"messages"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		ChatJID   string `path:"chat_jid"`
		Limit     int    `query:"limit"`
		Offset    int    `query:"offset"`
	}) (*struct {
		Body model.MessageSearchResponse
	}, error) {
		resp, err := a.ListChatMessages(ctx, input.SessionID, input.ChatJID, input.Limit, input.Offset)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body model.MessageSearchResponse
		}{Body: resp}, nil
	})
}
