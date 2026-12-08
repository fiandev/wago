package httpapi

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"strings"
	"testing"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/store"
)

// Tests for the Cloud API business profile, compliance, WABA reads and user
// administration group (T3). They run against the shared fakeGraph double from
// cloud_fake_test.go, which records method, path, query, headers and body.

const (
	cloudProfileTestToken = "EAAG-test-access-token"
	cloudProfileVersion   = "v21.0"
)

// seedCloudBusinessID adds a business_id to an already-seeded cloud session.
func seedCloudBusinessID(t *testing.T, a *app.App, sessionID, businessID string) {
	t.Helper()
	creds, err := a.DB.GetCloudCredentials(t.Context(), sessionID)
	if err != nil {
		t.Fatalf("load cloud credentials %s: %v", sessionID, err)
	}
	creds.BusinessID = strPtr(businessID)
	if err := a.DB.SaveCloudCredentials(t.Context(), sessionID, *creds); err != nil {
		t.Fatalf("save business id %s: %v", sessionID, err)
	}
}

// cloudProfileQueryValue decodes one query parameter from a recorded request.
func cloudProfileQueryValue(t *testing.T, rawQuery, key string) string {
	t.Helper()
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		t.Fatalf("parse query %q: %v", rawQuery, err)
	}
	return values.Get(key)
}

func cloudProfileAssertBearer(t *testing.T, req fakeGraphRequest) {
	t.Helper()
	if got := req.Header.Get("Authorization"); got != "Bearer "+cloudProfileTestToken {
		t.Fatalf("Authorization = %q, want Bearer %s", got, cloudProfileTestToken)
	}
}

func TestCloudProfileReads(t *testing.T) {
	srv, a, fg := newTestServerWithCloud(t)
	seedCloudBusinessID(t, a, "cloud-main", "biz-cloud-main")

	cases := []struct {
		name      string
		apiPath   string
		graphPath string
		query     map[string]string
	}{
		{
			"get_business_profile",
			"/api/v1/sessions/cloud-main/cloud/business-profile",
			"pn-cloud-main/whatsapp_business_profile",
			map[string]string{"fields": cloudBusinessProfileFields},
		},
		{
			"get_business_compliance",
			"/api/v1/sessions/cloud-main/cloud/business-compliance",
			"pn-cloud-main/business_compliance_info",
			nil,
		},
		{
			"business_portfolio",
			"/api/v1/sessions/cloud-main/cloud/business-portfolio",
			"biz-cloud-main",
			map[string]string{"fields": cloudBusinessPortfolioFields},
		},
		{
			"get_waba",
			"/api/v1/sessions/cloud-main/cloud/waba",
			"waba-cloud-main",
			nil,
		},
		{
			"owned_wabas",
			"/api/v1/sessions/cloud-main/cloud/owned-wabas",
			"biz-cloud-main/owned_whatsapp_business_accounts",
			nil,
		},
		{
			"client_wabas",
			"/api/v1/sessions/cloud-main/cloud/client-wabas",
			"biz-cloud-main/client_whatsapp_business_accounts",
			nil,
		},
		{
			"debug_token",
			"/api/v1/sessions/cloud-main/cloud/debug-token",
			"debug_token",
			map[string]string{"input_token": cloudProfileTestToken},
		},
		{
			"list_assigned_users",
			"/api/v1/sessions/cloud-main/cloud/assigned-users",
			"waba-cloud-main/assigned_users",
			map[string]string{"business": "biz-cloud-main"},
		},
		{
			"list_system_users",
			"/api/v1/sessions/cloud-main/cloud/system-users",
			"biz-cloud-main/system_users",
			nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fg.Script(200, `{"marker":"`+tc.name+`"}`)

			rec := cloudRequest(t, srv, http.MethodGet, tc.apiPath, nil, true)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), tc.name) {
				t.Fatalf("response did not pass Meta JSON through: %s", rec.Body.String())
			}

			req := fg.LastRequest(t)
			if req.Method != http.MethodGet {
				t.Fatalf("method = %s, want GET", req.Method)
			}
			wantPath := "/" + cloudProfileVersion + "/" + tc.graphPath
			if req.Path != wantPath {
				t.Fatalf("path = %q, want %q", req.Path, wantPath)
			}
			cloudProfileAssertBearer(t, req)
			for key, want := range tc.query {
				if got := cloudProfileQueryValue(t, req.RawQuery, key); got != want {
					t.Fatalf("query %s = %q, want %q (raw %q)", key, got, want, req.RawQuery)
				}
			}
			if len(tc.query) == 0 && req.RawQuery != "" {
				t.Fatalf("unexpected query %q", req.RawQuery)
			}
		})
	}
}

func TestCloudProfileWrites(t *testing.T) {
	t.Run("update_business_profile", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		fg.Script(200, `{"success":true}`)

		rec := cloudRequest(t, srv, http.MethodPost,
			"/api/v1/sessions/cloud-main/cloud/business-profile",
			map[string]any{
				"about":    "About us",
				"email":    "hello@example.com",
				"websites": []string{"https://a.example", "https://b.example"},
			}, true)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
		}

		req := fg.Request(t, 1, http.MethodPost, "/"+cloudProfileVersion+"/pn-cloud-main/whatsapp_business_profile")
		cloudProfileAssertBearer(t, req)
		if req.RawQuery != "" {
			t.Fatalf("unexpected query %q", req.RawQuery)
		}
		var body map[string]any
		if err := json.Unmarshal(req.Body, &body); err != nil {
			t.Fatalf("decode body: %v (%s)", err, req.Body)
		}
		if body["messaging_product"] != "whatsapp" || body["about"] != "About us" || body["email"] != "hello@example.com" {
			t.Fatalf("unexpected body: %v", body)
		}
		websites, ok := body["websites"].([]any)
		if !ok || len(websites) != 2 {
			t.Fatalf("websites = %v, want 2 entries", body["websites"])
		}
	})

	t.Run("set_business_compliance", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		fg.Script(200, `{"success":true}`)

		rec := cloudRequest(t, srv, http.MethodPost,
			"/api/v1/sessions/cloud-main/cloud/business-compliance",
			map[string]any{
				"entity_name":           "Acme Pvt Ltd",
				"entity_type":           "PRIVATE_COMPANY",
				"is_registered":         false,
				"other_entity_type":     "STARTUP",
				"customer_care_details": map[string]any{"email": "care@example.com"},
			}, true)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
		}

		req := fg.Request(t, 1, http.MethodPost, "/"+cloudProfileVersion+"/pn-cloud-main/business_compliance_info")
		var body map[string]any
		if err := json.Unmarshal(req.Body, &body); err != nil {
			t.Fatalf("decode body: %v (%s)", err, req.Body)
		}
		if body["messaging_product"] != "whatsapp" ||
			body["entity_name"] != "Acme Pvt Ltd" ||
			body["entity_type"] != "PRIVATE_COMPANY" {
			t.Fatalf("unexpected body: %v", body)
		}
		if registered, ok := body["is_registered"].(bool); !ok || registered {
			t.Fatalf("is_registered = %v, want false", body["is_registered"])
		}
		if body["other_entity_type"] != "STARTUP" {
			t.Fatalf("other_entity_type = %v", body["other_entity_type"])
		}
		if _, ok := body["customer_care_details"]; !ok {
			t.Fatalf("customer_care_details missing: %v", body)
		}
		if _, ok := body["grievance_officer_details"]; ok {
			t.Fatalf("grievance_officer_details should be omitted: %v", body)
		}
	})

	t.Run("assign_user", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		fg.Script(200, `{"success":true}`)

		rec := cloudRequest(t, srv, http.MethodPost,
			"/api/v1/sessions/cloud-main/cloud/assigned-users",
			map[string]any{"user_id": "sys-user-1", "tasks": []string{"MANAGE", "DEVELOP"}}, true)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
		}

		req := fg.Request(t, 1, http.MethodPost, "/"+cloudProfileVersion+"/waba-cloud-main/assigned_users")
		cloudProfileAssertBearer(t, req)
		if got := cloudProfileQueryValue(t, req.RawQuery, "user"); got != "sys-user-1" {
			t.Fatalf("user = %q", got)
		}
		if got := cloudProfileQueryValue(t, req.RawQuery, "tasks"); got != `["MANAGE","DEVELOP"]` {
			t.Fatalf("tasks = %q", got)
		}
		if len(req.Body) != 0 {
			t.Fatalf("assign_user must not send a body, got %s", req.Body)
		}
	})
}

func TestCloudProfileValidation(t *testing.T) {
	cases := []struct {
		name    string
		method  string
		path    string
		body    any
		wantMsg string
		prepare func(t *testing.T, a *app.App)
	}{
		{
			name:    "update with no fields",
			method:  http.MethodPost,
			path:    "/api/v1/sessions/cloud-main/cloud/business-profile",
			body:    map[string]any{},
			wantMsg: "at least one profile field is required",
		},
		{
			name:    "update with three websites",
			method:  http.MethodPost,
			path:    "/api/v1/sessions/cloud-main/cloud/business-profile",
			body:    map[string]any{"websites": []string{"a", "b", "c"}},
			wantMsg: "at most 2 websites are allowed",
		},
		{
			name:    "assign with empty tasks",
			method:  http.MethodPost,
			path:    "/api/v1/sessions/cloud-main/cloud/assigned-users",
			body:    map[string]any{"user_id": "sys-user-1", "tasks": []string{}},
			wantMsg: "tasks must not be empty",
		},
		{
			name:    "assign with unsafe user id",
			method:  http.MethodPost,
			path:    "/api/v1/sessions/cloud-main/cloud/assigned-users",
			body:    map[string]any{"user_id": "bad/id", "tasks": []string{"MANAGE"}},
			wantMsg: "invalid user_id",
		},
		{
			name:    "stored waba id is unsafe",
			method:  http.MethodGet,
			path:    "/api/v1/sessions/cloud-main/cloud/waba",
			wantMsg: "session has no waba_id; set it via POST /cloud/connect",
			prepare: func(t *testing.T, a *app.App) {
				if err := a.DB.SaveCloudCredentials(t.Context(), "cloud-main", cloudUnsafeCredentials()); err != nil {
					t.Fatalf("save unsafe credentials: %v", err)
				}
			},
		},
		{
			name:    "stored business id is missing",
			method:  http.MethodGet,
			path:    "/api/v1/sessions/cloud-main/cloud/business-portfolio",
			wantMsg: "session has no business_id; set it via POST /cloud/connect",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, a, fg := newTestServerWithCloud(t)
			if tc.prepare != nil {
				tc.prepare(t, a)
			}
			rec := cloudRequest(t, srv, tc.method, tc.path, tc.body, true)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
			}
			env := decodeErrorEnvelope(t, rec)
			if env.Success || env.Error.Message != tc.wantMsg {
				t.Fatalf("error = %+v, want message %q", env.Error, tc.wantMsg)
			}
			if fg.Count() != 0 {
				t.Fatalf("validation error still made %d outbound call(s)", fg.Count())
			}
		})
	}
}

// cloudProfileCredentials rebuilds the seeded cloud credentials so a test can
// change one field (an unsafe stored ID, a missing app ID) while keeping the
// rest usable.
func cloudProfileCredentials(mutate func(*store.CloudCredentials)) store.CloudCredentials {
	creds := store.CloudCredentials{
		WABAID:             "waba-cloud-main",
		PhoneNumberID:      "pn-cloud-main",
		AccessToken:        cloudProfileTestToken,
		AppID:              strPtr("app-cloud-main"),
		AppSecret:          "app-secret-cloud-main",
		WebhookVerifyToken: "verify-cloud-main",
	}
	if mutate != nil {
		mutate(&creds)
	}
	return creds
}

// cloudUnsafeCredentials returns the seeded cloud credentials with an invalid
// stored WABA ID, used to prove stored IDs are validated before interpolation.
func cloudUnsafeCredentials() store.CloudCredentials {
	return cloudProfileCredentials(func(creds *store.CloudCredentials) {
		creds.WABAID = "bad/id"
	})
}

// cloudCredentialsWithoutApp clears the stored app ID.
func cloudCredentialsWithoutApp() store.CloudCredentials {
	return cloudProfileCredentials(func(creds *store.CloudCredentials) {
		creds.AppID = nil
	})
}

func TestCloudProfileErrors(t *testing.T) {
	t.Run("non cloud session", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		rec := cloudRequest(t, srv, http.MethodGet,
			"/api/v1/sessions/web-main/cloud/business-profile", nil, true)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
		}
		env := decodeErrorEnvelope(t, rec)
		if env.Error.Message != "Not a whatsapp_cloud session" {
			t.Fatalf("message = %q", env.Error.Message)
		}
		if fg.Count() != 0 {
			t.Fatalf("non-cloud session made %d outbound call(s)", fg.Count())
		}
	})

	t.Run("unknown session", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		rec := cloudRequest(t, srv, http.MethodGet,
			"/api/v1/sessions/missing/cloud/waba", nil, true)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body %s)", rec.Code, rec.Body.String())
		}
		if fg.Count() != 0 {
			t.Fatalf("unknown session made %d outbound call(s)", fg.Count())
		}
	})

	t.Run("meta 4xx becomes 400 with meta body", func(t *testing.T) {
		srv, a, fg := newTestServerWithCloud(t)
		seedCloudBusinessID(t, a, "cloud-main", "biz-cloud-main")
		fg.Script(400, `{"error":{"message":"Invalid OAuth access token"}}`)

		rec := cloudRequest(t, srv, http.MethodGet,
			"/api/v1/sessions/cloud-main/cloud/business-portfolio", nil, true)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
		}
		env := decodeErrorEnvelope(t, rec)
		if env.Error.Message !=
			`Meta rejected the request (400): {"error":{"message":"Invalid OAuth access token"}}` {
			t.Fatalf("message = %q", env.Error.Message)
		}
		if strings.Contains(rec.Body.String(), cloudProfileTestToken) {
			t.Fatal("error response leaked the access token")
		}
	})

	t.Run("meta 5xx becomes 500", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		fg.Script(502, `upstream down`)

		rec := cloudRequest(t, srv, http.MethodGet,
			"/api/v1/sessions/cloud-main/cloud/waba", nil, true)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500 (body %s)", rec.Code, rec.Body.String())
		}
		env := decodeErrorEnvelope(t, rec)
		if !strings.Contains(env.Error.Message, "Meta call failed") {
			t.Fatalf("message = %q", env.Error.Message)
		}
	})
}

// cloudProfilePhotoRequest posts a multipart body with one "file" part to the
// profile photo endpoint.
func cloudProfilePhotoRequest(t *testing.T, srv *Server, contentType, fileName string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if data != nil {
		header := textproto.MIMEHeader{}
		header.Set("Content-Disposition",
			`form-data; name="file"; filename="`+fileName+`"`)
		header.Set("Content-Type", contentType)
		part, err := mw.CreatePart(header)
		if err != nil {
			t.Fatalf("create part: %v", err)
		}
		if _, err := part.Write(data); err != nil {
			t.Fatalf("write part: %v", err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost,
		"/api/v1/sessions/cloud-main/cloud/business-profile/photo", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+testSuperadmin)
	rec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	return rec
}

func TestCloudProfilePhotoUpload(t *testing.T) {
	srv, _, fg := newTestServerWithCloud(t)
	fg.Script(200, `{"id":"upload:abc123?sig=SIG"}`)
	fg.Script(200, `{"h":"HANDLE-XYZ"}`)
	fg.Script(200, `{"success":true}`)

	png := []byte{0x89, 'P', 'N', 'G'}
	rec := cloudProfilePhotoRequest(t, srv, "image/png", "logo.png", png)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}

	var out struct {
		Handle       string          `json:"handle"`
		MetaResponse json.RawMessage `json:"meta_response"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode response: %v (%s)", err, rec.Body.String())
	}
	if out.Handle != "HANDLE-XYZ" {
		t.Fatalf("handle = %q", out.Handle)
	}
	if !strings.Contains(string(out.MetaResponse), `"success":true`) {
		t.Fatalf("meta_response = %s", out.MetaResponse)
	}
	if strings.Contains(rec.Body.String(), cloudProfileTestToken) {
		t.Fatal("photo response leaked the access token")
	}

	// 1. Open the resumable upload session on the session's app ID.
	open := fg.Request(t, 1, http.MethodPost, "/"+cloudProfileVersion+"/app-cloud-main/uploads")
	if got := open.Header.Get("Authorization"); got != "OAuth "+cloudProfileTestToken {
		t.Fatalf("upload session Authorization = %q", got)
	}
	wantQuery := map[string]string{
		"file_length": "4",
		"file_type":   "image/png",
		"file_name":   "logo.png",
	}
	for key, want := range wantQuery {
		if got := cloudProfileQueryValue(t, open.RawQuery, key); got != want {
			t.Fatalf("upload session query %s = %q, want %q", key, got, want)
		}
	}

	// 2. Push the bytes to the Meta-returned upload ID.
	chunk := fg.Request(t, 2, http.MethodPost, "/"+cloudProfileVersion+"/upload:abc123")
	if got := chunk.Header.Get("Authorization"); got != "OAuth "+cloudProfileTestToken {
		t.Fatalf("upload chunk Authorization = %q", got)
	}
	if got := chunk.Header.Get("file_offset"); got != "0" {
		t.Fatalf("file_offset = %q", got)
	}
	if got := cloudProfileQueryValue(t, chunk.RawQuery, "sig"); got != "SIG" {
		t.Fatalf("upload chunk sig = %q", got)
	}
	if !bytes.Equal(chunk.Body, png) {
		t.Fatalf("upload chunk body = %v, want %v", chunk.Body, png)
	}

	// 3. Attach the returned handle to the business profile.
	attach := fg.Request(t, 3, http.MethodPost, "/"+cloudProfileVersion+"/pn-cloud-main/whatsapp_business_profile")
	cloudProfileAssertBearer(t, attach)
	var body map[string]any
	if err := json.Unmarshal(attach.Body, &body); err != nil {
		t.Fatalf("decode attach body: %v (%s)", err, attach.Body)
	}
	if body["messaging_product"] != "whatsapp" || body["profile_picture_handle"] != "HANDLE-XYZ" {
		t.Fatalf("attach body = %v", body)
	}
}

func TestCloudProfilePhotoValidation(t *testing.T) {
	t.Run("no file", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		rec := cloudProfilePhotoRequest(t, srv, "", "", nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
		}
		env := decodeErrorEnvelope(t, rec)
		if env.Error.Message != "No file provided" {
			t.Fatalf("message = %q", env.Error.Message)
		}
		if fg.Count() != 0 {
			t.Fatalf("missing file still made %d outbound call(s)", fg.Count())
		}
	})

	t.Run("unsupported content type", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		rec := cloudProfilePhotoRequest(t, srv, "image/gif", "logo.gif", []byte("GIF89a"))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
		}
		env := decodeErrorEnvelope(t, rec)
		if env.Error.Message != "file content type must be one of image/jpeg, image/png" {
			t.Fatalf("message = %q", env.Error.Message)
		}
		if fg.Count() != 0 {
			t.Fatalf("unsupported content type still made %d outbound call(s)", fg.Count())
		}
	})

	t.Run("missing app id", func(t *testing.T) {
		srv, a, fg := newTestServerWithCloud(t)
		if err := a.DB.SaveCloudCredentials(t.Context(), "cloud-main", cloudCredentialsWithoutApp()); err != nil {
			t.Fatalf("save credentials: %v", err)
		}
		rec := cloudProfilePhotoRequest(t, srv, "image/png", "logo.png", []byte("PNG"))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
		}
		env := decodeErrorEnvelope(t, rec)
		if env.Error.Message != "session has no app_id; set it via POST /cloud/connect" {
			t.Fatalf("message = %q", env.Error.Message)
		}
		if fg.Count() != 0 {
			t.Fatalf("missing app id still made %d outbound call(s)", fg.Count())
		}
	})

	t.Run("upload session rejected", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		fg.Script(400, `{"error":{"message":"bad upload"}}`)
		rec := cloudProfilePhotoRequest(t, srv, "image/png", "logo.png", []byte("PNG"))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
		}
		env := decodeErrorEnvelope(t, rec)
		if !strings.Contains(env.Error.Message, "Meta rejected the request (400)") {
			t.Fatalf("message = %q", env.Error.Message)
		}
	})
}

// TestCloudProfileFrozenOperationID guards the duplicate operation ID in the
// frozen spec: update_business_profile stays on the PATCH session route and the
// cloud POST route is emitted under the same ID via registerFrozen.
func TestCloudProfileFrozenOperationID(t *testing.T) {
	srv, _ := newTestServer(t)
	doc := srv.API.OpenAPI()

	cloudPath := doc.Paths["/api/v1/sessions/{session_id}/cloud/business-profile"]
	if cloudPath == nil || cloudPath.Post == nil {
		t.Fatal("cloud business-profile POST is missing from the document")
	}
	if got := cloudPath.Post.OperationID; got != "update_business_profile" {
		t.Fatalf("cloud POST operationId = %q, want update_business_profile", got)
	}

	webPath := doc.Paths["/api/v1/sessions/{session_id}/business/profile"]
	if webPath == nil || webPath.Patch == nil {
		t.Fatal("PATCH session business-profile is missing from the document")
	}
	if got := webPath.Patch.OperationID; got != "update_business_profile" {
		t.Fatalf("PATCH operationId = %q, want update_business_profile", got)
	}
}
