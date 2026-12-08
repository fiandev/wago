package httpapi

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
)

// Cloud API business profile and account reads (T3).
//
// TODO(cloud-T3): implement business profile read/update/photo upload,
// compliance settings, business portfolio, WABA reads, token debug, assigned
// users and system users.
func registerCloudAdminProfileRoutes(api huma.API, a *app.App) {
	_ = a
	registerCloudStub[cloudInSession](api, cloudOperation("get_business_profile", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/business-profile"))
	registerCloudStub[cloudInSessionBody](api, cloudOperation("update_business_profile", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/business-profile"))
	registerCloudStub[cloudInSession](api, cloudOperation("upload_business_profile_photo", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/business-profile/photo"))
	registerCloudStub[cloudInSession](api, cloudOperation("get_business_compliance", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/business-compliance"))
	registerCloudStub[cloudInSessionBody](api, cloudOperation("set_business_compliance", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/business-compliance"))
	registerCloudStub[cloudInSession](api, cloudOperation("business_portfolio", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/business-portfolio"))
	registerCloudStub[cloudInSession](api, cloudOperation("get_waba", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/waba"))
	registerCloudStub[cloudInSession](api, cloudOperation("owned_wabas", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/owned-wabas"))
	registerCloudStub[cloudInSession](api, cloudOperation("client_wabas", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/client-wabas"))
	registerCloudStub[cloudInSession](api, cloudOperation("debug_token", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/debug-token"))
	registerCloudStub[cloudInSession](api, cloudOperation("list_assigned_users", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/assigned-users"))
	registerCloudStub[cloudInSessionBody](api, cloudOperation("assign_user", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/assigned-users"))
	registerCloudStub[cloudInSession](api, cloudOperation("list_system_users", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/system-users"))
}
