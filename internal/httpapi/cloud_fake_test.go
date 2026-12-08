package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/config"
	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/store"
)

// fakeGraphRequest is one request the Graph double observed.
type fakeGraphRequest struct {
	Method   string
	Path     string
	RawQuery string
	Header   http.Header
	Body     []byte
}

// fakeGraphResponse is one scripted Graph answer.
type fakeGraphResponse struct {
	Status int
	Body   string
}

// fakeGraph is a thread-safe httptest Graph API double. Tests script responses
// in order; once the script is exhausted the last one is repeated.
type fakeGraph struct {
	URL string

	srv *httptest.Server

	mu       sync.Mutex
	requests []fakeGraphRequest
	scripted []fakeGraphResponse
}

// newFakeGraph starts a Graph double and closes it at test cleanup.
func newFakeGraph(t *testing.T) *fakeGraph {
	t.Helper()
	fg := &fakeGraph{}
	fg.srv = httptest.NewServer(http.HandlerFunc(fg.handle))
	t.Cleanup(fg.srv.Close)
	fg.URL = fg.srv.URL
	return fg
}

func (f *fakeGraph) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.requests = append(f.requests, fakeGraphRequest{
		Method:   r.Method,
		Path:     r.URL.Path,
		RawQuery: r.URL.RawQuery,
		Header:   r.Header.Clone(),
		Body:     body,
	})
	resp := fakeGraphResponse{Status: http.StatusOK, Body: `{"success":true}`}
	if len(f.scripted) > 0 {
		idx := len(f.requests) - 1
		if idx >= len(f.scripted) {
			idx = len(f.scripted) - 1
		}
		resp = f.scripted[idx]
	}
	f.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.Status)
	_, _ = io.WriteString(w, resp.Body)
}

// Script appends one response to the script.
func (f *fakeGraph) Script(status int, body string) *fakeGraph {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scripted = append(f.scripted, fakeGraphResponse{Status: status, Body: body})
	return f
}

// ScriptJSON appends a JSON-encoded response to the script.
func (f *fakeGraph) ScriptJSON(t *testing.T, status int, v any) *fakeGraph {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("fakeGraph ScriptJSON: %v", err)
	}
	return f.Script(status, string(data))
}

// Requests returns a copy of everything observed so far.
func (f *fakeGraph) Requests() []fakeGraphRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]fakeGraphRequest, len(f.requests))
	copy(out, f.requests)
	return out
}

// Request asserts the Nth (1-based) request's method and path and returns it.
func (f *fakeGraph) Request(t *testing.T, n int, method, path string) fakeGraphRequest {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if n < 1 || n > len(f.requests) {
		t.Fatalf("fakeGraph: wanted request %d, saw %d", n, len(f.requests))
	}
	req := f.requests[n-1]
	if req.Method != method || req.Path != path {
		t.Fatalf("request %d = %s %s, want %s %s", n, req.Method, req.Path, method, path)
	}
	return req
}

// LastRequest returns the final observed request.
func (f *fakeGraph) LastRequest(t *testing.T) fakeGraphRequest {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		t.Fatal("fakeGraph: no requests observed")
	}
	return f.requests[len(f.requests)-1]
}

// Count returns the number of observed requests.
func (f *fakeGraph) Count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

// newTestServerWithCloud wires the fake Graph into config and seeds one
// whatsapp_cloud session ("cloud-main") plus one whatsapp_web session
// ("web-main") for negative tests.
func newTestServerWithCloud(t *testing.T) (*Server, *app.App, *fakeGraph) {
	t.Helper()
	fg := newFakeGraph(t)
	srv, a := newTestServerWithConfig(t, &fakeDriver{}, func(cfg *config.Config) {
		cfg.WhatsAppCloudGraphBaseURL = fg.URL
		cfg.WhatsAppCloudAPIVersion = "v21.0"
		cfg.WhatsAppCloudTimeoutMS = 5000
		cfg.WhatsAppCloudMaxResponseBytes = 8 << 20
	})
	seedCloudSession(t, a, "cloud-main")
	seedWebSession(t, a, "web-main")
	return srv, a, fg
}

func seedCloudSession(t *testing.T, a *app.App, id string) {
	t.Helper()
	if _, err := a.DB.CreateSession(t.Context(), id, nil, t.TempDir()); err != nil {
		t.Fatalf("seed cloud session %s: %v", id, err)
	}
	err := a.DB.SaveCloudCredentials(t.Context(), id, store.CloudCredentials{
		WABAID:             "waba-" + id,
		PhoneNumberID:      "pn-" + id,
		AccessToken:        "EAAG-test-access-token",
		AppID:              strPtr("app-" + id),
		AppSecret:          "app-secret-" + id,
		WebhookVerifyToken: "verify-" + id,
	})
	if err != nil {
		t.Fatalf("seed cloud credentials %s: %v", id, err)
	}
}

func seedWebSession(t *testing.T, a *app.App, id string) {
	t.Helper()
	if _, err := a.DB.CreateSession(t.Context(), id, nil, t.TempDir()); err != nil {
		t.Fatalf("seed web session %s: %v", id, err)
	}
}

func strPtr(v string) *string { return &v }

// cloudRequest performs an authenticated (or not) request against srv.
func cloudRequest(t *testing.T, srv *Server, method, path string, body any, authenticated bool) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		if raw, ok := body.([]byte); ok {
			reader = bytes.NewReader(raw)
		} else {
			data, err := json.Marshal(body)
			if err != nil {
				t.Fatalf("marshal request body: %v", err)
			}
			reader = bytes.NewReader(data)
		}
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if authenticated {
		req.Header.Set("Authorization", "Bearer "+testSuperadmin)
	}
	rec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	return rec
}

func decodeErrorEnvelope(t *testing.T, rec *httptest.ResponseRecorder) ErrorEnvelope {
	t.Helper()
	var env ErrorEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope (status %d body %s): %v", rec.Code, rec.Body.String(), err)
	}
	return env
}

func TestCloudClientGuard(t *testing.T) {
	_, a, _ := newTestServerWithCloud(t)
	ctx := t.Context()

	if _, err := a.CloudClient(ctx, "missing-session"); err == nil {
		t.Fatal("expected not-found error for unknown session")
	} else {
		var nf *model.NotFoundError
		if !errors.As(err, &nf) {
			t.Fatalf("unknown session error = %T %v, want *model.NotFoundError", err, err)
		}
	}

	if _, err := a.CloudClient(ctx, "web-main"); err == nil {
		t.Fatal("expected bad-request error for web session")
	} else {
		var br *model.BadRequestError
		if !errors.As(err, &br) || br.Message != "Not a whatsapp_cloud session" {
			t.Fatalf("web session error = %v, want Not a whatsapp_cloud session", err)
		}
	}

	sc, err := a.CloudClient(ctx, "cloud-main")
	if err != nil {
		t.Fatalf("CloudClient(cloud-main) error: %v", err)
	}
	if sc.PhoneNumberID() != "pn-cloud-main" {
		t.Errorf("PhoneNumberID = %q", sc.PhoneNumberID())
	}

	// A cloud session that lost its token is treated as missing credentials.
	if err := a.DB.SaveCloudCredentials(ctx, "cloud-main", store.CloudCredentials{PhoneNumberID: "pn"}); err != nil {
		t.Fatalf("clear token: %v", err)
	}
	if _, err := a.CloudClient(ctx, "cloud-main"); err == nil {
		t.Fatal("expected missing-credentials error")
	}
}
