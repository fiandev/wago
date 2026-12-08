package httpapi

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/fiandev/wago/internal/config"
	"github.com/fiandev/wago/internal/model"
)

func decodeGraphBody(t *testing.T, req fakeGraphRequest) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(req.Body, &body); err != nil {
		t.Fatalf("decode graph body %q: %v", req.Body, err)
	}
	return body
}

func TestSendTemplateCloud(t *testing.T) {
	t.Run("happy path builds the Graph template payload", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		fg.Script(http.StatusOK, `{"messages":[{"id":"wamid.TPL"}]}`)

		body := map[string]any{
			"to":            "+62 812-3456-7890",
			"name":          "order_confirmation",
			"language_code": "en_US",
			"components": []any{
				map[string]any{
					"type":       "body",
					"parameters": []any{map[string]any{"type": "text", "text": "Ada"}},
				},
			},
		}
		rec := cloudRequest(t, srv, http.MethodPost,
			"/api/v1/sessions/cloud-main/messages/template", body, true)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
		}

		var resp model.MessageResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode MessageResponse: %v", err)
		}
		if resp.MessageID != "wamid.TPL" {
			t.Errorf("message_id = %q, want wamid.TPL", resp.MessageID)
		}
		if resp.To != "6281234567890" {
			t.Errorf("to = %q, want 6281234567890", resp.To)
		}
		if resp.Timestamp <= 0 {
			t.Errorf("timestamp = %d, want positive", resp.Timestamp)
		}

		req := fg.Request(t, 1, http.MethodPost, "/v21.0/pn-cloud-main/messages")
		if got := req.Header.Get("Authorization"); got != "Bearer EAAG-test-access-token" {
			t.Errorf("authorization = %q, want session bearer token", got)
		}
		got := decodeGraphBody(t, req)
		want := map[string]any{
			"messaging_product": "whatsapp",
			"recipient_type":    "individual",
			"to":                "6281234567890",
			"type":              "template",
			"template": map[string]any{
				"name":     "order_confirmation",
				"language": map[string]any{"code": "en_US"},
				"components": []any{
					map[string]any{
						"type":       "body",
						"parameters": []any{map[string]any{"type": "text", "text": "Ada"}},
					},
				},
			},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("payload = %s, want %v", req.Body, want)
		}
	})

	t.Run("omitted components are sent as null", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		fg.Script(http.StatusOK, `{"messages":[{"id":"wamid.TPL"}]}`)

		rec := cloudRequest(t, srv, http.MethodPost,
			"/api/v1/sessions/cloud-main/messages/template", map[string]any{
				"to":            "6281234567890",
				"name":          "hello_world",
				"language_code": "en_US",
			}, true)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
		}
		req := fg.Request(t, 1, http.MethodPost, "/v21.0/pn-cloud-main/messages")
		got := decodeGraphBody(t, req)
		tmpl, ok := got["template"].(map[string]any)
		if !ok {
			t.Fatalf("template = %v, want an object", got["template"])
		}
		if value, present := tmpl["components"]; !present || value != nil {
			t.Errorf("components = %v (present=%v), want explicit null", value, present)
		}
	})

	t.Run("missing required fields are a 400 with zero outbound", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		cases := []map[string]any{
			{"name": "hello_world", "language_code": "en_US"},
			{"to": "6281234567890", "language_code": "en_US"},
			{"to": "6281234567890", "name": "hello_world"},
			{"to": "", "name": "hello_world", "language_code": "en_US"},
		}
		for _, body := range cases {
			rec := cloudRequest(t, srv, http.MethodPost,
				"/api/v1/sessions/cloud-main/messages/template", body, true)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("body %v: status = %d, want 400", body, rec.Code)
			}
		}
		if n := fg.Count(); n != 0 {
			t.Fatalf("graph requests = %d, want 0", n)
		}
	})

	t.Run("invalid recipient is a 400 with zero outbound", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		rec := cloudRequest(t, srv, http.MethodPost,
			"/api/v1/sessions/cloud-main/messages/template", map[string]any{
				"to":            "not-a-number",
				"name":          "hello_world",
				"language_code": "en_US",
			}, true)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
		if n := fg.Count(); n != 0 {
			t.Fatalf("graph requests = %d, want 0", n)
		}
	})

	t.Run("web session is rejected before any outbound call", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		rec := cloudRequest(t, srv, http.MethodPost,
			"/api/v1/sessions/web-main/messages/template", map[string]any{
				"to":            "6281234567890",
				"name":          "hello_world",
				"language_code": "en_US",
			}, true)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
		}
		env := decodeErrorEnvelope(t, rec)
		if env.Error.Message != "Not a whatsapp_cloud session" {
			t.Errorf("message = %q", env.Error.Message)
		}
		if n := fg.Count(); n != 0 {
			t.Fatalf("graph requests = %d, want 0", n)
		}
	})

	t.Run("unknown session is a 404 with zero outbound", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		rec := cloudRequest(t, srv, http.MethodPost,
			"/api/v1/sessions/missing/messages/template", map[string]any{
				"to":            "6281234567890",
				"name":          "hello_world",
				"language_code": "en_US",
			}, true)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body %s)", rec.Code, rec.Body.String())
		}
		if n := fg.Count(); n != 0 {
			t.Fatalf("graph requests = %d, want 0", n)
		}
	})

	t.Run("Meta 4xx becomes a 400", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		fg.Script(http.StatusBadRequest, `{"error":{"message":"template does not exist"}}`)
		rec := cloudRequest(t, srv, http.MethodPost,
			"/api/v1/sessions/cloud-main/messages/template", map[string]any{
				"to":            "6281234567890",
				"name":          "missing_template",
				"language_code": "en_US",
			}, true)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
		}
		env := decodeErrorEnvelope(t, rec)
		if !strings.Contains(env.Error.Message, "Meta rejected the request (400)") {
			t.Errorf("message = %q, want Meta rejection", env.Error.Message)
		}
		if n := fg.Count(); n != 1 {
			t.Fatalf("graph requests = %d, want 1", n)
		}
	})
}

func TestSendTypingCloud(t *testing.T) {
	t.Run("happy path mirrors the Rust typing payload", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		fg.Script(http.StatusOK, `{"success":true}`)

		rec := cloudRequest(t, srv, http.MethodPost,
			"/api/v1/sessions/cloud-main/cloud/typing",
			map[string]any{"message_id": "wamid.HBgLMTU1"}, true)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
		}
		req := fg.Request(t, 1, http.MethodPost, "/v21.0/pn-cloud-main/messages")
		if got := req.Header.Get("Authorization"); got != "Bearer EAAG-test-access-token" {
			t.Errorf("authorization = %q", got)
		}
		got := decodeGraphBody(t, req)
		want := map[string]any{
			"messaging_product": "whatsapp",
			"status":            "read",
			"message_id":        "wamid.HBgLMTU1",
			"typing_indicator":  map[string]any{"type": "text"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("payload = %s, want %v", req.Body, want)
		}
	})

	t.Run("missing message_id is a 400 with zero outbound", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		rec := cloudRequest(t, srv, http.MethodPost,
			"/api/v1/sessions/cloud-main/cloud/typing", map[string]any{}, true)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
		}
		if n := fg.Count(); n != 0 {
			t.Fatalf("graph requests = %d, want 0", n)
		}
	})

	t.Run("web session is rejected before any outbound call", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		rec := cloudRequest(t, srv, http.MethodPost,
			"/api/v1/sessions/web-main/cloud/typing",
			map[string]any{"message_id": "wamid.X"}, true)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
		}
		if env := decodeErrorEnvelope(t, rec); env.Error.Message != "Not a whatsapp_cloud session" {
			t.Errorf("message = %q", env.Error.Message)
		}
		if n := fg.Count(); n != 0 {
			t.Fatalf("graph requests = %d, want 0", n)
		}
	})

	t.Run("unknown session is a 404", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		rec := cloudRequest(t, srv, http.MethodPost,
			"/api/v1/sessions/missing/cloud/typing",
			map[string]any{"message_id": "wamid.X"}, true)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body %s)", rec.Code, rec.Body.String())
		}
		if n := fg.Count(); n != 0 {
			t.Fatalf("graph requests = %d, want 0", n)
		}
	})

	t.Run("Meta 4xx becomes a 400", func(t *testing.T) {
		srv, _, fg := newTestServerWithCloud(t)
		fg.Script(http.StatusBadRequest, `{"error":{"message":"message not found"}}`)
		rec := cloudRequest(t, srv, http.MethodPost,
			"/api/v1/sessions/cloud-main/cloud/typing",
			map[string]any{"message_id": "wamid.X"}, true)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
		}
		if n := fg.Count(); n != 1 {
			t.Fatalf("graph requests = %d, want 1", n)
		}
	})
}

// TestCloudNonTextMessageOpsDeferred covers the nine message operations that
// are not Cloud-dispatched yet: they must return the shared 501 envelope for a
// Cloud session and keep returning 503 for a disconnected Web session.
func TestCloudNonTextMessageOpsDeferred(t *testing.T) {
	cases := []struct {
		op   string
		path string
		body map[string]any
	}{
		{"send_location", "/messages/location", map[string]any{"to": "6281234567890", "latitude": 1.5, "longitude": 2.5}},
		{"send_contact", "/messages/contact", map[string]any{"to": "6281234567890", "contact": map[string]any{"display_name": "Ada", "phones": []any{map[string]any{"number": "+62811"}}}}},
		{"send_poll", "/messages/poll", map[string]any{"to": "6281234567890", "name": "Pick", "options": []any{"a", "b"}}},
		{"edit_message", "/messages/edit", map[string]any{"to": "6281234567890", "message_id": "m1", "text": "new"}},
		{"revoke_message", "/messages/revoke", map[string]any{"to": "6281234567890", "message_id": "m1"}},
		{"send_reaction", "/messages/react", map[string]any{"to": "6281234567890", "message_id": "m1", "emoji": "👍"}},
		{"mark_as_read", "/messages/read", map[string]any{"chat_jid": "6281234567890", "message_ids": []any{"m1"}}},
		{"send_pin_message", "/messages/pin", map[string]any{"chat": "6281234567890", "message_id": "m1"}},
		{"forward_message", "/messages/forward", map[string]any{"to": "6281234567890", "text": "forwarded"}},
	}

	for _, tc := range cases {
		t.Run(tc.op, func(t *testing.T) {
			srv, _, fg := newTestServerWithCloud(t)

			rec := cloudRequest(t, srv, http.MethodPost,
				"/api/v1/sessions/cloud-main"+tc.path, tc.body, true)
			if rec.Code != http.StatusNotImplemented {
				t.Fatalf("cloud session status = %d, want 501 (body %s)", rec.Code, rec.Body.String())
			}
			env := decodeErrorEnvelope(t, rec)
			if env.Success || env.Error.Code != http.StatusNotImplemented {
				t.Fatalf("envelope = %+v, want 501", env)
			}
			if !strings.Contains(env.Error.Message, tc.op) {
				t.Errorf("message = %q, want it to name %s", env.Error.Message, tc.op)
			}
			if n := fg.Count(); n != 0 {
				t.Fatalf("graph requests = %d, want 0", n)
			}

			rec = cloudRequest(t, srv, http.MethodPost,
				"/api/v1/sessions/web-main"+tc.path, tc.body, true)
			if rec.Code != http.StatusServiceUnavailable {
				t.Fatalf("web session status = %d, want 503 (body %s)", rec.Code, rec.Body.String())
			}
			if n := fg.Count(); n != 0 {
				t.Fatalf("graph requests after web call = %d, want 0", n)
			}
		})
	}
}

// TestSendTextProviderRouting proves send_text goes to Graph for a Cloud
// session and still uses the Web driver for a whatsapp_web session.
func TestSendTextProviderRouting(t *testing.T) {
	fg := newFakeGraph(t)
	drv := &fakeDriver{autoConnect: true}
	srv, a := newTestServerWithConfig(t, drv, func(cfg *config.Config) {
		cfg.WhatsAppCloudGraphBaseURL = fg.URL
		cfg.WhatsAppCloudAPIVersion = "v21.0"
		cfg.WhatsAppCloudTimeoutMS = 5000
		cfg.WhatsAppCloudMaxResponseBytes = 8 << 20
		cfg.MessageHistoryEnabled = true
	})
	seedCloudSession(t, a, "cloud-main")
	fc := setupConnectedSession(t, drv, srv, "web-main")

	fg.Script(http.StatusOK, `{"messages":[{"id":"wamid.CLOUDTEXT"}]}`)
	rec, out := doJSON(t, srv, http.MethodPost,
		"/api/v1/sessions/cloud-main/messages/text", testSuperadmin, map[string]any{
			"to":           "+62 812-3456-7890",
			"text":         "hello cloud",
			"link_preview": true,
			"reply_to":     "wamid.REPLY",
		})
	if rec.Code != http.StatusOK {
		t.Fatalf("cloud send_text status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if out["status"] != "sent" || out["message_id"] != "wamid.CLOUDTEXT" || out["to"] != "6281234567890" {
		t.Fatalf("cloud send_text response = %v", out)
	}
	if drv.getClient("cloud-main") != nil {
		t.Fatal("cloud send_text must never open a WhatsApp Web driver client")
	}

	req := fg.Request(t, 1, http.MethodPost, "/v21.0/pn-cloud-main/messages")
	if got := req.Header.Get("Authorization"); got != "Bearer EAAG-test-access-token" {
		t.Errorf("authorization = %q", got)
	}
	var payload map[string]any
	if err := json.Unmarshal(req.Body, &payload); err != nil {
		t.Fatalf("decode graph payload: %v", err)
	}
	want := map[string]any{
		"messaging_product": "whatsapp",
		"recipient_type":    "individual",
		"to":                "6281234567890",
		"type":              "text",
		"text":              map[string]any{"preview_url": true, "body": "hello cloud"},
		"context":           map[string]any{"message_id": "wamid.REPLY"},
	}
	if !reflect.DeepEqual(payload, want) {
		t.Errorf("payload = %s, want %v", req.Body, want)
	}

	// The cloud send landed in history (best effort ingest, same as the Web path).
	hits, _, err := a.DB.ListSessionMessages(t.Context(), "cloud-main", nil, 10)
	if err != nil {
		t.Fatalf("ListSessionMessages: %v", err)
	}
	if len(hits) != 1 || hits[0].MessageID != "wamid.CLOUDTEXT" {
		t.Fatalf("history hits = %+v, want the cloud message", hits)
	}

	// A Web session still uses the driver and never touches Graph.
	before := fg.Count()
	rec, out = doJSON(t, srv, http.MethodPost,
		"/api/v1/sessions/web-main/messages/text", testSuperadmin, map[string]any{
			"to":   "6281234567891",
			"text": "hello web",
		})
	if rec.Code != http.StatusOK || out["status"] != "sent" {
		t.Fatalf("web send_text = %d %v", rec.Code, out)
	}
	if len(fc.sentTexts) != 1 || fc.sentTexts[0].Params.Text != "hello web" {
		t.Fatalf("web driver sends = %+v, want one text send", fc.sentTexts)
	}
	if fg.Count() != before {
		t.Fatalf("web send_text touched Graph (%d -> %d requests)", before, fg.Count())
	}

	// send_at guard still applies on both providers: nothing is sent now.
	future := time.Now().UTC().Add(1 * time.Hour).Format(time.RFC3339)
	rec, out = doJSON(t, srv, http.MethodPost,
		"/api/v1/sessions/cloud-main/messages/text", testSuperadmin, map[string]any{
			"to": "6281234567890", "text": "later", "send_at": future,
		})
	if rec.Code != http.StatusOK || out["status"] != "pending" {
		t.Fatalf("cloud scheduled send = %d %v, want pending", rec.Code, out)
	}
	if fg.Count() != before {
		t.Fatalf("scheduled cloud send touched Graph")
	}
	rec, out = doJSON(t, srv, http.MethodPost,
		"/api/v1/sessions/web-main/messages/text", testSuperadmin, map[string]any{
			"to": "6281234567891", "text": "later", "send_at": future,
		})
	if rec.Code != http.StatusOK || out["status"] != "pending" {
		t.Fatalf("web scheduled send = %d %v, want pending", rec.Code, out)
	}
	if len(fc.sentTexts) != 1 {
		t.Fatalf("scheduled web send reached the driver: %+v", fc.sentTexts)
	}
}
