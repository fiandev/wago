package httpapi

// WhatsApp Cloud API session connection.
//
// `connect_cloud` attaches Meta credentials to an existing session and flips
// its provider to whatsapp_cloud. Cloud sessions have no persistent protocol
// client, so this never goes through lifecycle.go; it writes the credential row
// directly and drops any whatsapp_web runtime that happened to be running.
//
// `embedded_signup_exchange` performs the three Embedded Signup "Step 2" Graph
// calls (code-for-token, subscribe app to WABA, list phone numbers) and returns
// the not-yet-persisted access token so the caller can finish with connect.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/cloud"
	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/store"
)

// connectCloudRequest mirrors ConnectCloudRequest in
// src/api/cloud/connection/models.rs. Secrets are accepted here but never
// echoed back: model.SessionInfo omits them entirely.
type connectCloudRequest struct {
	WABAID             string   `json:"waba_id" required:"true"`
	PhoneNumberID      string   `json:"phone_number_id" required:"true"`
	BusinessID         *string  `json:"business_id,omitempty"`
	AccessToken        string   `json:"access_token" required:"true"`
	AppID              *string  `json:"app_id,omitempty"`
	AppSecret          string   `json:"app_secret" required:"true"`
	WebhookVerifyToken string   `json:"webhook_verify_token" required:"true"`
	_                  struct{} `json:"-" additionalProperties:"true"`
}

type connectCloudResponse struct {
	Session model.SessionInfo `json:"session"`
}

// embeddedSignupExchangeRequest mirrors EmbeddedSignupExchangeRequest.
type embeddedSignupExchangeRequest struct {
	Code      string   `json:"code" required:"true"`
	AppID     string   `json:"app_id" required:"true"`
	AppSecret string   `json:"app_secret" required:"true"`
	WABAID    string   `json:"waba_id" required:"true"`
	_         struct{} `json:"-" additionalProperties:"true"`
}

type embeddedSignupExchangeResponse struct {
	AccessToken  string          `json:"access_token"`
	WABAID       string          `json:"waba_id"`
	PhoneNumbers json.RawMessage `json:"phone_numbers"`
}

type connectCloudInput struct {
	SessionID string `path:"session_id"`
	Body      connectCloudRequest
}

type embeddedSignupExchangeInput struct {
	SessionID string `path:"session_id"`
	Body      embeddedSignupExchangeRequest
}

func registerCloudConnectionRoutes(api huma.API, a *app.App) {
	huma.Register(api, cloudOperation("connect_cloud", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/connect"), connectCloudHandler(a))
	huma.Register(api, cloudOperation("embedded_signup_exchange", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/embedded-signup/exchange"), embeddedSignupExchangeHandler(a))
}

func connectCloudHandler(a *app.App) func(context.Context, *connectCloudInput) (*struct{ Body connectCloudResponse }, error) {
	return func(ctx context.Context, input *connectCloudInput) (*struct{ Body connectCloudResponse }, error) {
		sess, err := a.DB.GetSession(ctx, input.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if sess == nil {
			return nil, MapError(a.Logger, &model.NotFoundError{Kind: "Session", ID: input.SessionID})
		}

		creds := store.CloudCredentials{
			WABAID:             input.Body.WABAID,
			PhoneNumberID:      input.Body.PhoneNumberID,
			BusinessID:         input.Body.BusinessID,
			AccessToken:        input.Body.AccessToken,
			AppID:              input.Body.AppID,
			AppSecret:          input.Body.AppSecret,
			WebhookVerifyToken: input.Body.WebhookVerifyToken,
		}
		if err := a.DB.SaveCloudCredentials(ctx, input.SessionID, creds); err != nil {
			return nil, MapError(a.Logger, err)
		}

		// A Cloud session must not keep a whatsapp_web client (which would
		// otherwise keep asking for a QR scan next to the Cloud credentials).
		if rt := a.Sessions.Get(input.SessionID); rt != nil {
			if client := rt.GetClient(); client != nil {
				_ = client.Close()
			}
			a.Sessions.Remove(input.SessionID)
		}

		updated, err := a.DB.GetSession(ctx, input.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if updated == nil {
			return nil, MapError(a.Logger, &model.NotFoundError{Kind: "Session", ID: input.SessionID})
		}
		return &struct{ Body connectCloudResponse }{Body: connectCloudResponse{Session: *updated}}, nil
	}
}

func embeddedSignupExchangeHandler(a *app.App) func(context.Context, *embeddedSignupExchangeInput) (*struct {
	Body embeddedSignupExchangeResponse
}, error) {
	return func(ctx context.Context, input *embeddedSignupExchangeInput) (*struct {
		Body embeddedSignupExchangeResponse
	}, error) {
		client := a.Cloud.Client()

		// GET /{version}/oauth/access_token?client_id=&client_secret=&code=
		tokenRaw, err := client.Get(ctx, cloud.Credentials{}, "oauth/access_token", url.Values{
			"client_id":     {input.Body.AppID},
			"client_secret": {input.Body.AppSecret},
			"code":          {input.Body.Code},
		})
		if err != nil {
			return nil, apiErr(http.StatusInternalServerError, "embedded signup token exchange failed: "+err.Error())
		}
		var tokenResp struct {
			AccessToken string `json:"access_token"`
		}
		if err := json.Unmarshal(tokenRaw, &tokenResp); err != nil {
			return nil, apiErr(http.StatusInternalServerError, "embedded signup token exchange failed: "+err.Error())
		}
		if tokenResp.AccessToken == "" {
			return nil, apiErr(http.StatusInternalServerError, "token exchange response had no access_token")
		}

		creds := cloud.Credentials{AccessToken: tokenResp.AccessToken, WABAID: input.Body.WABAID}
		if _, err := client.Post(ctx, creds, input.Body.WABAID+"/subscribed_apps", nil, nil); err != nil {
			return nil, apiErr(http.StatusInternalServerError, "failed to subscribe app to WABA: "+err.Error())
		}

		phoneNumbers, err := client.Get(ctx, creds, input.Body.WABAID+"/phone_numbers", nil)
		if err != nil {
			return nil, apiErr(http.StatusInternalServerError, "failed to list WABA phone numbers: "+err.Error())
		}

		return &struct {
			Body embeddedSignupExchangeResponse
		}{Body: embeddedSignupExchangeResponse{
			AccessToken:  tokenResp.AccessToken,
			WABAID:       input.Body.WABAID,
			PhoneNumbers: phoneNumbers,
		}}, nil
	}
}
