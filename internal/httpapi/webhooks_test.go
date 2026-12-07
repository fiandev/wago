package httpapi

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/wa"
	"github.com/fiandev/wago/internal/webhook"
)

func TestWebhooksSSRFRulesAndAuth(t *testing.T) {
	srv, _ := newTestServer(t)

	// Unauthenticated -> 401
	rec, _ := doJSON(t, srv, http.MethodGet, "/api/v1/sessions/s1/webhooks", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	// Unknown session -> 404
	rec, _ = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/missing/webhooks", testSuperadmin, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}

	// Create session
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions", testSuperadmin, map[string]any{"id": "wh-1"})
	if rec.Code != http.StatusOK {
		t.Fatalf("create session: %d %s", rec.Code, rec.Body.String())
	}

	// SSRF blocked URLs -> 400
	badURLs := []string{
		"http://127.0.0.1:8080/hook",
		"http://169.254.169.254/latest/meta-data",
		"http://10.0.0.1/internal",
		"ftp://example.com/hook",
	}
	for _, u := range badURLs {
		rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/wh-1/webhooks", testSuperadmin, map[string]any{
			"url":    u,
			"events": []string{"message"},
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for SSRF URL %q, got %d: %s", u, rec.Code, rec.Body.String())
		}
	}
}

func TestWebhooksLifecycleDLQAndHMACDelivery(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, a := newTestServerWithDriver(t, drv)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go a.Webhooks.Start(ctx)
	a.Webhooks.SetRetryDelayFn(func(int) time.Duration { return time.Millisecond })

	var mu sync.Mutex
	var received []struct {
		sig     string
		ts      string
		ver     string
		rawBody string
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		received = append(received, struct {
			sig     string
			ts      string
			ver     string
			rawBody string
		}{
			sig:     r.Header.Get("X-Webhook-Signature"),
			ts:      r.Header.Get("X-Webhook-Timestamp"),
			ver:     r.Header.Get("X-Webhook-Signature-Version"),
			rawBody: string(b),
		})
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()
	a.Webhooks.SetHTTPClient(ts.Client())

	// Create session (autoConnect=true connects immediately)
	rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions", testSuperadmin, map[string]any{"id": "wh-live"})
	if rec.Code != http.StatusOK {
		t.Fatalf("create session: %d", rec.Code)
	}

	// Seed webhook directly in DB + runtime to point at httptest.Server (loopback).
	secret := "super-secret-signing-key"
	whCfg := model.WebhookConfig{
		ID:      "wh-id-1",
		URL:     ts.URL + "/hook",
		Events:  []model.WebhookEvent{"message"},
		Secret:  &secret,
		Enabled: true,
	}
	if err := a.DB.CreateWebhook(t.Context(), whCfg.ID, "wh-live", whCfg); err != nil {
		t.Fatalf("CreateWebhook: %v", err)
	}
	rt := a.Sessions.Get("wh-live")
	rt.AddWebhook(whCfg)

	// List webhooks -> count 1
	rec, out := doJSON(t, srv, http.MethodGet, "/api/v1/sessions/wh-live/webhooks", testSuperadmin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list webhooks: %d %s", rec.Code, rec.Body.String())
	}
	if int(out["count"].(float64)) != 1 {
		t.Fatalf("expected count=1, got %v", out["count"])
	}

	// Emit duplicate inbound messages via fake client -> only 1 webhook delivered
	fc := drv.getClient("wh-live")
	if fc == nil {
		t.Fatal("expected fakeClient")
	}
	txt := "hello from whatsapp"
	msgEvt := wa.Event{
		Kind: wa.EventMessage,
		Message: &model.MessageEventData{
			From:        "628123456789@s.whatsapp.net",
			Chat:        "628123456789@s.whatsapp.net",
			MessageID:   "WAMID-DEDUPE-1",
			Timestamp:   time.Now().UTC().Unix(),
			Type:        "text",
			MessageType: "text",
			Text:        &txt,
		},
	}
	fc.onEvent(msgEvt)
	fc.onEvent(msgEvt) // duplicate

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(received)
		mu.Unlock()
		if n >= 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(30 * time.Millisecond) // allow any duplicate to arrive if dedupe failed

	mu.Lock()
	if len(received) != 1 {
		mu.Unlock()
		t.Fatalf("expected exactly 1 delivered webhook (deduped), got %d", len(received))
	}
	got := received[0]
	mu.Unlock()

	if got.ver != webhook.SignatureVersion {
		t.Fatalf("expected signature version %q, got %q", webhook.SignatureVersion, got.ver)
	}
	tsInt, err := strconv.ParseInt(got.ts, 10, 64)
	if err != nil {
		t.Fatalf("invalid timestamp header %q: %v", got.ts, err)
	}
	expectedSig := webhook.SignPayload(secret, tsInt, got.rawBody)
	if got.sig != expectedSig {
		t.Fatalf("HMAC mismatch: got %q want %q", got.sig, expectedSig)
	}

	// DLQ list + replay
	a.Webhooks.DLQPush(webhook.DLQEntry{
		ID:         "dlq-1",
		SessionID:  "wh-live",
		WebhookURL: whCfg.URL,
		Event:      "message",
		Payload:    `{"event":"message","replayed":true}`,
		Secret:     &secret,
		LastError:  "timeout",
		Attempts:   3,
		FailedAt:   time.Now().UTC().Unix(),
	})
	rec, out = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/wh-live/webhooks/dlq", testSuperadmin, nil)
	if rec.Code != http.StatusOK || int(out["count"].(float64)) != 1 {
		t.Fatalf("list dlq: %d %v", rec.Code, out)
	}
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/wh-live/webhooks/dlq/dlq-1/replay", testSuperadmin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("replay dlq: %d %s", rec.Code, rec.Body.String())
	}

	// Re-enable & delete webhook
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/wh-live/webhooks/wh-id-1/enable", testSuperadmin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("reenable webhook: %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, srv, http.MethodDelete, "/api/v1/sessions/wh-live/webhooks/wh-id-1", testSuperadmin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete webhook: %d %s", rec.Code, rec.Body.String())
	}
}
