package httpapi

// Meta Cloud API webhook endpoints (unauthenticated, non-OpenAPI).
//
// GET is Meta's verification handshake; POST is a signed delivery. Both are
// mounted on the authenticated chi router but exempted by isAuthExempt because
// Meta only ever presents its X-Hub-Signature-256 header, never a waxum token.

import (
	"errors"
	"io"
	"net/http"
	"net/url"

	"github.com/go-chi/chi/v5"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/cloud"
)

// NewCloudWebhookVerifyHandler handles GET .../cloud/webhook, Meta's
// verification handshake.
func NewCloudWebhookVerifyHandler(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		creds, err := cloudCredentialsForWebhook(r.Context(), a, chi.URLParam(r, "session_id"))
		if err != nil {
			writeMappedCloudError(w, a, err)
			return
		}

		params := r.URL.Query()
		challenge, ok := cloud.VerifyMetaChallenge(
			creds.WebhookVerifyToken,
			queryPtr(params, "hub.mode"),
			queryPtr(params, "hub.verify_token"),
			queryPtr(params, "hub.challenge"),
		)
		if !ok {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, "verification failed")
			return
		}

		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, challenge)
	}
}

// NewCloudWebhookReceiveHandler handles POST .../cloud/webhook, Meta's signed
// message/status delivery. Signature verification happens before parsing.
func NewCloudWebhookReceiveHandler(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sessionID := chi.URLParam(r, "session_id")
		creds, err := cloudCredentialsForWebhook(r.Context(), a, sessionID)
		if err != nil {
			writeMappedCloudError(w, a, err)
			return
		}

		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, cloudWebhookMaxBodyBytes))
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				return
			}
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		if err := cloud.VerifyMetaSignature(creds.AppSecret, body, r.Header.Get("X-Hub-Signature-256")); err != nil {
			if a.Logger != nil {
				a.Logger.Warn("cloud webhook: signature verification failed", "session_id", sessionID)
			}
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		messages, statuses, err := cloud.NormalizePayload(body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		for _, message := range messages {
			a.DeliverCloudEvent(r.Context(), sessionID, "message", message, message.DedupeKey())
		}
		for _, status := range statuses {
			a.DeliverCloudEvent(r.Context(), sessionID, "receipt", status, status.DedupeKey())
		}

		w.WriteHeader(http.StatusOK)
	}
}

func queryPtr(values url.Values, key string) *string {
	if !values.Has(key) {
		return nil
	}
	v := values.Get(key)
	return &v
}
