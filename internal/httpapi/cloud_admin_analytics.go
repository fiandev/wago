package httpapi

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
)

// Cloud API analytics, credit sharing, blocking, subscriptions and QR codes
// (T5).
//
// TODO(cloud-T5): implement messaging/conversation analytics, credit lines and
// sharing, blocked users, subscribed apps, and QR codes.
func registerCloudAdminAnalyticsRoutes(api huma.API, a *app.App) {
	_ = a
	registerCloudStub[cloudAnalyticsInput](api, cloudOperation("analytics", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/analytics"))
	registerCloudStub[cloudConversationAnalyticsInput](api, cloudOperation("conversation_analytics", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/conversation-analytics"))
	registerCloudStub[cloudInSession](api, cloudOperation("credit_lines", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/credit-lines"))
	registerCloudStub[cloudInSessionCreditLine](api, cloudOperation("credit_line_allocations", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/credit-lines/{credit_line_id}/allocations"))
	registerCloudStub[cloudInSessionBody](api, cloudOperation("share_credit_line", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/credit-sharing"))
	registerCloudStub[cloudInSessionAllocation](api, cloudOperation("get_credit_sharing", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/credit-sharing/{allocation_config_id}"))
	registerCloudStub[cloudInSessionAllocation](api, cloudOperation("revoke_credit_sharing", http.MethodDelete, "/api/v1/sessions/{session_id}/cloud/credit-sharing/{allocation_config_id}"))
	registerCloudStub[cloudInSession](api, cloudOperation("list_blocked_users", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/blocked-users"))
	registerCloudStub[cloudInSessionBody](api, cloudOperation("block_users", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/blocked-users"))
	registerCloudStub[cloudInSessionBody](api, cloudOperation("unblock_users", http.MethodDelete, "/api/v1/sessions/{session_id}/cloud/blocked-users"))
	registerCloudStub[cloudInSession](api, cloudOperation("list_subscribed_apps", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/subscribed-apps"))
	registerCloudStub[cloudInSessionBody](api, cloudOperation("subscribe_app", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/subscribed-apps"))
	registerCloudStub[cloudInSession](api, cloudOperation("unsubscribe_app", http.MethodDelete, "/api/v1/sessions/{session_id}/cloud/subscribed-apps"))
	registerCloudStub[cloudListQRCodesInput](api, cloudOperation("list_qr_codes", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/qr-codes"))
	registerCloudStub[cloudInSessionBody](api, cloudOperation("create_qr_code", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/qr-codes"))
	registerCloudStub[cloudGetQRCodeInput](api, cloudOperation("get_qr_code", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/qr-codes/{code}"))
	registerCloudStub[cloudInSessionCodeBody](api, cloudOperation("update_qr_code", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/qr-codes/{code}"))
	registerCloudStub[cloudInSessionCode](api, cloudOperation("delete_qr_code", http.MethodDelete, "/api/v1/sessions/{session_id}/cloud/qr-codes/{code}"))
}
