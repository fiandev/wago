package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
)

// SetPresenceRequest matches the OpenAPI SetPresenceRequest schema.
type SetPresenceRequest struct {
	Status model.PresenceStatus `json:"status" required:"true" enum:"available,unavailable"`
}

// SubscribePresenceRequest matches the OpenAPI SubscribePresenceRequest schema.
type SubscribePresenceRequest struct {
	JID string `json:"jid" required:"true" example:"559999999999@s.whatsapp.net"`
}

// registerPresenceRoutes registers the presence routes.
func registerPresenceRoutes(api huma.API, a *app.App) {
	sec := []map[string][]string{{"bearer_auth": {}}}
	const base = "/api/v1/sessions/{session_id}/presence"

	huma.Register(api, huma.Operation{
		OperationID: "set_presence",
		Method:      http.MethodPost,
		Path:        base + "/set",
		Tags:        []string{"presence"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      SetPresenceRequest
	}) (*successBody, error) {
		if err := a.SetPresence(ctx, in.SessionID, in.Body.Status); err != nil {
			return nil, MapError(a.Logger, err)
		}
		label := "Available"
		if in.Body.Status == model.PresenceUnavailable {
			label = "Unavailable"
		}
		return &successBody{newSuccessMessage("Presence set to " + label)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "subscribe_presence",
		Method:      http.MethodPost,
		Path:        base + "/subscribe",
		Tags:        []string{"presence"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      SubscribePresenceRequest
	}) (*successBody, error) {
		jid, err := a.SubscribePresence(ctx, in.SessionID, in.Body.JID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{newSuccessMessage("Subscribed to presence updates for " + jid)}, nil
	})
}
