package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
)

// ChatListResponse matches the OpenAPI ChatListResponse schema.
type ChatListResponse struct {
	Chats []model.ChatSummary `json:"chats"`
	Count int                 `json:"count" minimum:"0"`
}

// ArchiveChatRequest is the body for archive_chat.
type ArchiveChatRequest struct {
	Archived bool `json:"archived"`
}

// ClearChatRequest is the body for clear_chat.
type ClearChatRequest struct {
	KeepStarred *bool `json:"keep_starred,omitempty"`
}

// DisappearingRequest is the body for set_disappearing.
type DisappearingRequest struct {
	Seconds int32 `json:"seconds" minimum:"0"`
}

// MarkChatReadRequest is the body for mark_chat_read.
type MarkChatReadRequest struct {
	Read bool `json:"read"`
}

// MuteChatRequest is the body for mute_chat.
type MuteChatRequest struct {
	Muted bool   `json:"muted"`
	Until *int64 `json:"until,omitempty"`
}

// PinChatRequest is the body for pin_chat.
type PinChatRequest struct {
	Pinned bool `json:"pinned"`
}

// DeleteForMeRequest is the body for delete_for_me.
type DeleteForMeRequest struct {
	Chat      string `json:"chat" example:"628123456789@s.whatsapp.net"`
	MessageID string `json:"message_id"`
}

// StarMessageRequest is the body for star_message.
type StarMessageRequest struct {
	Chat      string `json:"chat" example:"628123456789@s.whatsapp.net"`
	MessageID string `json:"message_id"`
	Starred   bool   `json:"starred"`
}

// StarredResponse matches the OpenAPI StarredResponse schema.
type StarredResponse struct {
	Messages []model.StarredMessage `json:"messages"`
	Count    int                    `json:"count" minimum:"0"`
}

func registerChatRoutes(api huma.API, a *app.App) {
	sec := []map[string][]string{{"bearer_auth": {}}}
	const base = "/api/v1/sessions/{session_id}"

	huma.Register(api, huma.Operation{
		OperationID: "list_chats", Method: http.MethodGet, Path: base + "/chats",
		Tags: []string{"chats"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Archived  bool   `query:"archived"`
		Limit     int    `query:"limit"`
	}) (*struct{ Body ChatListResponse }, error) {
		chats, err := a.ListChats(ctx, in.SessionID, in.Archived, in.Limit)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if chats == nil {
			chats = []model.ChatSummary{}
		}
		return &struct{ Body ChatListResponse }{ChatListResponse{Chats: chats, Count: len(chats)}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete_chat", Method: http.MethodDelete, Path: base + "/chats/{jid}",
		Tags: []string{"chats"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
	}) (*successBody, error) {
		if err := a.DeleteChat(ctx, in.SessionID, in.JID); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "archive_chat", Method: http.MethodPost, Path: base + "/chats/{jid}/archive",
		Tags: []string{"chats"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
		Body      ArchiveChatRequest
	}) (*successBody, error) {
		if err := a.ArchiveChat(ctx, in.SessionID, in.JID, in.Body.Archived); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "clear_chat", Method: http.MethodPost, Path: base + "/chats/{jid}/clear",
		Tags: []string{"chats"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
		Body      ClearChatRequest
	}) (*successBody, error) {
		keepStarred := true
		if in.Body.KeepStarred != nil {
			keepStarred = *in.Body.KeepStarred
		}
		if err := a.ClearChat(ctx, in.SessionID, in.JID, keepStarred); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "set_disappearing", Method: http.MethodPut, Path: base + "/chats/{jid}/disappearing",
		Tags: []string{"chats"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
		Body      DisappearingRequest
	}) (*successBody, error) {
		if err := a.SetDisappearing(ctx, in.SessionID, in.JID, in.Body.Seconds); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "mute_chat", Method: http.MethodPost, Path: base + "/chats/{jid}/mute",
		Tags: []string{"chats"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
		Body      MuteChatRequest
	}) (*successBody, error) {
		if err := a.MuteChat(ctx, in.SessionID, in.JID, in.Body.Muted, in.Body.Until); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "pin_chat", Method: http.MethodPost, Path: base + "/chats/{jid}/pin",
		Tags: []string{"chats"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
		Body      PinChatRequest
	}) (*successBody, error) {
		if err := a.PinChat(ctx, in.SessionID, in.JID, in.Body.Pinned); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "mark_chat_read", Method: http.MethodPost, Path: base + "/chats/{jid}/read",
		Tags: []string{"chats"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
		Body      MarkChatReadRequest
	}) (*successBody, error) {
		if err := a.MarkChatRead(ctx, in.SessionID, in.JID, in.Body.Read); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete_for_me", Method: http.MethodPost, Path: base + "/messages/delete-for-me",
		Tags: []string{"chats"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      DeleteForMeRequest
	}) (*successBody, error) {
		if err := a.DeleteForMe(ctx, in.SessionID, in.Body.Chat, in.Body.MessageID); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "star_message", Method: http.MethodPost, Path: base + "/messages/star",
		Tags: []string{"chats"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      StarMessageRequest
	}) (*successBody, error) {
		if err := a.StarMessage(ctx, in.SessionID, in.Body.Chat, in.Body.MessageID, in.Body.Starred); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list_starred", Method: http.MethodGet, Path: base + "/messages/starred",
		Tags: []string{"chats"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
	}) (*struct{ Body StarredResponse }, error) {
		msgs, err := a.ListStarred(ctx, in.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if msgs == nil {
			msgs = []model.StarredMessage{}
		}
		return &struct{ Body StarredResponse }{StarredResponse{Messages: msgs, Count: len(msgs)}}, nil
	})
}
