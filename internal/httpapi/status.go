package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
)

// TextStatusRequest matches the OpenAPI TextStatusRequest schema.
type TextStatusRequest struct {
	Text           string  `json:"text" required:"true"`
	BackgroundARGB *uint32 `json:"background_argb,omitempty" minimum:"0"`
	Font           *int32  `json:"font,omitempty"`
}

// ImageStatusRequest matches the OpenAPI ImageStatusRequest schema.
type ImageStatusRequest struct {
	Image   model.MediaData `json:"image" required:"true"`
	Caption *string         `json:"caption,omitempty"`
}

// StatusReactionRequest matches the OpenAPI StatusReactionRequest schema.
type StatusReactionRequest struct {
	StatusOwner string `json:"status_owner" required:"true" example:"559999999999@s.whatsapp.net"`
	MessageID   string `json:"message_id" required:"true" example:"3EB0C431C26D15B441EE15"`
	Reaction    string `json:"reaction" required:"true"`
}

// registerStatusRoutes registers the status routes.
func registerStatusRoutes(api huma.API, a *app.App) {
	sec := []map[string][]string{{"bearer_auth": {}}}
	const base = "/api/v1/sessions/{session_id}/status"

	// 1. POST /api/v1/sessions/{session_id}/status/text
	huma.Register(api, huma.Operation{
		OperationID: "post_text_status",
		Method:      http.MethodPost,
		Path:        base + "/text",
		Tags:        []string{"status"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      TextStatusRequest
	}) (*struct{ Body model.StatusPostResult }, error) {
		res, err := a.PostTextStatus(ctx, in.SessionID, in.Body.Text, in.Body.BackgroundARGB, in.Body.Font)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body model.StatusPostResult }{Body: res}, nil
	})

	// 2. POST /api/v1/sessions/{session_id}/status/image
	huma.Register(api, huma.Operation{
		OperationID: "post_image_status",
		Method:      http.MethodPost,
		Path:        base + "/image",
		Tags:        []string{"status"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      ImageStatusRequest
	}) (*struct{ Body model.StatusPostResult }, error) {
		res, err := a.PostImageStatus(ctx, in.SessionID, in.Body.Image, in.Body.Caption)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body model.StatusPostResult }{Body: res}, nil
	})

	// 3. POST /api/v1/sessions/{session_id}/status/react
	huma.Register(api, huma.Operation{
		OperationID: "send_status_reaction",
		Method:      http.MethodPost,
		Path:        base + "/react",
		Tags:        []string{"status"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      StatusReactionRequest
	}) (*successBody, error) {
		if err := a.SendStatusReaction(ctx, in.SessionID, in.Body.StatusOwner, in.Body.MessageID, in.Body.Reaction); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{newSuccessMessage("Status reaction sent")}, nil
	})

	// 4. POST /api/v1/sessions/{session_id}/status/{message_id}/revoke
	huma.Register(api, huma.Operation{
		OperationID: "revoke_status",
		Method:      http.MethodPost,
		Path:        base + "/{message_id}/revoke",
		Tags:        []string{"status"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		MessageID string `path:"message_id"`
	}) (*successBody, error) {
		if err := a.RevokeStatus(ctx, in.SessionID, in.MessageID); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})
}
