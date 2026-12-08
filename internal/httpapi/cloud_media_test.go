package httpapi

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func doCloudMediaUpload(t *testing.T, srv *Server, sessionID, filename string, data []byte, authenticated bool) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatalf("write form file: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/"+sessionID+"/cloud/media", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if authenticated {
		req.Header.Set("Authorization", "Bearer "+testSuperadmin)
	}
	rec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	return rec
}

func TestCloudMediaUpload(t *testing.T) {
	srv, _, fg := newTestServerWithCloud(t)
	fg.Script(200, `{"id":"media-upload-1"}`)

	rec := doCloudMediaUpload(t, srv, "cloud-main", "photo.jpg", []byte("hello-image"), true)
	if rec.Code != http.StatusOK {
		t.Fatalf("upload = %d %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out["id"] != "media-upload-1" {
		t.Errorf("response = %v", out)
	}

	req := fg.Request(t, 1, http.MethodPost, "/v21.0/pn-cloud-main/media")
	if got := req.Header.Get("Authorization"); got != "Bearer EAAG-test-access-token" {
		t.Errorf("Authorization = %q", got)
	}
	if req.RawQuery != "" {
		t.Errorf("query = %q", req.RawQuery)
	}
	raw := string(req.Body)
	for _, want := range []string{"messaging_product", "whatsapp", "hello-image", `filename="upload"`} {
		if !strings.Contains(raw, want) {
			t.Errorf("multipart body missing %q: %s", want, raw)
		}
	}
}

func TestCloudMediaUploadValidation(t *testing.T) {
	srv, _, _ := newTestServerWithCloud(t)

	// Missing "file" field.
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("other", "x")
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/cloud-main/cloud/media", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+testSuperadmin)
	rec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "No file provided") {
		t.Fatalf("missing file = %d %s", rec.Code, rec.Body.String())
	}

	// Unauthenticated.
	rec = doCloudMediaUpload(t, srv, "cloud-main", "x.jpg", []byte("x"), false)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated upload = %d, want 401", rec.Code)
	}

	// Web session.
	rec = doCloudMediaUpload(t, srv, "web-main", "x.jpg", []byte("x"), true)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("web session upload = %d, want 400", rec.Code)
	}
}

func TestCloudMediaGetAndDelete(t *testing.T) {
	srv, _, fg := newTestServerWithCloud(t)
	fg.Script(200, `{"id":"m1","url":"https://example.com/m1","mime_type":"image/jpeg"}`)
	fg.Script(200, `{"success":true}`)

	rec := cloudRequest(t, srv, http.MethodGet, "/api/v1/sessions/cloud-main/cloud/media/m1", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("get = %d %s", rec.Code, rec.Body.String())
	}
	req := fg.Request(t, 1, http.MethodGet, "/v21.0/m1")
	if req.RawQuery != "phone_number_id=pn-cloud-main" {
		t.Errorf("get query = %q", req.RawQuery)
	}
	if got := req.Header.Get("Authorization"); got != "Bearer EAAG-test-access-token" {
		t.Errorf("get Authorization = %q", got)
	}

	rec = cloudRequest(t, srv, http.MethodDelete, "/api/v1/sessions/cloud-main/cloud/media/m1", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	req = fg.Request(t, 2, http.MethodDelete, "/v21.0/m1")
	if req.RawQuery != "phone_number_id=pn-cloud-main" {
		t.Errorf("delete query = %q", req.RawQuery)
	}
	if got := req.Header.Get("Authorization"); got != "Bearer EAAG-test-access-token" {
		t.Errorf("delete Authorization = %q", got)
	}
}

func TestCloudMediaDownloadStreamsBytes(t *testing.T) {
	srv, _, fg := newTestServerWithCloud(t)

	var gotAuth string
	mediaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte("binary-media-bytes"))
	}))
	defer mediaSrv.Close()

	fg.ScriptJSON(t, 200, map[string]any{
		"id":        "m2",
		"url":       mediaSrv.URL + "/download",
		"mime_type": "image/jpeg",
	})

	rec := cloudRequest(t, srv, http.MethodGet, "/api/v1/sessions/cloud-main/cloud/media/m2/download", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("download = %d %s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != "binary-media-bytes" {
		t.Errorf("body = %q", rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Errorf("content type = %q", ct)
	}
	if gotAuth != "Bearer EAAG-test-access-token" {
		t.Errorf("media server Authorization = %q", gotAuth)
	}

	req := fg.Request(t, 1, http.MethodGet, "/v21.0/m2")
	if req.RawQuery != "phone_number_id=pn-cloud-main" {
		t.Errorf("metadata query = %q", req.RawQuery)
	}
}

func TestCloudMediaGuardAndGraphErrors(t *testing.T) {
	srv, _, fg := newTestServerWithCloud(t)

	// Unknown session -> 404.
	rec := cloudRequest(t, srv, http.MethodGet, "/api/v1/sessions/missing/cloud/media/m1", nil, true)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown = %d, want 404", rec.Code)
	}

	// Web session -> 400.
	rec = cloudRequest(t, srv, http.MethodGet, "/api/v1/sessions/web-main/cloud/media/m1", nil, true)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("web session = %d, want 400", rec.Code)
	}

	// Meta 4xx -> 400 with Meta's message.
	fg.Script(400, `{"error":{"message":"bad media id"}}`)
	rec = cloudRequest(t, srv, http.MethodGet, "/api/v1/sessions/cloud-main/cloud/media/m1", nil, true)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("meta 4xx = %d, want 400 (%s)", rec.Code, rec.Body.String())
	}
	want := "Meta rejected the request (400): " + `{"error":{"message":"bad media id"}}`
	env := decodeErrorEnvelope(t, rec)
	if env.Error.Message != want {
		t.Errorf("message = %q, want %q", env.Error.Message, want)
	}

	// Meta 5xx -> 500.
	fg.Script(503, `{"error":{"message":"try later"}}`)
	rec = cloudRequest(t, srv, http.MethodGet, "/api/v1/sessions/cloud-main/cloud/media/m1", nil, true)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("meta 5xx = %d, want 500 (%s)", rec.Code, rec.Body.String())
	}

	// Invalid media id never reaches Graph.
	rec = cloudRequest(t, srv, http.MethodGet, "/api/v1/sessions/cloud-main/cloud/media/not%20allowed", nil, true)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid media id = %d, want 400", rec.Code)
	}
}
