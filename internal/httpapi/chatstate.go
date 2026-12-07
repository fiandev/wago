package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
)

// SendChatStateRequest is the body for send_chatstate.
type SendChatStateRequest struct {
	To    string              `json:"to" example:"559999999999@s.whatsapp.net"`
	State model.ChatStateType `json:"state" enum:"composing,recording,paused"`
}

// TypingRequest is the body for send_typing.
type TypingRequest struct {
	To string `json:"to" example:"559999999999@s.whatsapp.net"`
}

func registerChatStateRoutes(api huma.API, a *app.App) {
	sec := []map[string][]string{{"bearer_auth": {}}}
	const base = "/api/v1/sessions/{session_id}/chatstate"

	huma.Register(api, huma.Operation{
		OperationID: "send_chatstate", Method: http.MethodPost, Path: base + "/send",
		Tags: []string{"chatstate"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      SendChatStateRequest
	}) (*successBody, error) {
		if err := a.SendChatState(ctx, in.SessionID, in.Body.To, in.Body.State); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{newSuccessMessage("Chat state sent")}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "send_typing", Method: http.MethodPost, Path: base + "/typing",
		Tags: []string{"chatstate"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      TypingRequest
	}) (*successBody, error) {
		if err := a.SendChatState(ctx, in.SessionID, in.Body.To, model.ChatStateComposing); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{newSuccessMessage("Typing indicator sent")}, nil
	})
}
