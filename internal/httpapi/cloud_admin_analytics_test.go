package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"testing"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/store"
)

// seedCloudBusinessSession seeds a cloud session that also has a business_id,
// which the credit-line routes need.
func seedCloudBusinessSession(t *testing.T, a *app.App, id string) {
	t.Helper()
	seedCloudSession(t, a, id)
	err := a.DB.SaveCloudCredentials(t.Context(), id, store.CloudCredentials{
		WABAID:        "waba-" + id,
		PhoneNumberID: "pn-" + id,
		AccessToken:   "EAAG-test-access-token",
		BusinessID:    strPtr("biz-" + id),
	})
	if err != nil {
		t.Fatalf("seed cloud business credentials %s: %v", id, err)
	}
}

func parseCloudQuery(t *testing.T, raw string) url.Values {
	t.Helper()
	values, err := url.ParseQuery(raw)
	if err != nil {
		t.Fatalf("parse graph query %q: %v", raw, err)
	}
	return values
}

func decodeJSONBody(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode json body %s: %v", raw, err)
	}
	return out
}

func assertCloudAuth(t *testing.T, req fakeGraphRequest) {
	t.Helper()
	if got := req.Header.Get("Authorization"); got != "Bearer EAAG-test-access-token" {
		t.Fatalf("Authorization = %q, want bearer token", got)
	}
}

func TestCloudAdminAnalyticsHappyPath(t *testing.T) {
	srv, _, fg := newTestServerWithCloud(t)

	fg.Script(200, `{"data":[{"start":1680503760,"end":1680564980,"sent":7}]}`)
	rec := cloudRequest(t, srv, http.MethodGet,
		"/api/v1/sessions/cloud-main/cloud/analytics?start=1680503760&end=1680564980&granularity=DAY&country_codes=US,BR&phone_numbers=%2B6281",
		nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("analytics status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	req := fg.Request(t, 1, http.MethodGet, "/v21.0/waba-cloud-main")
	assertCloudAuth(t, req)
	if got, want := parseCloudQuery(t, req.RawQuery).Get("fields"),
		`analytics.start(1680503760).end(1680564980).granularity(DAY).phone_numbers(["+6281"]).country_codes(["US","BR"])`; got != want {
		t.Fatalf("fields = %q, want %q", got, want)
	}
	if got := decodeJSONBody(t, rec.Body.Bytes()); got["data"] == nil {
		t.Fatalf("response body not Meta's JSON verbatim: %s", rec.Body.String())
	}

	fg.Script(200, `{"data":[]}`)
	rec = cloudRequest(t, srv, http.MethodGet,
		"/api/v1/sessions/cloud-main/cloud/conversation-analytics?start=1656661480&end=1674859480&granularity=MONTHLY"+
			"&conversation_directions=business_initiated&dimensions=conversation_type,conversation_direction"+
			"&conversation_categories=MARKETING&conversation_types=free_entry&phone_numbers=6281&country_codes=ID",
		nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("conversation analytics status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	req = fg.Request(t, 2, http.MethodGet, "/v21.0/waba-cloud-main")
	if got, want := parseCloudQuery(t, req.RawQuery).Get("fields"),
		`conversation_analytics.start(1656661480).end(1674859480).granularity(MONTHLY)`+
			`.conversation_directions(["business_initiated"]).dimensions(["conversation_type","conversation_direction"])`+
			`.conversation_categories(["MARKETING"]).conversation_types(["free_entry"]).phone_numbers(["6281"]).country_codes(["ID"])`; got != want {
		t.Fatalf("fields = %q, want %q", got, want)
	}
}

func TestCloudAdminCreditSharingHappyPath(t *testing.T) {
	srv, a, fg := newTestServerWithCloud(t)
	seedCloudBusinessSession(t, a, "cloud-biz")

	fg.Script(200, `{"data":[{"id":"cl-1","legal_entity_name":"Acme"}]}`)
	rec := cloudRequest(t, srv, http.MethodGet, "/api/v1/sessions/cloud-biz/cloud/credit-lines", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("credit lines status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	req := fg.Request(t, 1, http.MethodGet, "/v21.0/biz-cloud-biz/extendedcredits")
	assertCloudAuth(t, req)
	if got := parseCloudQuery(t, req.RawQuery).Get("fields"); got != "id,legal_entity_name" {
		t.Fatalf("fields = %q", got)
	}

	fg.Script(200, `{"data":[]}`)
	rec = cloudRequest(t, srv, http.MethodGet, "/api/v1/sessions/cloud-main/cloud/credit-lines/cl-1/allocations", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("allocations status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	fg.Request(t, 2, http.MethodGet, "/v21.0/cl-1/owning_credit_allocation_configs")

	fg.Script(200, `{"allocation_config_id":"ac-1","waba_id":"waba-cloud-main"}`)
	rec = cloudRequest(t, srv, http.MethodPost, "/api/v1/sessions/cloud-main/cloud/credit-sharing",
		map[string]any{"credit_line_id": "cl-1", "waba_currency": "USD", "unknown_extra": true}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("share credit line status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	req = fg.Request(t, 3, http.MethodPost, "/v21.0/cl-1/whatsapp_credit_sharing_and_attach")
	query := parseCloudQuery(t, req.RawQuery)
	if query.Get("waba_id") != "waba-cloud-main" || query.Get("waba_currency") != "USD" {
		t.Fatalf("share query = %q", req.RawQuery)
	}
	if len(req.Body) != 0 {
		t.Fatalf("share credit line sent a body: %s", req.Body)
	}

	fg.Script(200, `{"id":"ac-1"}`)
	rec = cloudRequest(t, srv, http.MethodGet, "/api/v1/sessions/cloud-main/cloud/credit-sharing/ac-1", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("get credit sharing status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	req = fg.Request(t, 4, http.MethodGet, "/v21.0/ac-1")
	if got := parseCloudQuery(t, req.RawQuery).Get("fields"); got != "id,receiving_credential{id},request_status,credential_type" {
		t.Fatalf("fields = %q", got)
	}

	fg.Script(200, `{"success":true}`)
	rec = cloudRequest(t, srv, http.MethodDelete, "/api/v1/sessions/cloud-main/cloud/credit-sharing/ac-1", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke credit sharing status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	fg.Request(t, 5, http.MethodDelete, "/v21.0/ac-1")
}

func TestCloudAdminBlockedUsersHappyPath(t *testing.T) {
	srv, _, fg := newTestServerWithCloud(t)

	fg.Script(200, `{"data":[{"wa_id":"6281"}]}`)
	rec := cloudRequest(t, srv, http.MethodGet, "/api/v1/sessions/cloud-main/cloud/blocked-users", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("list blocked status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	fg.Request(t, 1, http.MethodGet, "/v21.0/pn-cloud-main/block_users")

	fg.Script(200, `{"block_users":[{"input":"6281","result":"OK"}]}`)
	rec = cloudRequest(t, srv, http.MethodPost, "/api/v1/sessions/cloud-main/cloud/blocked-users",
		map[string]any{"users": []string{"6281"}}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("block users status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	req := fg.Request(t, 2, http.MethodPost, "/v21.0/pn-cloud-main/block_users")
	wantBody := map[string]any{
		"messaging_product": "whatsapp",
		"block_users":       []any{map[string]any{"user": "6281"}},
	}
	if got := decodeJSONBody(t, req.Body); !reflect.DeepEqual(got, wantBody) {
		t.Fatalf("block body = %v, want %v", got, wantBody)
	}

	fg.Script(200, `{"block_users":[{"input":"6281","result":"OK"}]}`)
	rec = cloudRequest(t, srv, http.MethodDelete, "/api/v1/sessions/cloud-main/cloud/blocked-users",
		map[string]any{"users": []string{"6281"}}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("unblock users status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	req = fg.Request(t, 3, http.MethodDelete, "/v21.0/pn-cloud-main/block_users")
	if got := decodeJSONBody(t, req.Body); !reflect.DeepEqual(got, wantBody) {
		t.Fatalf("unblock body = %v, want %v", got, wantBody)
	}
}

func TestCloudAdminSubscribedAppsHappyPath(t *testing.T) {
	srv, _, fg := newTestServerWithCloud(t)

	fg.Script(200, `{"data":[{"whatsapp_business_api_data":{"id":"app-1"}}]}`)
	rec := cloudRequest(t, srv, http.MethodGet, "/api/v1/sessions/cloud-main/cloud/subscribed-apps", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("list subscribed apps status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	fg.Request(t, 1, http.MethodGet, "/v21.0/waba-cloud-main/subscribed_apps")

	// Plain subscribe: Meta takes no body.
	fg.Script(200, `{"success":true}`)
	rec = cloudRequest(t, srv, http.MethodPost, "/api/v1/sessions/cloud-main/cloud/subscribed-apps", map[string]any{}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("subscribe app status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	req := fg.Request(t, 2, http.MethodPost, "/v21.0/waba-cloud-main/subscribed_apps")
	if len(req.Body) != 0 {
		t.Fatalf("plain subscribe sent a body: %s", req.Body)
	}

	// Override callback: both fields are forwarded verbatim.
	fg.Script(200, `{"success":true}`)
	rec = cloudRequest(t, srv, http.MethodPost, "/api/v1/sessions/cloud-main/cloud/subscribed-apps",
		map[string]any{"override_callback_uri": "https://8.8.8.8/hook", "verify_token": "tok"}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("subscribe override status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	req = fg.Request(t, 3, http.MethodPost, "/v21.0/waba-cloud-main/subscribed_apps")
	wantBody := map[string]any{"override_callback_uri": "https://8.8.8.8/hook", "verify_token": "tok"}
	if got := decodeJSONBody(t, req.Body); !reflect.DeepEqual(got, wantBody) {
		t.Fatalf("override body = %v, want %v", got, wantBody)
	}

	fg.Script(200, `{"success":true}`)
	rec = cloudRequest(t, srv, http.MethodDelete, "/api/v1/sessions/cloud-main/cloud/subscribed-apps", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("unsubscribe app status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	fg.Request(t, 4, http.MethodDelete, "/v21.0/waba-cloud-main/subscribed_apps")
}

func TestCloudAdminQRCodesHappyPath(t *testing.T) {
	srv, _, fg := newTestServerWithCloud(t)

	fg.Script(200, `{"data":[{"code":"abc"}]}`)
	rec := cloudRequest(t, srv, http.MethodGet, "/api/v1/sessions/cloud-main/cloud/qr-codes", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("list qr codes status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	req := fg.Request(t, 1, http.MethodGet, "/v21.0/pn-cloud-main/message_qrdls")
	if got := parseCloudQuery(t, req.RawQuery).Get("fields"); got != "code,prefilled_message,deep_link_url" {
		t.Fatalf("default fields = %q", got)
	}

	fg.Script(200, `{"data":[]}`)
	rec = cloudRequest(t, srv, http.MethodGet, "/api/v1/sessions/cloud-main/cloud/qr-codes?format=PNG", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("list qr codes with format status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	req = fg.Request(t, 2, http.MethodGet, "/v21.0/pn-cloud-main/message_qrdls")
	if got, want := parseCloudQuery(t, req.RawQuery).Get("fields"),
		"code,prefilled_message,deep_link_url,qr_image_url.format(PNG)"; got != want {
		t.Fatalf("formatted fields = %q, want %q", got, want)
	}

	// Create defaults generate_qr_image to SVG.
	fg.Script(200, `{"code":"abc","deep_link_url":"https://wa.me/message/abc"}`)
	rec = cloudRequest(t, srv, http.MethodPost, "/api/v1/sessions/cloud-main/cloud/qr-codes",
		map[string]any{"prefilled_message": "Hi"}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("create qr status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	req = fg.Request(t, 3, http.MethodPost, "/v21.0/pn-cloud-main/message_qrdls")
	wantBody := map[string]any{"prefilled_message": "Hi", "generate_qr_image": "SVG"}
	if got := decodeJSONBody(t, req.Body); !reflect.DeepEqual(got, wantBody) {
		t.Fatalf("create body = %v, want %v", got, wantBody)
	}

	fg.Script(200, `{"code":"abc"}`)
	rec = cloudRequest(t, srv, http.MethodPost, "/api/v1/sessions/cloud-main/cloud/qr-codes",
		map[string]any{"prefilled_message": "Hi", "generate_qr_image": "PNG"}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("create qr PNG status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	req = fg.Request(t, 4, http.MethodPost, "/v21.0/pn-cloud-main/message_qrdls")
	if got := decodeJSONBody(t, req.Body)["generate_qr_image"]; got != "PNG" {
		t.Fatalf("generate_qr_image = %v", got)
	}

	fg.Script(200, `{"data":[{"code":"abc"}]}`)
	rec = cloudRequest(t, srv, http.MethodGet, "/api/v1/sessions/cloud-main/cloud/qr-codes/abc?format=SVG", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("get qr status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	req = fg.Request(t, 5, http.MethodGet, "/v21.0/pn-cloud-main/message_qrdls")
	query := parseCloudQuery(t, req.RawQuery)
	if query.Get("code") != "abc" {
		t.Fatalf("code query = %q", req.RawQuery)
	}
	if got, want := query.Get("fields"), "code,prefilled_message,deep_link_url,qr_image_url.format(SVG)"; got != want {
		t.Fatalf("get qr fields = %q, want %q", got, want)
	}

	fg.Script(200, `{"success":true}`)
	rec = cloudRequest(t, srv, http.MethodPost, "/api/v1/sessions/cloud-main/cloud/qr-codes/abc",
		map[string]any{"prefilled_message": "Updated", "ignored": 1}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("update qr status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	req = fg.Request(t, 6, http.MethodPost, "/v21.0/pn-cloud-main/message_qrdls")
	wantBody = map[string]any{"prefilled_message": "Updated", "code": "abc"}
	if got := decodeJSONBody(t, req.Body); !reflect.DeepEqual(got, wantBody) {
		t.Fatalf("update body = %v, want %v", got, wantBody)
	}

	fg.Script(200, `{"success":true}`)
	rec = cloudRequest(t, srv, http.MethodDelete, "/api/v1/sessions/cloud-main/cloud/qr-codes/abc", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete qr status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	fg.Request(t, 7, http.MethodDelete, "/v21.0/pn-cloud-main/message_qrdls/abc")
}

func TestCloudAdminAnalyticsValidation(t *testing.T) {
	srv, a, fg := newTestServerWithCloud(t)

	cases := []struct {
		name string
		path string
		want string
	}{
		{
			name: "bad granularity",
			path: "/api/v1/sessions/cloud-main/cloud/analytics?start=1&end=2&granularity=WEEK",
			want: "granularity must be one of HALF_HOUR, DAY, MONTH",
		},
		{
			name: "bad conversation granularity",
			path: "/api/v1/sessions/cloud-main/cloud/conversation-analytics?start=1&end=2&granularity=DAY",
			want: "granularity must be one of HALF_HOUR, DAILY, MONTHLY",
		},
		{
			name: "bad country code expansion",
			path: "/api/v1/sessions/cloud-main/cloud/analytics?start=1&end=2&granularity=DAY&country_codes=US).x",
			want: "country_codes may only contain letters, digits, '_' and '+'",
		},
		{
			name: "non-numeric start",
			path: "/api/v1/sessions/cloud-main/cloud/analytics?start=2024-01-01&end=2&granularity=DAY",
			want: "",
		},
		{
			name: "missing start",
			path: "/api/v1/sessions/cloud-main/cloud/analytics?end=2&granularity=DAY",
			want: "",
		},
		{
			name: "bad qr format",
			path: "/api/v1/sessions/cloud-main/cloud/qr-codes?format=JPG",
			want: "format must be one of SVG, PNG",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := fg.Count()
			rec := cloudRequest(t, srv, http.MethodGet, tc.path, nil, true)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
			}
			if tc.want != "" {
				env := decodeErrorEnvelope(t, rec)
				if env.Error.Message != tc.want {
					t.Fatalf("message = %q, want %q", env.Error.Message, tc.want)
				}
			}
			if fg.Count() != before {
				t.Fatalf("invalid request made %d outbound Graph calls", fg.Count()-before)
			}
		})
	}

	// Invalid Graph IDs in body and path are rejected before any outbound call.
	invalid := []struct {
		name   string
		method string
		path   string
		body   any
		want   string
	}{
		{"share credit line id", http.MethodPost, "/api/v1/sessions/cloud-main/cloud/credit-sharing",
			map[string]any{"credit_line_id": "bad*id", "waba_currency": "USD"}, "invalid credit_line_id"},
		{"allocation credit line id", http.MethodGet, "/api/v1/sessions/cloud-main/cloud/credit-lines/bad*id/allocations", nil, "invalid credit_line_id"},
		{"allocation config id", http.MethodGet, "/api/v1/sessions/cloud-main/cloud/credit-sharing/bad*id", nil, "invalid allocation_config_id"},
		{"revoke allocation config id", http.MethodDelete, "/api/v1/sessions/cloud-main/cloud/credit-sharing/bad*id", nil, "invalid allocation_config_id"},
		{"get qr code", http.MethodGet, "/api/v1/sessions/cloud-main/cloud/qr-codes/bad*id", nil, "invalid code"},
		{"update qr code", http.MethodPost, "/api/v1/sessions/cloud-main/cloud/qr-codes/bad*id",
			map[string]any{"prefilled_message": "x"}, "invalid code"},
		{"delete qr code", http.MethodDelete, "/api/v1/sessions/cloud-main/cloud/qr-codes/bad*id", nil, "invalid code"},
		{"empty block list", http.MethodPost, "/api/v1/sessions/cloud-main/cloud/blocked-users",
			map[string]any{"users": []string{}}, "users must not be empty"},
		{"unblock empty list", http.MethodDelete, "/api/v1/sessions/cloud-main/cloud/blocked-users",
			map[string]any{"users": []string{}}, "users must not be empty"},
		{"create qr bad image", http.MethodPost, "/api/v1/sessions/cloud-main/cloud/qr-codes",
			map[string]any{"prefilled_message": "Hi", "generate_qr_image": "GIF"}, "generate_qr_image must be one of SVG, PNG"},
		{"subscribe only uri", http.MethodPost, "/api/v1/sessions/cloud-main/cloud/subscribed-apps",
			map[string]any{"override_callback_uri": "https://8.8.8.8/hook"}, "override_callback_uri and verify_token must be given together"},
		{"subscribe only token", http.MethodPost, "/api/v1/sessions/cloud-main/cloud/subscribed-apps",
			map[string]any{"verify_token": "tok"}, "override_callback_uri and verify_token must be given together"},
		{"subscribe private uri", http.MethodPost, "/api/v1/sessions/cloud-main/cloud/subscribed-apps",
			map[string]any{"override_callback_uri": "http://127.0.0.1/hook", "verify_token": "tok"}, ""},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			before := fg.Count()
			rec := cloudRequest(t, srv, tc.method, tc.path, tc.body, true)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
			}
			if tc.want != "" {
				env := decodeErrorEnvelope(t, rec)
				if env.Error.Message != tc.want {
					t.Fatalf("message = %q, want %q", env.Error.Message, tc.want)
				}
			}
			if fg.Count() != before {
				t.Fatalf("invalid request made %d outbound Graph calls", fg.Count()-before)
			}
		})
	}

	// A cloud session without a stored business can't list credit lines.
	env := decodeErrorEnvelope(t, cloudRequest(t, srv, http.MethodGet, "/api/v1/sessions/cloud-main/cloud/credit-lines", nil, true))
	if env.Error.Code != http.StatusBadRequest || env.Error.Message != "session has no business_id; set it via POST /cloud/connect" {
		t.Fatalf("missing business error = %+v", env.Error)
	}
	if fg.Count() != 0 {
		t.Fatalf("missing business made %d outbound Graph calls", fg.Count())
	}

	// Stored WABA and phone-number IDs are Graph IDs too: malformed values are
	// rejected before any outbound call.
	seedCloudSession(t, a, "cloud-badid")
	if err := a.DB.SaveCloudCredentials(t.Context(), "cloud-badid", store.CloudCredentials{
		WABAID:        "waba/../evil",
		PhoneNumberID: "pn-cloud-badid",
		AccessToken:   "EAAG-test-access-token",
	}); err != nil {
		t.Fatalf("seed query-splitting waba id: %v", err)
	}
	env = decodeErrorEnvelope(t, cloudRequest(t, srv, http.MethodGet,
		"/api/v1/sessions/cloud-badid/cloud/analytics?start=1&end=2&granularity=DAY", nil, true))
	if env.Error.Message != "session has no waba_id; set it via POST /cloud/connect" {
		t.Fatalf("invalid waba error = %+v", env.Error)
	}
	if fg.Count() != 0 {
		t.Fatalf("invalid waba made %d outbound Graph calls", fg.Count())
	}

	if err := a.DB.SaveCloudCredentials(t.Context(), "cloud-badid", store.CloudCredentials{
		WABAID:        "waba-cloud-badid",
		PhoneNumberID: "pn/../evil",
		AccessToken:   "EAAG-test-access-token",
	}); err != nil {
		t.Fatalf("seed path-splitting phone id: %v", err)
	}
	env = decodeErrorEnvelope(t, cloudRequest(t, srv, http.MethodGet,
		"/api/v1/sessions/cloud-badid/cloud/blocked-users", nil, true))
	if env.Error.Message != "session has no valid phone_number_id; set it via POST /cloud/connect" {
		t.Fatalf("invalid phone error = %+v", env.Error)
	}
	if fg.Count() != 0 {
		t.Fatalf("invalid phone id made %d outbound Graph calls", fg.Count())
	}
}

// cloudAdminOps enumerates every T5 operation with a request that is valid for
// the happy path, so the session guard and Meta error mapping can be checked
// uniformly. session is the session ID to call.
type cloudAdminOp struct {
	name    string
	session string
	method  string
	path    string
	body    any
	graph   string
}

func cloudAdminOps() []cloudAdminOp {
	const base = "/api/v1/sessions/%s/cloud"
	ops := []cloudAdminOp{
		{"analytics", "cloud-main", http.MethodGet, base + "/analytics?start=1&end=2&granularity=DAY", nil, "/v21.0/waba-cloud-main"},
		{"conversation_analytics", "cloud-main", http.MethodGet, base + "/conversation-analytics?start=1&end=2&granularity=DAILY", nil, "/v21.0/waba-cloud-main"},
		{"credit_lines", "cloud-biz", http.MethodGet, base + "/credit-lines", nil, "/v21.0/biz-cloud-biz/extendedcredits"},
		{"credit_line_allocations", "cloud-main", http.MethodGet, base + "/credit-lines/cl-1/allocations", nil, "/v21.0/cl-1/owning_credit_allocation_configs"},
		{"share_credit_line", "cloud-main", http.MethodPost, base + "/credit-sharing", map[string]any{"credit_line_id": "cl-1", "waba_currency": "USD"}, "/v21.0/cl-1/whatsapp_credit_sharing_and_attach"},
		{"get_credit_sharing", "cloud-main", http.MethodGet, base + "/credit-sharing/ac-1", nil, "/v21.0/ac-1"},
		{"revoke_credit_sharing", "cloud-main", http.MethodDelete, base + "/credit-sharing/ac-1", nil, "/v21.0/ac-1"},
		{"list_blocked_users", "cloud-main", http.MethodGet, base + "/blocked-users", nil, "/v21.0/pn-cloud-main/block_users"},
		{"block_users", "cloud-main", http.MethodPost, base + "/blocked-users", map[string]any{"users": []string{"6281"}}, "/v21.0/pn-cloud-main/block_users"},
		{"unblock_users", "cloud-main", http.MethodDelete, base + "/blocked-users", map[string]any{"users": []string{"6281"}}, "/v21.0/pn-cloud-main/block_users"},
		{"list_subscribed_apps", "cloud-main", http.MethodGet, base + "/subscribed-apps", nil, "/v21.0/waba-cloud-main/subscribed_apps"},
		{"subscribe_app", "cloud-main", http.MethodPost, base + "/subscribed-apps", map[string]any{}, "/v21.0/waba-cloud-main/subscribed_apps"},
		{"unsubscribe_app", "cloud-main", http.MethodDelete, base + "/subscribed-apps", nil, "/v21.0/waba-cloud-main/subscribed_apps"},
		{"list_qr_codes", "cloud-main", http.MethodGet, base + "/qr-codes", nil, "/v21.0/pn-cloud-main/message_qrdls"},
		{"create_qr_code", "cloud-main", http.MethodPost, base + "/qr-codes", map[string]any{"prefilled_message": "Hi"}, "/v21.0/pn-cloud-main/message_qrdls"},
		{"get_qr_code", "cloud-main", http.MethodGet, base + "/qr-codes/abc", nil, "/v21.0/pn-cloud-main/message_qrdls"},
		{"update_qr_code", "cloud-main", http.MethodPost, base + "/qr-codes/abc", map[string]any{"prefilled_message": "Hi"}, "/v21.0/pn-cloud-main/message_qrdls"},
		{"delete_qr_code", "cloud-main", http.MethodDelete, base + "/qr-codes/abc", nil, "/v21.0/pn-cloud-main/message_qrdls/abc"},
	}
	for i := range ops {
		ops[i].path = fmt.Sprintf(ops[i].path, ops[i].session)
	}
	return ops
}

func TestCloudAdminMetaErrors(t *testing.T) {
	srv, a, fg := newTestServerWithCloud(t)
	seedCloudBusinessSession(t, a, "cloud-biz")
	fg.Script(http.StatusBadRequest, `{"error":{"message":"bad request","code":100}}`)

	for _, op := range cloudAdminOps() {
		t.Run(op.name+" meta 4xx", func(t *testing.T) {
			before := fg.Count()
			rec := cloudRequest(t, srv, op.method, op.path, op.body, true)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
			}
			env := decodeErrorEnvelope(t, rec)
			want := `Meta rejected the request (400): {"error":{"message":"bad request","code":100}}`
			if env.Error.Message != want {
				t.Fatalf("message = %q, want %q", env.Error.Message, want)
			}
			if fg.Count() != before+1 {
				t.Fatalf("outbound calls = %d, want %d", fg.Count()-before, 1)
			}
			if got := fg.LastRequest(t); got.Method != op.method || got.Path != op.graph {
				t.Fatalf("graph request = %s %s, want %s %s", got.Method, got.Path, op.method, op.graph)
			}
		})
	}

	fg.Script(http.StatusInternalServerError, `{"error":{"message":"boom"}}`)
	rec := cloudRequest(t, srv, http.MethodGet, "/api/v1/sessions/cloud-main/cloud/blocked-users", nil, true)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("meta 5xx status = %d, want 500 (body %s)", rec.Code, rec.Body.String())
	}
	env := decodeErrorEnvelope(t, rec)
	want := `Meta call failed: cloud API returned 500: {"error":{"message":"boom"}}`
	if env.Error.Message != want {
		t.Fatalf("message = %q, want %q", env.Error.Message, want)
	}
}

func TestCloudAdminSessionGuards(t *testing.T) {
	srv, a, fg := newTestServerWithCloud(t)
	seedCloudBusinessSession(t, a, "cloud-biz")

	for _, op := range cloudAdminOps() {
		suffix := op.path[len("/api/v1/sessions/"+op.session):]

		t.Run(op.name+" non-cloud session", func(t *testing.T) {
			before := fg.Count()
			rec := cloudRequest(t, srv, op.method, "/api/v1/sessions/web-main"+suffix, op.body, true)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
			}
			env := decodeErrorEnvelope(t, rec)
			if env.Error.Message != "Not a whatsapp_cloud session" {
				t.Fatalf("message = %q", env.Error.Message)
			}
			if fg.Count() != before {
				t.Fatalf("non-cloud request made outbound Graph calls")
			}
		})

		t.Run(op.name+" unknown session", func(t *testing.T) {
			before := fg.Count()
			rec := cloudRequest(t, srv, op.method, "/api/v1/sessions/does-not-exist"+suffix, op.body, true)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404 (body %s)", rec.Code, rec.Body.String())
			}
			if fg.Count() != before {
				t.Fatalf("unknown-session request made outbound Graph calls")
			}
		})
	}
}

// TestCloudQRCodeFrozenRegistration guards the frozen get_qr_code collision:
// both the session /qr route and the cloud QR code route must keep the frozen
// operation ID, and both must stay routable.
func TestCloudQRCodeFrozenRegistration(t *testing.T) {
	srv, _, _ := newTestServerWithCloud(t)
	doc := srv.API.OpenAPI()

	sessionItem := doc.Paths["/api/v1/sessions/{session_id}/qr"]
	cloudItem := doc.Paths["/api/v1/sessions/{session_id}/cloud/qr-codes/{code}"]
	if sessionItem == nil || sessionItem.Get == nil {
		t.Fatal("session /qr operation missing from the document")
	}
	if cloudItem == nil || cloudItem.Get == nil {
		t.Fatal("cloud get_qr_code operation missing from the document")
	}
	if sessionItem.Get.OperationID != "get_qr_code" {
		t.Fatalf("session /qr operationId = %q, want get_qr_code", sessionItem.Get.OperationID)
	}
	if cloudItem.Get.OperationID != "get_qr_code" {
		t.Fatalf("cloud qr-codes/{code} operationId = %q, want get_qr_code", cloudItem.Get.OperationID)
	}

	// The session route still reaches its own handler (503: no runtime for a
	// seeded session), not a 404 or a cloud pass-through.
	rec := cloudRequest(t, srv, http.MethodGet, "/api/v1/sessions/web-main/qr", nil, true)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("session /qr status = %d, want 503 (body %s)", rec.Code, rec.Body.String())
	}
}
