package httpapi

// WhatsApp Flows Data Exchange endpoint (POST .../cloud/flow-endpoint/exchange).
//
// Meta calls this route directly while a user is inside a Flow, so it is exempt
// from bearer auth (see middleware.go isAuthExempt) and absent from
// api/openapi.json; it is mounted as a plain chi handler. Two things stand in
// for a waxum token: the X-Hub-Signature-256 HMAC over the raw body (keyed by
// the session's app secret, checked first) and the RSA/AES-GCM envelope itself.
//
// Status codes mirror src/api/cloud/flows/handlers.rs:
//   - 404 unknown cloud session / flow endpoint not configured;
//   - 432 bad signature;
//   - 400 invalid JSON / malformed envelope;
//   - 421 any other decryption failure (Meta then re-fetches the public key);
//   - 503 non-ping with no forward URL configured;
//   - 502 the configured forward handler failed;
//   - 500 response encryption failed;
//   - 200 + base64 text/plain body otherwise.
//
// Non-ping requests are forwarded as JSON to the session's stored forward URL
// through netguard.NewSafeHTTPClient only, so a URL that re-resolves to a
// private address after configuration is still refused.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/cloud"
	"github.com/fiandev/wago/internal/netguard"
)

const (
	// cloudFlowExchangeMaxBodyBytes caps the Meta envelope. Meta's Flow
	// requests are small; this mirrors axum's 2 MiB default body limit.
	cloudFlowExchangeMaxBodyBytes = 2 << 20

	// Meta's Flow endpoint status codes.
	cloudFlowStatusBadSignature  = 432
	cloudFlowStatusDecryptFailed = 421

	cloudFlowForwardTimeout     = 10 * time.Second
	cloudFlowForwardMaxBody     = 8 << 20
	cloudFlowExchangeSessionKey = "X-Waxum-Session-Id"
)

// newCloudFlowForwardClient returns the SSRF-safe client used to reach the
// configured forward URL. It is a variable only so tests can substitute a
// client that reaches a loopback httptest server; production always dials
// through netguard.NewSafeHTTPClient.
var newCloudFlowForwardClient = func() *http.Client {
	return netguard.NewSafeHTTPClient(cloudFlowForwardTimeout)
}

// cloudFlowPlain writes Meta's plain-text error body.
func cloudFlowPlain(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

// NewCloudFlowEndpointExchangeHandler handles POST
// .../cloud/flow-endpoint/exchange, the Flows Data Exchange endpoint Meta calls
// without a waxum token.
func NewCloudFlowEndpointExchangeHandler(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sessionID := chi.URLParam(r, "session_id")

		creds, err := a.DB.GetCloudCredentials(r.Context(), sessionID)
		if err != nil {
			cloudFlowPlain(w, http.StatusNotFound, "unknown cloud session")
			return
		}
		if creds.FlowPrivateKey == nil || *creds.FlowPrivateKey == "" {
			cloudFlowPlain(w, http.StatusNotFound, "flow endpoint not configured")
			return
		}

		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, cloudFlowExchangeMaxBodyBytes))
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				cloudFlowPlain(w, http.StatusRequestEntityTooLarge, "request body too large")
				return
			}
			cloudFlowPlain(w, http.StatusBadRequest, "invalid request body")
			return
		}

		if err := cloud.VerifyMetaSignature(creds.AppSecret, body, r.Header.Get("X-Hub-Signature-256")); err != nil {
			if a.Logger != nil {
				a.Logger.Warn("flow endpoint: signature verification failed", "session_id", sessionID)
			}
			cloudFlowPlain(w, cloudFlowStatusBadSignature, "invalid signature")
			return
		}

		if !json.Valid(body) {
			cloudFlowPlain(w, http.StatusBadRequest, "invalid JSON")
			return
		}

		decrypted, err := cloud.DecryptFlowRequest(*creds.FlowPrivateKey, body)
		if err != nil {
			if errors.Is(err, cloud.ErrFlowMalformed) {
				cloudFlowPlain(w, http.StatusBadRequest, "malformed request")
				return
			}
			if a.Logger != nil {
				a.Logger.Warn("flow endpoint: decryption failed", "session_id", sessionID, "error", err)
			}
			cloudFlowPlain(w, cloudFlowStatusDecryptFailed, "decryption failed")
			return
		}

		var reply any
		if cloud.IsFlowPing(decrypted.Body) {
			reply = cloud.FlowPingResponse()
		} else {
			if creds.FlowForwardURL == nil || *creds.FlowForwardURL == "" {
				if a.Logger != nil {
					a.Logger.Warn("flow endpoint: no forward_url configured for a non-ping request", "session_id", sessionID)
				}
				cloudFlowPlain(w, http.StatusServiceUnavailable, "no flow handler configured")
				return
			}
			forwarded, err := forwardFlowRequest(r.Context(), *creds.FlowForwardURL, sessionID, decrypted.Body)
			if err != nil {
				if a.Logger != nil {
					a.Logger.Warn("flow endpoint: forward failed", "session_id", sessionID, "error", err)
				}
				cloudFlowPlain(w, http.StatusBadGateway, "flow handler failed")
				return
			}
			reply = forwarded
		}

		ciphertext, err := cloud.EncryptFlowResponse(*creds.FlowPrivateKey, decrypted, reply)
		if err != nil {
			cloudFlowPlain(w, http.StatusInternalServerError, "encryption failed")
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(ciphertext)
	}
}

// forwardFlowRequest POSTs a decrypted Flow request as JSON to the business's
// handler and returns its JSON reply. The SSRF-safe client validates the target
// at dial time, so a stale/rebound forward URL is still refused.
func forwardFlowRequest(ctx context.Context, target, sessionID string, body json.RawMessage) (json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(cloudFlowExchangeSessionKey, sessionID)

	resp, err := newCloudFlowForwardClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("handler returned %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, cloudFlowForwardMaxBody+1))
	if err != nil {
		return nil, err
	}
	if len(data) > cloudFlowForwardMaxBody {
		return nil, fmt.Errorf("handler response exceeds %d bytes", cloudFlowForwardMaxBody)
	}
	if !json.Valid(data) {
		return nil, fmt.Errorf("handler returned invalid JSON")
	}
	return json.RawMessage(data), nil
}
