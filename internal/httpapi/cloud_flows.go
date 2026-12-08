package httpapi

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
)

// Cloud API Flows (T7).
//
// TODO(cloud-T7): implement Flow CRUD, JSON, assets, publish/deprecate/send,
// metrics, migration, endpoint configuration and public key. The unauthenticated
// data-exchange handler lives in cloud_raw.go.
func registerCloudFlowRoutes(api huma.API, a *app.App) {
	_ = a
	registerCloudStub[cloudInSession](api, cloudOperation("list_flows", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/flows"))
	registerCloudStub[cloudInSessionBody](api, cloudOperation("create_flow", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/flows"))
	registerCloudStub[cloudInSessionBody](api, cloudOperation("migrate_flows", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/flows-migrate"))
	registerCloudStub[cloudInSessionFlow](api, cloudOperation("get_flow", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/flows/{flow_id}"))
	registerCloudStub[cloudInSessionFlowBody](api, cloudOperation("update_flow_metadata", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/flows/{flow_id}"))
	registerCloudStub[cloudInSessionFlow](api, cloudOperation("delete_flow", http.MethodDelete, "/api/v1/sessions/{session_id}/cloud/flows/{flow_id}"))
	registerCloudStub[cloudInSessionFlow](api, cloudOperation("get_flow_assets", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/flows/{flow_id}/assets"))
	registerCloudStub[cloudInSessionFlow](api, cloudOperation("deprecate_flow", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/flows/{flow_id}/deprecate"))
	registerCloudStub[cloudInSessionFlowBody](api, cloudOperation("update_flow_json", http.MethodPut, "/api/v1/sessions/{session_id}/cloud/flows/{flow_id}/json"))
	registerCloudStub[cloudFlowMetricsInput](api, cloudOperation("flow_metrics", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/flows/{flow_id}/metrics"))
	registerCloudStub[cloudInSessionFlow](api, cloudOperation("publish_flow", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/flows/{flow_id}/publish"))
	registerCloudStub[cloudInSessionFlowBody](api, cloudOperation("send_flow", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/flows/{flow_id}/send"))
	registerCloudStub[cloudInSessionBody](api, cloudOperation("configure_flow_endpoint", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/flow-endpoint"))
	registerCloudStub[cloudInSession](api, cloudOperation("flow_public_key", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/flow-endpoint/public-key"))
}
