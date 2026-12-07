package httpapi

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
)

// Cloud API message templates (T4).
//
// TODO(cloud-T4): implement template list/create/edit/delete, namespace, and
// single-template read against the WABA message_templates endpoint.
func registerCloudAdminTemplateRoutes(api huma.API, a *app.App) {
	_ = a
	registerCloudStub[cloudListTemplatesInput](api, cloudOperation("list_templates", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/templates"))
	registerCloudStub[cloudInSessionBody](api, cloudOperation("create_template", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/templates"))
	registerCloudStub[cloudDeleteTemplateInput](api, cloudOperation("delete_template", http.MethodDelete, "/api/v1/sessions/{session_id}/cloud/templates"))
	registerCloudStub[cloudInSession](api, cloudOperation("template_namespace", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/templates/namespace"))
	registerCloudStub[cloudInSessionTemplate](api, cloudOperation("get_template", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/templates/{template_id}"))
	registerCloudStub[cloudInSessionTemplateBody](api, cloudOperation("edit_template", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/templates/{template_id}"))
}
