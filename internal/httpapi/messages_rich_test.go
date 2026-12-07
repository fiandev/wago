package httpapi

import (
	"net/http"
	"testing"
)

func TestRichMessageEndpoints(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, _ := newTestServerWithDriver(t, drv)
	fc := setupConnectedSession(t, drv, srv, "rich1")

	cases := []struct {
		name string
		path string
		body map[string]any
	}{
		{"buttons", "/messages/buttons", map[string]any{
			"to": "6281234567890", "content_text": "Pick one",
			"buttons": []map[string]any{{"button_id": "b1", "display_text": "One"}},
		}},
		{"buttons-response", "/messages/buttons-response", map[string]any{
			"to": "6281234567890", "selected_button_id": "b1", "selected_display_text": "One",
		}},
		{"list", "/messages/list", map[string]any{
			"to": "6281234567890", "title": "Menu", "description": "Choose", "button_text": "Open",
			"sections": []map[string]any{{"title": "Sec", "rows": []map[string]any{{"row_id": "r1", "title": "Row 1"}}}},
		}},
		{"list-response", "/messages/list-response", map[string]any{
			"to": "6281234567890", "title": "Row 1", "selected_row_id": "r1",
		}},
		{"interactive", "/messages/interactive", map[string]any{
			"to": "6281234567890", "body_text": "Hello",
			"buttons": []map[string]any{{"name": "quick_reply", "button_params_json": "{}"}},
		}},
		{"interactive-response", "/messages/interactive-response", map[string]any{
			"to": "6281234567890", "name": "nfm", "params_json": "{}",
		}},
		{"cta-url", "/messages/cta-url", map[string]any{
			"to": "6281234567890", "display_text": "Visit", "url": "https://example.com", "body_text": "Click",
		}},
		{"quick-reply", "/messages/quick-reply", map[string]any{
			"to": "6281234567890", "body_text": "Choose",
			"buttons": []map[string]any{{"id": "q1", "display_text": "Yes"}},
		}},
		{"template-button-reply", "/messages/template-button-reply", map[string]any{
			"to": "6281234567890", "selected_id": "t1", "selected_display_text": "OK",
		}},
		{"comment", "/messages/comment", map[string]any{
			"to": "6281234567890", "text": "Nice!", "target_message_id": "msg-1",
		}},
		{"poll-update", "/messages/poll-update", map[string]any{
			"to": "6281234567890", "poll_message_id": "poll-1", "selected_options": []string{"hash1"},
		}},
		{"highly-structured", "/messages/highly-structured", map[string]any{
			"to": "6281234567890", "namespace": "ns", "element_name": "elem", "params": []string{"p1"},
		}},
		{"order", "/messages/order", map[string]any{
			"to": "6281234567890", "order_id": "ord-1", "status": "inquiry",
		}},
		{"invoice", "/messages/invoice", map[string]any{
			"to": "6281234567890", "note": "inv",
		}},
		{"payment-invite", "/messages/payment-invite", map[string]any{
			"to": "6281234567890", "service_type": 1,
		}},
		{"request-payment", "/messages/request-payment", map[string]any{
			"to": "6281234567890", "currency_code": "IDR", "amount1000": 50000,
		}},
		{"send-payment", "/messages/send-payment", map[string]any{
			"to": "6281234567890", "note": "paid",
		}},
		{"cancel-payment", "/messages/cancel-payment", map[string]any{
			"to": "6281234567890", "request_message_id": "req-1",
		}},
		{"decline-payment", "/messages/decline-payment", map[string]any{
			"to": "6281234567890", "request_message_id": "req-1",
		}},
		{"scheduled-call", "/messages/scheduled-call", map[string]any{
			"to": "6281234567890", "scheduled_timestamp_ms": 1700000000000, "call_type": "video",
		}},
		{"scheduled-call-edit", "/messages/scheduled-call-edit", map[string]any{
			"to": "6281234567890", "scheduled_call_message_id": "call-1", "edit_type": "cancel",
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fullPath := "/api/v1/sessions/rich1" + tc.path
			// 401 without token
			rec, _ := doJSON(t, srv, http.MethodPost, fullPath, "", tc.body)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("expected 401, got %d", rec.Code)
			}
			// 404 unknown session
			rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/unknown"+tc.path, testSuperadmin, tc.body)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("expected 404, got %d", rec.Code)
			}
			// 200 valid send
			rec, out := doJSON(t, srv, http.MethodPost, fullPath, testSuperadmin, tc.body)
			if rec.Code != http.StatusOK || out["status"] != "sent" {
				t.Fatalf("%s failed: %d %s", tc.name, rec.Code, rec.Body.String())
			}
		})
	}

	if len(fc.sentRich) != len(cases) {
		t.Fatalf("expected %d rich messages, got %d", len(cases), len(fc.sentRich))
	}
}
