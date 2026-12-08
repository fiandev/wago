package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/fiandev/wago/internal/app"
)

// Cloud API routes that exist in the Rust service but are deliberately absent
// from api/openapi.json. They are mounted as plain chi handlers (not Huma) so
// they never leak into the OpenAPI document. T1/T7 replace the stub bodies.
//
// Auth: authMiddleware exempts only ".../cloud/webhook" and
// ".../cloud/flow-endpoint/exchange" (see middleware.go isAuthExempt), so the
// media proxy routes remain bearer-protected exactly like Rust.

const cloudRawBasePath = "/api/v1/sessions/{session_id}/cloud"

// NewCloudWebhookVerifyHandler handles GET .../cloud/webhook, Meta's
// verification handshake.
//
// TODO(cloud-T1): implement the hub.mode/hub.verify_token/hub.challenge
// handshake.
func NewCloudWebhookVerifyHandler(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cloudRawNotImplemented(w, "Cloud webhook verification")
	}
}

// NewCloudWebhookReceiveHandler handles POST .../cloud/webhook, Meta's signed
// message/status delivery.
//
// TODO(cloud-T1): verify X-Hub-Signature-256 and normalize into the shared
// message event.
func NewCloudWebhookReceiveHandler(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cloudRawNotImplemented(w, "Cloud webhook receive")
	}
}

// NewCloudMediaUploadHandler handles POST .../cloud/media (multipart, field
// "file").
//
// TODO(cloud-T1): implement Graph media upload.
func NewCloudMediaUploadHandler(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cloudRawNotImplemented(w, "Cloud media upload")
	}
}

// NewCloudMediaGetHandler handles GET .../cloud/media/{media_id}.
//
// TODO(cloud-T1): resolve a media ID to its Graph download URL.
func NewCloudMediaGetHandler(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cloudRawNotImplemented(w, "Cloud media lookup")
	}
}

// NewCloudMediaDeleteHandler handles DELETE .../cloud/media/{media_id}.
//
// TODO(cloud-T1): implement Graph media deletion.
func NewCloudMediaDeleteHandler(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cloudRawNotImplemented(w, "Cloud media delete")
	}
}

// NewCloudMediaDownloadHandler handles GET .../cloud/media/{media_id}/download.
//
// TODO(cloud-T1): stream the authenticated Graph download.
func NewCloudMediaDownloadHandler(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cloudRawNotImplemented(w, "Cloud media download")
	}
}

// NewCloudFlowEndpointExchangeHandler handles POST .../cloud/flow-endpoint/exchange,
// the Flows Data Exchange endpoint Meta calls without a waxum token.
//
// TODO(cloud-T7): decrypt (RSA-OAEP + AES-128-GCM, flipped IV), forward through
// the SSRF guard, re-encrypt and respond.
func NewCloudFlowEndpointExchangeHandler(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cloudRawNotImplemented(w, "Cloud flow endpoint exchange")
	}
}

// registerCloudRawRoutes mounts the six non-OpenAPI routes. Call this on the
// authenticated apiRouter: the webhook and exchange paths are exempt via
// isAuthExempt, everything else keeps the bearer middleware.
func registerCloudRawRoutes(r chi.Router, a *app.App) {
	r.Get(cloudRawBasePath+"/webhook", NewCloudWebhookVerifyHandler(a))
	r.Post(cloudRawBasePath+"/webhook", NewCloudWebhookReceiveHandler(a))

	r.Post(cloudRawBasePath+"/media", NewCloudMediaUploadHandler(a))
	r.Get(cloudRawBasePath+"/media/{media_id}", NewCloudMediaGetHandler(a))
	r.Delete(cloudRawBasePath+"/media/{media_id}", NewCloudMediaDeleteHandler(a))
	r.Get(cloudRawBasePath+"/media/{media_id}/download", NewCloudMediaDownloadHandler(a))

	r.Post(cloudRawBasePath+"/flow-endpoint/exchange", NewCloudFlowEndpointExchangeHandler(a))
}

func cloudRawNotImplemented(w http.ResponseWriter, feature string) {
	writeError(w, http.StatusNotImplemented, feature+" is not implemented: it is implemented by a later cloud task")
}
