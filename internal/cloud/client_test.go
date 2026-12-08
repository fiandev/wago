package cloud

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

type capturedRequest struct {
	Method        string
	Path          string
	RawQuery      string
	Authorization string
	ContentType   string
	Body          string
}

func newCaptureServer(t *testing.T, status int, response string) (*httptest.Server, func() capturedRequest) {
	t.Helper()
	var mu sync.Mutex
	var got capturedRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = capturedRequest{
			Method:        r.Method,
			Path:          r.URL.Path,
			RawQuery:      r.URL.RawQuery,
			Authorization: r.Header.Get("Authorization"),
			ContentType:   r.Header.Get("Content-Type"),
			Body:          string(body),
		}
		mu.Unlock()
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(srv.Close)
	return srv, func() capturedRequest {
		mu.Lock()
		defer mu.Unlock()
		return got
	}
}

func TestClientDoBuildsVersionedURLAndBearerAuth(t *testing.T) {
	srv, capture := newCaptureServer(t, http.StatusOK, `{"id":"123","nested":{"a":1}}`)
	client := New(Config{BaseURL: srv.URL, Version: "v21.0", Timeout: 5 * time.Second})

	query := url.Values{}
	query.Set("fields", "id,name")
	got, err := client.Do(t.Context(), Credentials{AccessToken: "EAAG-secret"}, Request{
		Method: http.MethodPost,
		Path:   "/102290129340398/messages",
		Query:  query,
		JSON:   map[string]any{"messaging_product": "whatsapp", "to": "628123"},
	})
	if err != nil {
		t.Fatalf("Do() error: %v", err)
	}
	if string(got) != `{"id":"123","nested":{"a":1}}` {
		t.Fatalf("response not returned untouched: %s", got)
	}

	req := capture()
	if req.Method != http.MethodPost {
		t.Errorf("method = %q", req.Method)
	}
	if req.Path != "/v21.0/102290129340398/messages" {
		t.Errorf("path = %q, want /v21.0/102290129340398/messages", req.Path)
	}
	if req.RawQuery != "fields=id%2Cname" {
		t.Errorf("query = %q", req.RawQuery)
	}
	if req.Authorization != "Bearer EAAG-secret" {
		t.Errorf("authorization = %q", req.Authorization)
	}
	if req.ContentType != "application/json" {
		t.Errorf("content-type = %q", req.ContentType)
	}
	if !strings.Contains(req.Body, `"messaging_product":"whatsapp"`) {
		t.Errorf("body = %q", req.Body)
	}
}

func TestClientAbsoluteURLBypassesPrefixAndHeaderOverride(t *testing.T) {
	srv, capture := newCaptureServer(t, http.StatusOK, `{"h":"file-handle"}`)
	client := New(Config{BaseURL: "https://graph.facebook.com", Version: "v21.0"})

	got, err := client.RawUpload(t.Context(), Credentials{AccessToken: "tok"}, srv.URL+"/upload:abc?sig=xyz",
		map[string]string{"Authorization": "OAuth tok", "file_offset": "0"}, []byte("raw-bytes"), "application/octet-stream")
	if err != nil {
		t.Fatalf("RawUpload() error: %v", err)
	}
	if string(got) != `{"h":"file-handle"}` {
		t.Fatalf("unexpected body: %s", got)
	}
	req := capture()
	if req.Path != "/upload:abc" || req.RawQuery != "sig=xyz" {
		t.Errorf("absolute URL not used verbatim: path=%q query=%q", req.Path, req.RawQuery)
	}
	if req.Authorization != "OAuth tok" {
		t.Errorf("authorization override lost: %q", req.Authorization)
	}
	if req.Body != "raw-bytes" {
		t.Errorf("raw body = %q", req.Body)
	}
}

func TestClientAPIErrorAndTransportAreDistinguishable(t *testing.T) {
	clientErr, _ := newCaptureServer(t, http.StatusBadRequest, `{"error":{"message":"bad token"}}`)
	client := New(Config{BaseURL: clientErr.URL})

	_, err := client.Get(t.Context(), Credentials{AccessToken: "x"}, "me", nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected *APIError, got %T: %v", err, err)
	}
	if apiErr.Status != http.StatusBadRequest {
		t.Errorf("status = %d", apiErr.Status)
	}
	want := `Meta rejected the request (400): {"error":{"message":"bad token"}}`
	if err.Error() != want {
		t.Errorf("Error() = %q, want %q", err.Error(), want)
	}

	server500, _ := newCaptureServer(t, http.StatusInternalServerError, "boom")
	client5xx := New(Config{BaseURL: server500.URL})
	_, err = client5xx.Get(t.Context(), Credentials{}, "me", nil)
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusInternalServerError {
		t.Fatalf("5xx should stay an APIError with status 500, got %v", err)
	}

	transport := New(Config{BaseURL: "http://127.0.0.1:1"})
	_, err = transport.Get(t.Context(), Credentials{}, "me", nil)
	if err == nil {
		t.Fatal("expected transport error")
	}
	if errors.As(err, &apiErr) {
		t.Fatalf("transport error must not be *APIError: %v", err)
	}
}

func TestClientResponseCap(t *testing.T) {
	srv, _ := newCaptureServer(t, http.StatusOK, `{"payload":"`+strings.Repeat("x", 128)+`"}`)
	client := New(Config{BaseURL: srv.URL, MaxResponseBytes: 16})
	if _, err := client.Get(t.Context(), Credentials{}, "me", nil); err == nil ||
		!strings.Contains(err.Error(), "exceeds 16 bytes") {
		t.Fatalf("expected response cap error, got %v", err)
	}
}

func TestClientContextTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(200 * time.Millisecond):
		case <-r.Context().Done():
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	client := New(Config{BaseURL: srv.URL, Timeout: 20 * time.Millisecond})
	start := time.Now()
	_, err := client.Get(t.Context(), Credentials{}, "me", nil)
	if err == nil {
		t.Fatal("expected timeout error")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("request was not bounded: %v", elapsed)
	}
}

func TestClientMultipart(t *testing.T) {
	srv, capture := newCaptureServer(t, http.StatusOK, `{}`)
	client := New(Config{BaseURL: srv.URL})

	_, err := client.PostMultipart(t.Context(), Credentials{AccessToken: "tok"}, "123/uploads", nil, &Multipart{
		Fields: map[string]string{"name": "flow.json"},
		Files: []MultipartFile{{
			Field:       "file",
			Filename:    "flow.json",
			ContentType: "application/json",
			Data:        []byte(`{"version":1}`),
		}},
	})
	if err != nil {
		t.Fatalf("PostMultipart() error: %v", err)
	}
	req := capture()
	if !strings.HasPrefix(req.ContentType, "multipart/form-data; boundary=") {
		t.Errorf("content-type = %q", req.ContentType)
	}
	for _, want := range []string{"name=\"name\"", "flow.json", "name=\"file\"; filename=\"flow.json\"", `{"version":1}`} {
		if !strings.Contains(req.Body, want) {
			t.Errorf("multipart body missing %q:\n%s", want, req.Body)
		}
	}
}

func TestSessionClientAndFactory(t *testing.T) {
	srv, capture := newCaptureServer(t, http.StatusOK, `{"ok":true}`)
	factory := NewFactory(Config{BaseURL: srv.URL, Version: "v21.0"})
	sc := factory.NewSessionClient(Credentials{AccessToken: "tok", PhoneNumberID: "555", WABAID: "waba"})

	if sc.PhoneNumberID() != "555" {
		t.Errorf("PhoneNumberID = %q", sc.PhoneNumberID())
	}
	if sc.MessagesPath() != "555/messages" {
		t.Errorf("MessagesPath = %q", sc.MessagesPath())
	}
	if _, err := sc.PostJSON(t.Context(), sc.MessagesPath(), nil, map[string]any{"type": "text"}); err != nil {
		t.Fatalf("PostJSON() error: %v", err)
	}
	req := capture()
	if req.Path != "/v21.0/555/messages" {
		t.Errorf("path = %q", req.Path)
	}
	if req.Authorization != "Bearer tok" {
		t.Errorf("authorization = %q", req.Authorization)
	}
}

func TestNewDefaults(t *testing.T) {
	c := New(Config{})
	if c.BaseURL() != DefaultBaseURL || c.Version() != DefaultVersion {
		t.Fatalf("defaults = %q %q", c.BaseURL(), c.Version())
	}
	if c.timeout != DefaultTimeout || c.maxResponseBytes != DefaultMaxResponseBytes {
		t.Fatalf("timeout/cap defaults = %v %d", c.timeout, c.maxResponseBytes)
	}
}

func TestRawMessageJSONPassesThrough(t *testing.T) {
	srv, capture := newCaptureServer(t, http.StatusOK, `{}`)
	client := New(Config{BaseURL: srv.URL})
	raw := json.RawMessage(`{"already":"encoded"}`)
	if _, err := client.Post(t.Context(), Credentials{}, "me", nil, raw); err != nil {
		t.Fatalf("Post() error: %v", err)
	}
	if got := capture().Body; got != string(raw) {
		t.Errorf("body = %q, want %q", got, raw)
	}
}
