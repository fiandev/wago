package app

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/fiandev/wago/internal/config"
	"github.com/fiandev/wago/internal/metrics"
	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/store"
)

// capturedGraphRequest is one request the fake Graph API observed.
type capturedGraphRequest struct {
	Method string
	Path   string
	Header http.Header
	Body   []byte
}

// captureGraph is a small scriptable Graph API double for app-level send tests.
type captureGraph struct {
	URL string

	srv *httptest.Server

	mu       sync.Mutex
	requests []capturedGraphRequest
	status   int
	reply    string
}

func newCaptureGraph(t *testing.T) *captureGraph {
	t.Helper()
	cg := &captureGraph{status: http.StatusOK, reply: `{"messages":[{"id":"wamid.CLOUD"}]}`}
	cg.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		cg.mu.Lock()
		cg.requests = append(cg.requests, capturedGraphRequest{
			Method: r.Method,
			Path:   r.URL.Path,
			Header: r.Header.Clone(),
			Body:   body,
		})
		status, reply := cg.status, cg.reply
		cg.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(cg.srv.Close)
	cg.URL = cg.srv.URL
	return cg
}

func (c *captureGraph) script(status int, reply string) {
	c.mu.Lock()
	c.status = status
	c.reply = reply
	c.mu.Unlock()
}

func (c *captureGraph) requestsSnapshot() []capturedGraphRequest {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]capturedGraphRequest, len(c.requests))
	copy(out, c.requests)
	return out
}

func newCloudTestApp(t *testing.T) (*App, *store.DB, *captureGraph) {
	t.Helper()
	cg := newCaptureGraph(t)
	cfg := &config.Config{
		SQLitePath:                    filepath.Join(t.TempDir(), "test.db"),
		WhatsAppStoragePath:           t.TempDir(),
		SuperadminToken:               "test-superadmin-token",
		JWTSecret:                     "test-jwt-secret",
		MessageHistoryEnabled:         true,
		WhatsAppCloudGraphBaseURL:     cg.URL,
		WhatsAppCloudAPIVersion:       "v21.0",
		WhatsAppCloudTimeoutMS:        5000,
		WhatsAppCloudMaxResponseBytes: 8 << 20,
	}
	db, err := store.Open(t.Context(), cfg)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(t.Context()); err != nil {
		t.Fatalf("db.Migrate: %v", err)
	}

	a := NewWithDriver(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), db, metrics.New(), nil, "test")

	ctx := t.Context()
	if _, err := db.CreateSession(ctx, "cloud-main", nil, t.TempDir()); err != nil {
		t.Fatalf("seed cloud session: %v", err)
	}
	if err := db.SaveCloudCredentials(ctx, "cloud-main", store.CloudCredentials{
		WABAID:        "waba-main",
		PhoneNumberID: "pn-cloud-main",
		AccessToken:   "EAAG-test-access-token",
	}); err != nil {
		t.Fatalf("seed cloud credentials: %v", err)
	}
	if _, err := db.CreateSession(ctx, "web-main", nil, t.TempDir()); err != nil {
		t.Fatalf("seed web session: %v", err)
	}
	return a, db, cg
}

func appStrPtr(v string) *string { return &v }

func TestCloudSessionClientDetection(t *testing.T) {
	a, _, _ := newCloudTestApp(t)
	ctx := t.Context()

	sc, isCloud, err := a.cloudSessionClient(ctx, "cloud-main")
	if err != nil || !isCloud || sc == nil {
		t.Fatalf("cloud session: sc=%v isCloud=%v err=%v", sc, isCloud, err)
	}
	if sc.PhoneNumberID() != "pn-cloud-main" {
		t.Errorf("phone number id = %q", sc.PhoneNumberID())
	}

	if _, isCloud, err := a.cloudSessionClient(ctx, "web-main"); err != nil || isCloud {
		t.Fatalf("web session: isCloud=%v err=%v, want false/nil", isCloud, err)
	}
	if _, isCloud, err := a.cloudSessionClient(ctx, "missing"); err != nil || isCloud {
		t.Fatalf("unknown session: isCloud=%v err=%v, want false/nil", isCloud, err)
	}

	if got, err := a.IsCloudSession(ctx, "cloud-main"); err != nil || !got {
		t.Fatalf("IsCloudSession(cloud-main) = %v/%v", got, err)
	}
	if got, err := a.IsCloudSession(ctx, "web-main"); err != nil || got {
		t.Fatalf("IsCloudSession(web-main) = %v/%v", got, err)
	}
}

func TestCloudSessionClientMissingCredentials(t *testing.T) {
	a, db, _ := newCloudTestApp(t)
	ctx := t.Context()
	if err := db.SaveCloudCredentials(ctx, "cloud-main", store.CloudCredentials{PhoneNumberID: "pn"}); err != nil {
		t.Fatalf("clear token: %v", err)
	}
	if _, _, err := a.cloudSessionClient(ctx, "cloud-main"); err == nil {
		t.Fatal("expected missing-credentials error")
	} else {
		var badReq *model.BadRequestError
		if !errors.As(err, &badReq) {
			t.Fatalf("error = %T %v, want *model.BadRequestError", err, err)
		}
	}
}

func TestSendTextCloudDispatchesToGraph(t *testing.T) {
	a, db, cg := newCloudTestApp(t)
	ctx := t.Context()

	resp, err := a.SendText(ctx, "cloud-main", "+62 812-3456-7890", model.SendTextParams{
		Text:        "hello cloud",
		LinkPreview: true,
		ReplyTo:     appStrPtr("wamid.REPLY"),
	}, false)
	if err != nil {
		t.Fatalf("SendText: %v", err)
	}
	if resp.Status != "sent" || resp.MessageID == nil || *resp.MessageID != "wamid.CLOUD" {
		t.Fatalf("response = %+v", resp)
	}
	if resp.To == nil || *resp.To != "6281234567890" {
		t.Fatalf("response.to = %v, want 6281234567890", resp.To)
	}

	reqs := cg.requestsSnapshot()
	if len(reqs) != 1 {
		t.Fatalf("graph requests = %d, want 1", len(reqs))
	}
	req := reqs[0]
	if req.Method != http.MethodPost || req.Path != "/v21.0/pn-cloud-main/messages" {
		t.Errorf("graph request = %s %s", req.Method, req.Path)
	}
	if got := req.Header.Get("Authorization"); got != "Bearer EAAG-test-access-token" {
		t.Errorf("authorization = %q", got)
	}

	var got map[string]any
	if err := json.Unmarshal(req.Body, &got); err != nil {
		t.Fatalf("decode payload %q: %v", req.Body, err)
	}
	want := map[string]any{
		"messaging_product": "whatsapp",
		"recipient_type":    "individual",
		"to":                "6281234567890",
		"type":              "text",
		"text":              map[string]any{"preview_url": true, "body": "hello cloud"},
		"context":           map[string]any{"message_id": "wamid.REPLY"},
	}
	if !jsonEqual(t, got, want) {
		t.Errorf("payload = %s, want %v", req.Body, want)
	}

	// History ingest is best effort but configured on in this test.
	hits, _, err := db.ListSessionMessages(ctx, "cloud-main", nil, 10)
	if err != nil {
		t.Fatalf("ListSessionMessages: %v", err)
	}
	if len(hits) != 1 || hits[0].MessageID != "wamid.CLOUD" {
		t.Fatalf("history hits = %+v, want the cloud message id", hits)
	}
}

func TestSendTextCloudGraphErrorMapsToBadRequest(t *testing.T) {
	a, _, cg := newCloudTestApp(t)
	cg.script(http.StatusBadRequest, `{"error":{"message":"bad recipient"}}`)

	_, err := a.SendText(t.Context(), "cloud-main", "6281234567890", model.SendTextParams{Text: "hi"}, false)
	if err == nil {
		t.Fatal("expected an error")
	}
	var badReq *model.BadRequestError
	if !errors.As(err, &badReq) {
		t.Fatalf("error = %T %v, want *model.BadRequestError", err, err)
	}
}

func TestSendTextCloudRejectsInvalidRecipient(t *testing.T) {
	a, _, cg := newCloudTestApp(t)
	_, err := a.SendText(t.Context(), "cloud-main", "not-a-number", model.SendTextParams{Text: "hi"}, false)
	if err == nil {
		t.Fatal("expected an error")
	}
	var invalid *model.InvalidJIDError
	if !errors.As(err, &invalid) {
		t.Fatalf("error = %T %v, want *model.InvalidJIDError", err, err)
	}
	if n := len(cg.requestsSnapshot()); n != 0 {
		t.Fatalf("graph requests = %d, want 0", n)
	}
}

func jsonEqual(t *testing.T, got, want any) bool {
	t.Helper()
	gotJSON, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal got: %v", err)
	}
	wantJSON, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("marshal want: %v", err)
	}
	var gotNorm, wantNorm any
	if err := json.Unmarshal(gotJSON, &gotNorm); err != nil {
		t.Fatalf("normalise got: %v", err)
	}
	if err := json.Unmarshal(wantJSON, &wantNorm); err != nil {
		t.Fatalf("normalise want: %v", err)
	}
	return reflect.DeepEqual(gotNorm, wantNorm)
}
