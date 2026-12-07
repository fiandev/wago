package httpapi

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
)

// Cloud API session connection (T1).
//
// TODO(cloud-T1): replace these stubs with connect_cloud (store credentials,
// drop any WA runtime) and embedded signup exchange. The Meta webhook and
// media raw routes live in cloud_raw.go.
func registerCloudConnectionRoutes(api huma.API, a *app.App) {
	_ = a
	registerCloudStub[cloudInSessionBody](api, cloudOperation("connect_cloud", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/connect"))
	registerCloudStub[cloudInSessionBody](api, cloudOperation("embedded_signup_exchange", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/embedded-signup/exchange"))
}
