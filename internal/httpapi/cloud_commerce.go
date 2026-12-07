package httpapi

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
)

// Cloud API commerce settings (T6).
//
// TODO(cloud-T6): implement commerce settings read/update.
func registerCloudCommerceRoutes(api huma.API, a *app.App) {
	_ = a
	registerCloudStub[cloudInSession](api, cloudOperation("get_commerce_settings", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/commerce-settings"))
	registerCloudStub[cloudInSessionBody](api, cloudOperation("update_commerce_settings", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/commerce-settings"))
}
