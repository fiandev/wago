package httpapi

// Cloud API routes that exist in the Rust service but are deliberately absent
// from api/openapi.json. They are mounted as plain chi handlers (not Huma) so
// they never leak into the OpenAPI document.
//
// Auth: authMiddleware exempts only ".../cloud/webhook" and
// ".../cloud/flow-endpoint/exchange" (see middleware.go isAuthExempt), so the
// media proxy routes remain bearer-protected exactly like Rust.

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/cloud"
	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/store"
)

const (
	cloudRawBasePath = "/api/v1/sessions/{session_id}/cloud"

	// cloudWebhookMaxBodyBytes caps a Meta delivery before parsing. Meta's
	// own webhook bodies are small; this mirrors axum's 2 MiB default body
	// limit rather than the 100 MiB media limit.
	cloudWebhookMaxBodyBytes = 2 << 20
)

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

// cloudCredentialsForWebhook resolves the Cloud credential row used to verify a
// Meta delivery. It applies the shared cloud session guard first (unknown
// session -> 404, non-cloud session -> 400) and then loads the app secret /
// verify token, which SessionClient deliberately does not expose.
func cloudCredentialsForWebhook(ctx context.Context, a *app.App, sessionID string) (*store.CloudCredentials, error) {
	if _, err := a.CloudClient(ctx, sessionID); err != nil {
		return nil, err
	}
	creds, err := a.DB.GetCloudCredentials(ctx, sessionID)
	if err != nil {
		if errors.Is(err, store.ErrNoCloudCredentials) {
			return nil, &model.BadRequestError{Message: "Not a whatsapp_cloud session"}
		}
		return nil, err
	}
	return creds, nil
}

// mapCloudAPIError maps a Meta Graph rejection onto the HTTP boundary:
// a 4xx becomes 400 and a 5xx becomes 500, both preserving Graph's text.
// Everything else is left to MapError.
func mapCloudAPIError(err error) error {
	var api *cloud.APIError
	if errors.As(err, &api) {
		status := http.StatusBadRequest
		if api.Status >= 500 {
			status = http.StatusInternalServerError
		}
		return apiErr(status, api.Error())
	}
	return err
}

// writeMappedCloudError converts a domain/Graph error into the project error
// envelope for raw (non-Huma) handlers.
func writeMappedCloudError(w http.ResponseWriter, a *app.App, err error) {
	err = mapCloudAPIError(err)
	mapped := MapError(a.Logger, err)
	var api *APIError
	if errors.As(mapped, &api) {
		writeError(w, api.Detail.Code, api.Detail.Message)
		return
	}
	writeError(w, http.StatusInternalServerError, err.Error())
}
