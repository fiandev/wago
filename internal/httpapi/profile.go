package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
)

// UpdateProfileRequest matches the OpenAPI UpdateProfileRequest schema.
type UpdateProfileRequest struct {
	Name       *string          `json:"name,omitempty"`
	About      *string          `json:"about,omitempty"`
	AboutEmoji *string          `json:"about_emoji,omitempty"`
	Picture    *model.MediaData `json:"picture,omitempty"`
}

// registerProfileRoutes registers the profile routes.
func registerProfileRoutes(api huma.API, a *app.App) {
	sec := []map[string][]string{{"bearer_auth": {}}}
	const base = "/api/v1/sessions/{session_id}/profile"

	huma.Register(api, huma.Operation{
		OperationID: "get_profile",
		Method:      http.MethodGet,
		Path:        base,
		Tags:        []string{"profile"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
	}) (*struct{ Body model.ProfileInfo }, error) {
		profile, err := a.GetProfile(ctx, in.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body model.ProfileInfo }{Body: profile}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update_profile",
		Method:      http.MethodPut,
		Path:        base,
		Tags:        []string{"profile"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      UpdateProfileRequest
	}) (*successBody, error) {
		updated, err := a.UpdateProfile(ctx, in.SessionID, model.UpdateProfileInput{
			Name:       in.Body.Name,
			About:      in.Body.About,
			AboutEmoji: in.Body.AboutEmoji,
			Picture:    in.Body.Picture,
		})
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{newSuccessMessage("Updated " + strings.Join(updated, ", "))}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "remove_profile_picture",
		Method:      http.MethodDelete,
		Path:        base + "/picture",
		Tags:        []string{"profile"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
	}) (*successBody, error) {
		if err := a.RemoveProfilePicture(ctx, in.SessionID); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{newSuccessMessage("Profile picture removed")}, nil
	})
}
