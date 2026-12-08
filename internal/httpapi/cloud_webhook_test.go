package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fiandev/wago/internal/cloud"
	"github.com/fiandev/wago/internal/model"
)

const cloudInboundTextFixture = `{
  "object": "whatsapp_business_account",
  "entry": [{
    "id": "102290129340398",
    "changes": [{
      "value": {
        "messaging_product": "whatsapp",
        "metadata": {"display_phone_number": "15550783881", "phone_number_id": "pn-cloud-main"},
        "contacts": [{"profile": {"name": "Sheena Nelson"}, "wa_id": "16505551234"}],
        "messages": [{
          "from": "16505551234",
          "id": "wamid.TEXT-1",
          "timestamp": "1749416384",
          "type": "text",
          "text": {"body": "Does it come in another color?"},
          "context": {"from": "15550783881", "id": "wamid.ORIGINAL"}
        }]
      },
      "field": "messages"
    }]
  }]
}`

const cloudStatusFixture = `{
  "object": "whatsapp_business_account",
  "entry": [{
    "id": "102290129340398",
    "changes": [{
      "value": {
        "messaging_product": "whatsapp",
        "metadata": {"display_phone_number": "15550783881", "phone_number_id": "pn-cloud-main"},
        "statuses": [{
          "id": "wamid.OUT-1",
          "recipient_id": "16505551234",
          "status": "delivered",
          "timestamp": "1749416386",
          "conversation": {"id": "c1"},
          "pricing": {"billable": true, "category": "utility"}
        }]
      },
      "field": "messages"
    }]
  }]
}`

func signedCloudDelivery(t *testing.T, srv *Server, sessionID string, body []byte, secret string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/"+sessionID+"/cloud/webhook", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Hub-Signature-256", cloud.SignMetaPayload(secret, body))
	rec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	return rec
}

func TestCloudWebhookVerifyHandshake(t *testing.T) {
	srv, _, _ := newTestServerWithCloud(t)

	rec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/api/v1/sessions/cloud-main/cloud/webhook?hub.mode=subscribe&hub.verify_token=verify-cloud-main&hub.challenge=chal-123", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("verify = %d %s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != "chal-123" {
		t.Errorf("challenge = %q", rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Errorf("content type = %q", ct)
	}

	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/api/v1/sessions/cloud-main/cloud/webhook?hub.mode=subscribe&hub.verify_token=wrong&hub.challenge=chal-123", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("wrong token = %d, want 403", rec.Code)
	}
	if rec.Body.String() != "verification failed" {
		t.Errorf("body = %q", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/api/v1/sessions/missing/cloud/webhook?hub.mode=subscribe&hub.verify_token=v&hub.challenge=c", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown session = %d, want 404", rec.Code)
	}

	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/api/v1/sessions/web-main/cloud/webhook?hub.mode=subscribe&hub.verify_token=v&hub.challenge=c", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("web session = %d, want 400", rec.Code)
	}
}

func TestCloudWebhookReceiveNormalizesAndDedupes(t *testing.T) {
	srv, a, _ := newTestServerWithCloud(t)
	rt := a.Sessions.GetOrCreate("cloud-main", t.TempDir())
	events, unsubscribe := rt.SubscribeEvents()
	defer unsubscribe()

	body := []byte(cloudInboundTextFixture)
	rec := signedCloudDelivery(t, srv, "cloud-main", body, "app-secret-cloud-main")
	if rec.Code != http.StatusOK {
		t.Fatalf("receive = %d %s", rec.Code, rec.Body.String())
	}

	event := waitCloudEvent(t, events)
	var envelope struct {
		SessionID string          `json:"session_id"`
		Event     string          `json:"event"`
		Offline   bool            `json:"offline"`
		Data      json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(event), &envelope); err != nil {
		t.Fatalf("decode event: %v", err)
	}
	if envelope.SessionID != "cloud-main" || envelope.Event != "message" || envelope.Offline {
		t.Errorf("envelope = %+v", envelope)
	}
	var data map[string]any
	if err := json.Unmarshal(envelope.Data, &data); err != nil {
		t.Fatalf("decode data: %v", err)
	}
	if data["text"] != "Does it come in another color?" || data["message_id"] != "wamid.TEXT-1" {
		t.Errorf("event data = %v", data)
	}
	if data["push_name"] != "Sheena Nelson" || data["is_group"] != false {
		t.Errorf("event data = %v", data)
	}

	// A redelivery of the same message must not produce a second event.
	rec = signedCloudDelivery(t, srv, "cloud-main", body, "app-secret-cloud-main")
	if rec.Code != http.StatusOK {
		t.Fatalf("duplicate receive = %d", rec.Code)
	}
	select {
	case extra := <-events:
		t.Fatalf("duplicate delivery produced another event: %s", extra)
	case <-time.After(150 * time.Millisecond):
	}
}

func TestCloudWebhookReceiveStatusesBecomeReceipts(t *testing.T) {
	srv, a, _ := newTestServerWithCloud(t)
	rt := a.Sessions.GetOrCreate("cloud-main", t.TempDir())
	events, unsubscribe := rt.SubscribeEvents()
	defer unsubscribe()

	rec := signedCloudDelivery(t, srv, "cloud-main", []byte(cloudStatusFixture), "app-secret-cloud-main")
	if rec.Code != http.StatusOK {
		t.Fatalf("receive = %d", rec.Code)
	}

	raw := waitCloudEvent(t, events)
	var envelope struct {
		Event string          `json:"event"`
		Data  json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if envelope.Event != "receipt" {
		t.Errorf("event = %q, want receipt", envelope.Event)
	}
	var data map[string]any
	if err := json.Unmarshal(envelope.Data, &data); err != nil {
		t.Fatalf("decode data: %v", err)
	}
	if data["provider"] != "whatsapp_cloud" || data["status"] != "delivered" || data["message_id"] != "wamid.OUT-1" {
		t.Errorf("receipt data = %v", data)
	}
}

func TestCloudWebhookReceiveSignatureAndGuard(t *testing.T) {
	srv, _, _ := newTestServerWithCloud(t)
	body := []byte(cloudInboundTextFixture)

	// Wrong signature is rejected before parsing (the body is valid here).
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/cloud-main/cloud/webhook", strings.NewReader(string(body)))
	req.Header.Set("X-Hub-Signature-256", cloud.SignMetaPayload("wrong-secret", body))
	rec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong signature = %d, want 401", rec.Code)
	}

	// Missing signature.
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/sessions/cloud-main/cloud/webhook", strings.NewReader(string(body))))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing signature = %d, want 401", rec.Code)
	}

	// Wrong signature with invalid JSON still returns 401 (verified first).
	req = httptest.NewRequest(http.MethodPost, "/api/v1/sessions/cloud-main/cloud/webhook", strings.NewReader("not json"))
	req.Header.Set("X-Hub-Signature-256", "sha256=deadbeef")
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid signature + invalid json = %d, want 401", rec.Code)
	}

	// Valid signature over invalid JSON -> 400.
	rec = signedCloudDelivery(t, srv, "cloud-main", []byte("not json"), "app-secret-cloud-main")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid json = %d, want 400", rec.Code)
	}

	// Unknown session -> 404, non-cloud session -> 400.
	rec = signedCloudDelivery(t, srv, "missing", body, "x")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown = %d, want 404", rec.Code)
	}
	rec = signedCloudDelivery(t, srv, "web-main", body, "x")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("web session = %d, want 400", rec.Code)
	}

	// Over-sized body -> 413.
	huge := make([]byte, cloudWebhookMaxBodyBytes+1)
	rec = signedCloudDelivery(t, srv, "cloud-main", huge, "app-secret-cloud-main")
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize = %d, want 413", rec.Code)
	}
}

func TestCloudWebhookDeliversToRegisteredWebhook(t *testing.T) {
	srv, a, _ := newTestServerWithCloud(t)

	var mu sync.Mutex
	var payloads []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		payloads = append(payloads, string(b))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()
	a.Webhooks.SetHTTPClient(ts.Client())
	a.Webhooks.SetRetryDelayFn(func(int) time.Duration { return 0 })

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go a.Webhooks.Start(ctx)

	wh := model.WebhookConfig{
		ID:      "wh-cloud",
		URL:     ts.URL + "/hook",
		Events:  []model.WebhookEvent{model.EventMessage},
		Enabled: true,
	}
	if err := a.DB.CreateWebhook(t.Context(), wh.ID, "cloud-main", wh); err != nil {
		t.Fatalf("CreateWebhook: %v", err)
	}

	rec := signedCloudDelivery(t, srv, "cloud-main", []byte(cloudInboundTextFixture), "app-secret-cloud-main")
	if rec.Code != http.StatusOK {
		t.Fatalf("receive = %d", rec.Code)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(payloads)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(payloads) != 1 {
		t.Fatalf("delivered %d webhooks, want 1", len(payloads))
	}
	if !strings.Contains(payloads[0], `"text":"Does it come in another color?"`) {
		t.Errorf("payload = %s", payloads[0])
	}
	if !strings.Contains(payloads[0], `"event":"message"`) {
		t.Errorf("payload = %s", payloads[0])
	}
}

func waitCloudEvent(t *testing.T, events <-chan string) string {
	t.Helper()
	select {
	case event := <-events:
		return event
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for a cloud event")
		return ""
	}
}
