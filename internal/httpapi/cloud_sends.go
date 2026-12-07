package httpapi

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
)

// Cloud API commerce message sends (T6).
//
// TODO(cloud-T6): implement catalog/product/product-list/order-details/
// order-status sends through the Cloud client.
func registerCloudSendRoutes(api huma.API, a *app.App) {
	_ = a
	registerCloudStub[cloudInSessionBody](api, cloudOperation("send_catalog", http.MethodPost, "/api/v1/sessions/{session_id}/messages/catalog"))
	registerCloudStub[cloudInSessionBody](api, cloudOperation("send_product", http.MethodPost, "/api/v1/sessions/{session_id}/messages/product"))
	registerCloudStub[cloudInSessionBody](api, cloudOperation("send_product_list", http.MethodPost, "/api/v1/sessions/{session_id}/messages/product-list"))
	registerCloudStub[cloudInSessionBody](api, cloudOperation("send_order_details", http.MethodPost, "/api/v1/sessions/{session_id}/messages/order-details"))
	registerCloudStub[cloudInSessionBody](api, cloudOperation("send_order_status", http.MethodPost, "/api/v1/sessions/{session_id}/messages/order-status"))
}
