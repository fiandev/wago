package httpapi

// Flows Data Exchange endpoint placeholder. It is deliberately unauthenticated
// (Meta calls it with no waxum token) and absent from api/openapi.json, so it is
// mounted as a plain chi handler here rather than through Huma.
//
// TODO(cloud-T7): decrypt (RSA-OAEP + AES-128-GCM, flipped IV), forward through
// the SSRF guard, re-encrypt and respond.

import (
	"net/http"

	"github.com/fiandev/wago/internal/app"
)

// NewCloudFlowEndpointExchangeHandler handles POST .../cloud/flow-endpoint/exchange,
// the Flows Data Exchange endpoint Meta calls without a waxum token.
func NewCloudFlowEndpointExchangeHandler(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cloudRawNotImplemented(w, "Cloud flow endpoint exchange")
	}
}
