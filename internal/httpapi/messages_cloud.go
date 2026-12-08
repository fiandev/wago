package httpapi

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
)

// Cloud API message sends (T8): template send and typing indicator.
//
// TODO(cloud-T8): implement send_template (Graph template body) and
// send_typing (typing indicator) with the Cloud client.
func registerMessagesCloudRoutes(api huma.API, a *app.App) {
	_ = a
	registerCloudStub[cloudInSessionBody](api, cloudOperation("send_template", http.MethodPost, "/api/v1/sessions/{session_id}/messages/template"))
	registerCloudStub[cloudInSessionBody](api, cloudOperation("send_typing", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/typing"))
}
