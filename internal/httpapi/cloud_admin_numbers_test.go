package httpapi

import (
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"testing"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/store"
)

const (
	adminCloudToken = "EAAG-test-access-token" // matches seedCloudSession
	adminCloudPhone = "pn-cloud-main"
	adminCloudWABA  = "waba-cloud-main"
)

// adminOp describes one of the seven phone-number admin operations for the
// shared happy-path, Meta-error and session-guard tables.
type adminOp struct {
	name       string
	method     string
	endpoint   string // path after /api/v1/sessions/{session_id}
	body       any
	wantMethod string
	wantPath   string // Graph path under /{version}/
	wantQuery  url.Values
	wantBody   map[string]any
	noBody     bool
}

func adminPhoneNumberOps() []adminOp {
	return []adminOp{
		{
			name:       "register_phone",
			method:     http.MethodPost,
			endpoint:   "/cloud/register",
			body:       map[string]any{"pin": "123456"},
			wantMethod: http.MethodPost,
			wantPath:   "/v21.0/" + adminCloudPhone + "/register",
			wantBody:   map[string]any{"messaging_product": "whatsapp", "pin": "123456"},
		},
		{
			name:       "deregister_phone",
			method:     http.MethodPost,
			endpoint:   "/cloud/deregister",
			body:       nil,
			wantMethod: http.MethodPost,
			wantPath:   "/v21.0/" + adminCloudPhone + "/deregister",
			noBody:     true,
		},
		{
			name:       "request_code",
			method:     http.MethodPost,
			endpoint:   "/cloud/request-code",
			body:       map[string]any{"code_method": "VOICE"},
			wantMethod: http.MethodPost,
			wantPath:   "/v21.0/" + adminCloudPhone + "/request_code",
			wantBody:   map[string]any{"code_method": "VOICE", "locale": "en_US"},
		},
		{
			name:       "verify_code",
			method:     http.MethodPost,
			endpoint:   "/cloud/verify-code",
			body:       map[string]any{"code": "654321"},
			wantMethod: http.MethodPost,
			wantPath:   "/v21.0/" + adminCloudPhone + "/verify_code",
			wantBody:   map[string]any{"code": "654321"},
		},
		{
			name:       "set_two_step_pin",
			method:     http.MethodPost,
			endpoint:   "/cloud/two-step-pin",
			body:       map[string]any{"pin": "012345"},
			wantMethod: http.MethodPost,
			wantPath:   "/v21.0/" + adminCloudPhone,
			wantBody:   map[string]any{"pin": "012345"},
		},
		{
			name:       "get_phone_number",
			method:     http.MethodGet,
			endpoint:   "/cloud/phone-number",
			wantMethod: http.MethodGet,
			wantPath:   "/v21.0/" + adminCloudPhone,
			wantQuery:  url.Values{"fields": {cloudGetPhoneNumberFields}},
		},
		{
			name:       "list_phone_numbers",
			method:     http.MethodGet,
			endpoint:   "/cloud/phone-numbers",
			wantMethod: http.MethodGet,
			wantPath:   "/v21.0/" + adminCloudWABA + "/phone_numbers",
			wantQuery:  url.Values{"fields": {cloudListPhoneNumbersFields}},
		},
	}
}

func sessionPath(sessionID, endpoint string) string {
	return "/api/v1/sessions/" + sessionID + endpoint
}

// seedCloudNumberSession creates a whatsapp_cloud session with arbitrary
// credentials, for the invalid-ID and missing-credentials cases the shared
// seedCloudSession helper cannot express.
func seedCloudNumberSession(t *testing.T, a *app.App, id, waba, phone, token string) {
	t.Helper()
	if _, err := a.DB.CreateSession(t.Context(), id, nil, t.TempDir()); err != nil {
		t.Fatalf("create cloud session %s: %v", id, err)
	}
	if err := a.DB.SaveCloudCredentials(t.Context(), id, store.CloudCredentials{
		WABAID:        waba,
		PhoneNumberID: phone,
		AccessToken:   token,
	}); err != nil {
		t.Fatalf("save cloud credentials %s: %v", id, err)
	}
}

func assertGraphQuery(t *testing.T, raw string, want url.Values) {
	t.Helper()
	got, err := url.ParseQuery(raw)
	if err != nil {
		t.Fatalf("parse graph query %q: %v", raw, err)
	}
	if want == nil {
		if len(got) != 0 {
			t.Fatalf("graph query = %q, want none", raw)
		}
		return
	}
	if got.Encode() != want.Encode() {
		t.Fatalf("graph query = %q, want %q", got.Encode(), want.Encode())
	}
}

func TestCloudAdminNumbersHappyPath(t *testing.T) {
	for _, tc := range adminPhoneNumberOps() {
		t.Run(tc.name, func(t *testing.T) {
			srv, _, fg := newTestServerWithCloud(t)
			fg.Script(http.StatusOK, `{"ok":true,"value":7}`)

			rec := cloudRequest(t, srv, tc.method, sessionPath("cloud-main", tc.endpoint), tc.body, true)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
			}

			// Meta's JSON must be returned verbatim, not re-wrapped.
			var got map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("response is not Meta's raw JSON (body %s): %v", rec.Body.String(), err)
			}
			if got["ok"] != true || got["value"] != float64(7) {
				t.Fatalf("response body = %s, want Meta JSON verbatim", rec.Body.String())
			}

			req := fg.Request(t, 1, tc.wantMethod, tc.wantPath)
			if auth := req.Header.Get("Authorization"); auth != "Bearer "+adminCloudToken {
				t.Fatalf("Authorization = %q, want bearer token", auth)
			}
			assertGraphQuery(t, req.RawQuery, tc.wantQuery)

			if tc.noBody {
				if len(req.Body) != 0 {
					t.Fatalf("graph request body = %q, want empty", req.Body)
				}
			}
			if tc.wantBody != nil {
				var body map[string]any
				if err := json.Unmarshal(req.Body, &body); err != nil {
					t.Fatalf("decode graph body %q: %v", req.Body, err)
				}
				if !reflect.DeepEqual(body, tc.wantBody) {
					t.Fatalf("graph body = %#v, want %#v", body, tc.wantBody)
				}
			}
			if fg.Count() != 1 {
				t.Fatalf("graph saw %d requests, want 1", fg.Count())
			}
		})
	}
}

func TestCloudRegisterPhoneOptionalFields(t *testing.T) {
	srv, _, fg := newTestServerWithCloud(t)
	fg.Script(http.StatusOK, `{"id":"pn-cloud-main"}`)

	body := map[string]any{
		"pin":                      "123456",
		"data_localization_region": "ID",
		"backup":                   map[string]any{"data": "blob", "password": "secret"},
		"ignored_extra":            true,
	}
	rec := cloudRequest(t, srv, http.MethodPost, sessionPath("cloud-main", "/cloud/register"), body, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}

	req := fg.Request(t, 1, http.MethodPost, "/v21.0/"+adminCloudPhone+"/register")
	var got map[string]any
	if err := json.Unmarshal(req.Body, &got); err != nil {
		t.Fatalf("decode graph body %q: %v", req.Body, err)
	}
	want := map[string]any{
		"messaging_product":        "whatsapp",
		"pin":                      "123456",
		"data_localization_region": "ID",
		"backup":                   map[string]any{"data": "blob", "password": "secret"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("graph body = %#v, want %#v", got, want)
	}
}

func TestCloudAdminNumbersMetaErrorMapping(t *testing.T) {
	for _, tc := range adminPhoneNumberOps() {
		t.Run(tc.name, func(t *testing.T) {
			srv, _, fg := newTestServerWithCloud(t)
			fg.Script(http.StatusBadRequest, `{"error":{"message":"nope"}}`)

			rec := cloudRequest(t, srv, tc.method, sessionPath("cloud-main", tc.endpoint), tc.body, true)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
			}
			env := decodeErrorEnvelope(t, rec)
			want := `Meta rejected the request (400): {"error":{"message":"nope"}}`
			if env.Error.Message != want {
				t.Fatalf("error message = %q, want %q", env.Error.Message, want)
			}
			if env.Error.Code != http.StatusBadRequest || env.Success {
				t.Fatalf("error envelope = %+v", env)
			}
		})
	}
}

func TestCloudAdminNumbersMetaServerError(t *testing.T) {
	srv, _, fg := newTestServerWithCloud(t)
	fg.Script(http.StatusBadGateway, `{"error":"upstream"}`)

	rec := cloudRequest(t, srv, http.MethodGet, sessionPath("cloud-main", "/cloud/phone-number"), nil, true)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 (body %s)", rec.Code, rec.Body.String())
	}
	env := decodeErrorEnvelope(t, rec)
	want := `Meta call failed: cloud API returned 502: {"error":"upstream"}`
	if env.Error.Message != want {
		t.Fatalf("error message = %q, want %q", env.Error.Message, want)
	}
}

func TestCloudAdminNumbersValidation(t *testing.T) {
	cases := []struct {
		name      string
		setup     func(t *testing.T, a *app.App)
		sessionID string
		method    string
		endpoint  string
		body      any
		wantMsg   string
	}{
		{
			name:      "register pin too short",
			sessionID: "cloud-main",
			method:    http.MethodPost,
			endpoint:  "/cloud/register",
			body:      map[string]any{"pin": "12345"},
			wantMsg:   "pin must be exactly 6 digits",
		},
		{
			name:      "register pin not digits",
			sessionID: "cloud-main",
			method:    http.MethodPost,
			endpoint:  "/cloud/register",
			body:      map[string]any{"pin": "12a456"},
			wantMsg:   "pin must be exactly 6 digits",
		},
		{
			name:      "two-step pin not digits",
			sessionID: "cloud-main",
			method:    http.MethodPost,
			endpoint:  "/cloud/two-step-pin",
			body:      map[string]any{"pin": "12345x"},
			wantMsg:   "pin must be exactly 6 digits",
		},
		{
			name:      "request-code bad method",
			sessionID: "cloud-main",
			method:    http.MethodPost,
			endpoint:  "/cloud/request-code",
			body:      map[string]any{"code_method": "EMAIL"},
			wantMsg:   "code_method must be one of SMS, VOICE",
		},
		{
			name: "list phone numbers invalid stored waba",
			setup: func(t *testing.T, a *app.App) {
				seedCloudNumberSession(t, a, "cloud-bad-waba", "bad/waba", "pn-bad", "tok")
			},
			sessionID: "cloud-bad-waba",
			method:    http.MethodGet,
			endpoint:  "/cloud/phone-numbers",
			wantMsg:   "session has no waba_id; set it via POST /cloud/connect",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, a, fg := newTestServerWithCloud(t)
			if tc.setup != nil {
				tc.setup(t, a)
			}
			rec := cloudRequest(t, srv, tc.method, sessionPath(tc.sessionID, tc.endpoint), tc.body, true)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
			}
			env := decodeErrorEnvelope(t, rec)
			if env.Error.Message != tc.wantMsg {
				t.Fatalf("error message = %q, want %q", env.Error.Message, tc.wantMsg)
			}
			if fg.Count() != 0 {
				t.Fatalf("graph saw %d requests, want none for a rejected input", fg.Count())
			}
		})
	}
}

func TestCloudAdminNumbersSessionGuards(t *testing.T) {
	for _, tc := range adminPhoneNumberOps() {
		t.Run(tc.name+"/not cloud", func(t *testing.T) {
			srv, _, fg := newTestServerWithCloud(t)
			rec := cloudRequest(t, srv, tc.method, sessionPath("web-main", tc.endpoint), tc.body, true)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
			}
			env := decodeErrorEnvelope(t, rec)
			if env.Error.Message != "Not a whatsapp_cloud session" {
				t.Fatalf("error message = %q", env.Error.Message)
			}
			if fg.Count() != 0 {
				t.Fatalf("graph saw %d requests, want none", fg.Count())
			}
		})

		t.Run(tc.name+"/unknown session", func(t *testing.T) {
			srv, _, fg := newTestServerWithCloud(t)
			rec := cloudRequest(t, srv, tc.method, sessionPath("ghost", tc.endpoint), tc.body, true)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404 (body %s)", rec.Code, rec.Body.String())
			}
			if fg.Count() != 0 {
				t.Fatalf("graph saw %d requests, want none", fg.Count())
			}
		})
	}
}

func TestCloudAdminNumbersMissingCredentials(t *testing.T) {
	for _, tc := range adminPhoneNumberOps() {
		t.Run(tc.name, func(t *testing.T) {
			srv, a, fg := newTestServerWithCloud(t)
			seedCloudNumberSession(t, a, "cloud-nocreds", "waba-x", "pn-x", "")

			rec := cloudRequest(t, srv, tc.method, sessionPath("cloud-nocreds", tc.endpoint), tc.body, true)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
			}
			env := decodeErrorEnvelope(t, rec)
			want := "Cloud credentials are not configured for session: cloud-nocreds"
			if env.Error.Message != want {
				t.Fatalf("error message = %q, want %q", env.Error.Message, want)
			}
			if fg.Count() != 0 {
				t.Fatalf("graph saw %d requests, want none", fg.Count())
			}
		})
	}
}
