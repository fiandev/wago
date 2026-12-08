package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/cloud"
	"github.com/fiandev/wago/internal/model"
)

// Cloud API commerce settings (T6).
//
// Meta returns its own JSON for both operations, so the bodies are handed back
// verbatim through cloudRawOutput. The update endpoint takes its flags as query
// parameters (no body), matching src/cloud/client.rs::set_commerce_settings.

const (
	cloudCommerceSettingsPathSuffix = "/whatsapp_commerce_settings"

	// Meta's own limits for a multi-product ("product_list") message; they are
	// checked before the round trip so a bad request fails with a clear 400
	// instead of an opaque Graph error.
	cloudCommerceMaxSections = 10
	cloudCommerceMaxProducts = 30
)

// cloudCommerceGetInput is the GET path input.
type cloudCommerceGetInput struct {
	SessionID string `path:"session_id"`
}

// cloudUpdateCommerceSettingsBody mirrors Rust UpdateCommerceSettingsRequest:
// both flags are optional, but at least one must be present.
type cloudUpdateCommerceSettingsBody struct {
	IsCartEnabled    *bool    `json:"is_cart_enabled,omitempty" nullable:"true" doc:"Lets customers add items to a cart and send it as an order."`
	IsCatalogVisible *bool    `json:"is_catalog_visible,omitempty" nullable:"true" doc:"Shows the storefront icon and catalog on the business profile."`
	_                struct{} `json:"-" additionalProperties:"true"`
}

// cloudUpdateCommerceSettingsInput is the POST path + body input.
type cloudUpdateCommerceSettingsInput struct {
	SessionID string `path:"session_id"`
	Body      cloudUpdateCommerceSettingsBody
}

// cloudCommerceError maps a Graph failure the same way the Rust cloud
// handlers do: Meta's 4xx becomes a 400 with Meta's own message, everything
// else (5xx and transport problems) becomes a 500.
func cloudCommerceError(err error) error {
	var apiErr *cloud.APIError
	if errors.As(err, &apiErr) {
		if apiErr.Status >= http.StatusBadRequest && apiErr.Status < http.StatusInternalServerError {
			return &model.BadRequestError{Message: apiErr.Error()}
		}
	}
	return fmt.Errorf("Meta call failed: %w", err)
}

func cloudCommerceSettingsPath(sc *cloud.SessionClient) string {
	return strings.Trim(sc.PhoneNumberID(), "/") + cloudCommerceSettingsPathSuffix
}

func registerCloudCommerceRoutes(api huma.API, a *app.App) {
	huma.Register(api, cloudOperation("get_commerce_settings", http.MethodGet,
		"/api/v1/sessions/{session_id}/cloud/commerce-settings"),
		func(ctx context.Context, in *cloudCommerceGetInput) (*cloudRawOutput, error) {
			sc, err := a.CloudClient(ctx, in.SessionID)
			if err != nil {
				return nil, MapError(a.Logger, err)
			}
			body, err := sc.Get(ctx, cloudCommerceSettingsPath(sc), nil)
			if err != nil {
				return nil, MapError(a.Logger, cloudCommerceError(err))
			}
			return &cloudRawOutput{Body: body}, nil
		})

	huma.Register(api, cloudOperation("update_commerce_settings", http.MethodPost,
		"/api/v1/sessions/{session_id}/cloud/commerce-settings"),
		func(ctx context.Context, in *cloudUpdateCommerceSettingsInput) (*cloudRawOutput, error) {
			if in.Body.IsCartEnabled == nil && in.Body.IsCatalogVisible == nil {
				return nil, MapError(a.Logger, &model.BadRequestError{
					Message: "at least one of is_cart_enabled, is_catalog_visible is required",
				})
			}
			sc, err := a.CloudClient(ctx, in.SessionID)
			if err != nil {
				return nil, MapError(a.Logger, err)
			}
			query := url.Values{}
			if in.Body.IsCartEnabled != nil {
				query.Set("is_cart_enabled", strconv.FormatBool(*in.Body.IsCartEnabled))
			}
			if in.Body.IsCatalogVisible != nil {
				query.Set("is_catalog_visible", strconv.FormatBool(*in.Body.IsCatalogVisible))
			}
			body, err := sc.Post(ctx, cloudCommerceSettingsPath(sc), query, nil)
			if err != nil {
				return nil, MapError(a.Logger, cloudCommerceError(err))
			}
			return &cloudRawOutput{Body: body}, nil
		})
}
