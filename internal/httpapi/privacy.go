package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
)

// PrivacySettingsResponse matches the OpenAPI PrivacySettingsResponse schema.
type PrivacySettingsResponse struct {
	Settings []model.PrivacySettingItem `json:"settings"`
}

// SetPrivacyRequest matches the OpenAPI SetPrivacyRequest schema.
type SetPrivacyRequest struct {
	Category string `json:"category" required:"true" example:"last"`
	Value    string `json:"value" required:"true" example:"contacts"`
}

// DefaultDisappearingRequest matches the OpenAPI DefaultDisappearingRequest schema.
type DefaultDisappearingRequest struct {
	Seconds int32 `json:"seconds" required:"true" minimum:"0"`
}

// registerPrivacyRoutes registers the privacy routes.
func registerPrivacyRoutes(api huma.API, a *app.App) {
	sec := []map[string][]string{{"bearer_auth": {}}}
	const base = "/api/v1/sessions/{session_id}/privacy"

	huma.Register(api, huma.Operation{
		OperationID: "get_privacy_settings",
		Method:      http.MethodGet,
		Path:        base + "/settings",
		Tags:        []string{"privacy"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
	}) (*struct{ Body PrivacySettingsResponse }, error) {
		settings, err := a.GetPrivacySettings(ctx, in.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body PrivacySettingsResponse }{Body: PrivacySettingsResponse{Settings: settings}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "set_privacy_setting",
		Method:      http.MethodPut,
		Path:        base + "/settings",
		Tags:        []string{"privacy"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      SetPrivacyRequest
	}) (*successBody, error) {
		if err := a.SetPrivacySetting(ctx, in.SessionID, in.Body.Category, in.Body.Value); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "set_default_disappearing",
		Method:      http.MethodPut,
		Path:        base + "/disappearing",
		Tags:        []string{"privacy"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      DefaultDisappearingRequest
	}) (*successBody, error) {
		if err := a.SetDefaultDisappearing(ctx, in.SessionID, in.Body.Seconds); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})
}
