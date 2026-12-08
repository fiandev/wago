package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/fiandev/wago/internal/model"
)

func TestConnectCloudPersistsCredentials(t *testing.T) {
	srv, a, _ := newTestServerWithCloud(t)

	rec := cloudRequest(t, srv, http.MethodPost, "/api/v1/sessions/cloud-main/cloud/connect", map[string]any{
		"waba_id":              "waba-new",
		"phone_number_id":      "pn-new",
		"business_id":          "biz-new",
		"access_token":         "EAAG-new-token",
		"app_id":               "app-new",
		"app_secret":           "secret-new",
		"webhook_verify_token": "verify-new",
	}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("connect: %d %s", rec.Code, rec.Body.String())
	}

	var out struct {
		Session model.SessionInfo `json:"session"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.Session.Provider != model.ProviderCloud {
		t.Errorf("provider = %q", out.Session.Provider)
	}
	if out.Session.CloudWabaID == nil || *out.Session.CloudWabaID != "waba-new" {
		t.Errorf("cloud_waba_id = %v", out.Session.CloudWabaID)
	}
	if out.Session.CloudPhoneNumberID == nil || *out.Session.CloudPhoneNumberID != "pn-new" {
		t.Errorf("cloud_phone_number_id = %v", out.Session.CloudPhoneNumberID)
	}

	creds, err := a.DB.GetCloudCredentials(t.Context(), "cloud-main")
	if err != nil {
		t.Fatalf("GetCloudCredentials: %v", err)
	}
	if creds.AccessToken != "EAAG-new-token" || creds.AppSecret != "secret-new" || creds.WebhookVerifyToken != "verify-new" {
		t.Errorf("credentials not persisted: %+v", creds)
	}

	body := rec.Body.String()
	for _, secret := range []string{"EAAG-new-token", "secret-new", "verify-new"} {
		if strings.Contains(body, secret) {
			t.Errorf("response echoed secret %q: %s", secret, body)
		}
	}
}

func TestConnectCloudConvertsWebSession(t *testing.T) {
	srv, a, _ := newTestServerWithCloud(t)

	rec := cloudRequest(t, srv, http.MethodPost, "/api/v1/sessions/web-main/cloud/connect", map[string]any{
		"waba_id":              "waba-web",
		"phone_number_id":      "pn-web",
		"access_token":         "tok",
		"app_secret":           "secret",
		"webhook_verify_token": "verify",
	}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("connect web session: %d %s", rec.Code, rec.Body.String())
	}
	sess, err := a.DB.GetSession(t.Context(), "web-main")
	if err != nil || sess == nil {
		t.Fatalf("GetSession: %v %v", sess, err)
	}
	if sess.Provider != model.ProviderCloud {
		t.Fatalf("provider = %q, want whatsapp_cloud", sess.Provider)
	}
}

func TestConnectCloudUnknownAndValidation(t *testing.T) {
	srv, _, _ := newTestServerWithCloud(t)

	rec := cloudRequest(t, srv, http.MethodPost, "/api/v1/sessions/missing/cloud/connect", map[string]any{
		"waba_id": "w", "phone_number_id": "p", "access_token": "t",
		"app_secret": "s", "webhook_verify_token": "v",
	}, true)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown session = %d, want 404 (%s)", rec.Code, rec.Body.String())
	}

	rec = cloudRequest(t, srv, http.MethodPost, "/api/v1/sessions/cloud-main/cloud/connect", map[string]any{
		"waba_id": "w", "phone_number_id": "p", "app_secret": "s", "webhook_verify_token": "v",
	}, true)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing access_token = %d, want 400 (%s)", rec.Code, rec.Body.String())
	}

	rec = cloudRequest(t, srv, http.MethodPost, "/api/v1/sessions/cloud-main/cloud/connect", nil, false)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated connect = %d, want 401", rec.Code)
	}
}

func TestEmbeddedSignupExchange(t *testing.T) {
	srv, _, fg := newTestServerWithCloud(t)
	fg.Script(200, `{"access_token":"exchanged-token","token_type":"bearer"}`)
	fg.Script(200, `{"success":true}`)
	fg.Script(200, `{"data":[{"id":"pn-1","display_phone_number":"15551234567"}]}`)

	rec := cloudRequest(t, srv, http.MethodPost, "/api/v1/sessions/cloud-main/cloud/embedded-signup/exchange", map[string]any{
		"code":       "oauth-code",
		"app_id":     "app-123",
		"app_secret": "app-secret-123",
		"waba_id":    "waba-123",
	}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("exchange: %d %s", rec.Code, rec.Body.String())
	}

	var out struct {
		AccessToken  string          `json:"access_token"`
		WABAID       string          `json:"waba_id"`
		PhoneNumbers json.RawMessage `json:"phone_numbers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.AccessToken != "exchanged-token" || out.WABAID != "waba-123" {
		t.Errorf("response = %+v", out)
	}
	if !strings.Contains(string(out.PhoneNumbers), `"pn-1"`) {
		t.Errorf("phone_numbers = %s", out.PhoneNumbers)
	}

	req := fg.Request(t, 1, http.MethodGet, "/v21.0/oauth/access_token")
	q := req.RawQuery
	for _, want := range []string{"client_id=app-123", "client_secret=app-secret-123", "code=oauth-code"} {
		if !strings.Contains(q, want) {
			t.Errorf("token exchange query %q missing %q", q, want)
		}
	}
	if got := req.Header.Get("Authorization"); got != "" {
		t.Errorf("token exchange sent Authorization %q, want none", got)
	}

	req = fg.Request(t, 2, http.MethodPost, "/v21.0/waba-123/subscribed_apps")
	if got := req.Header.Get("Authorization"); got != "Bearer exchanged-token" {
		t.Errorf("subscribe Authorization = %q", got)
	}

	req = fg.Request(t, 3, http.MethodGet, "/v21.0/waba-123/phone_numbers")
	if got := req.Header.Get("Authorization"); got != "Bearer exchanged-token" {
		t.Errorf("list numbers Authorization = %q", got)
	}
	if req.RawQuery != "" {
		t.Errorf("list numbers query = %q", req.RawQuery)
	}
}

func TestEmbeddedSignupExchangeFailures(t *testing.T) {
	srv, _, fg := newTestServerWithCloud(t)
	fg.Script(400, `{"error":{"message":"bad code"}}`)

	rec := cloudRequest(t, srv, http.MethodPost, "/api/v1/sessions/cloud-main/cloud/embedded-signup/exchange", map[string]any{
		"code": "bad", "app_id": "app", "app_secret": "secret", "waba_id": "waba",
	}, true)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("token exchange failure = %d, want 500 (%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "embedded signup token exchange failed") {
		t.Errorf("body = %s", rec.Body.String())
	}

	srv, _, fg = newTestServerWithCloud(t)
	fg.Script(200, `{"access_token":"tok"}`)
	fg.Script(500, `{"error":{"message":"subscribe failed"}}`)
	rec = cloudRequest(t, srv, http.MethodPost, "/api/v1/sessions/cloud-main/cloud/embedded-signup/exchange", map[string]any{
		"code": "code", "app_id": "app", "app_secret": "secret", "waba_id": "waba",
	}, true)
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "failed to subscribe app to WABA") {
		t.Fatalf("subscribe failure = %d %s", rec.Code, rec.Body.String())
	}
}

func TestCloudConnectOpenAPIOperations(t *testing.T) {
	srv, _, _ := newTestServerWithCloud(t)
	doc := srv.API.OpenAPI()
	for _, path := range []string{
		"/api/v1/sessions/{session_id}/cloud/connect",
		"/api/v1/sessions/{session_id}/cloud/embedded-signup/exchange",
	} {
		item := doc.Paths[path]
		if item == nil || item.Post == nil {
			t.Fatalf("missing POST %s", path)
		}
	}
	assertCloudContract(t, srv, "connect_cloud", "embedded_signup_exchange")
}
