package httpapi

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
)

// Cloud API phone-number administration (T2).
//
// TODO(cloud-T2): implement registration/deregistration, request/verify code,
// two-step PIN, and phone-number reads against the Graph client.
func registerCloudAdminNumberRoutes(api huma.API, a *app.App) {
	_ = a
	registerCloudStub[cloudInSessionBody](api, cloudOperation("register_phone", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/register"))
	registerCloudStub[cloudInSession](api, cloudOperation("deregister_phone", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/deregister"))
	registerCloudStub[cloudInSessionBody](api, cloudOperation("request_code", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/request-code"))
	registerCloudStub[cloudInSessionBody](api, cloudOperation("verify_code", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/verify-code"))
	registerCloudStub[cloudInSessionBody](api, cloudOperation("set_two_step_pin", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/two-step-pin"))
	registerCloudStub[cloudInSession](api, cloudOperation("get_phone_number", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/phone-number"))
	registerCloudStub[cloudInSession](api, cloudOperation("list_phone_numbers", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/phone-numbers"))
}
