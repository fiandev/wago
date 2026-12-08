package httpapi

import (
	"net/http"
	"slices"
	"testing"
)

func TestLabelRoutesAuthSessionAndDisconnectedGates(t *testing.T) {
	drv := &fakeDriver{autoConnect: false}
	srv, _ := newTestServerWithDriver(t, drv)
	// Create an existing but disconnected session.
	rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions", testSuperadmin, map[string]any{"id": "lbl-off"})
	if rec.Code != http.StatusOK {
		t.Fatalf("seed session: %d %s", rec.Code, rec.Body.String())
	}

	const chatJID = "559999999999@s.whatsapp.net"
	routes := []struct {
		name   string
		method string
		suffix string
		body   any
	}{
		{"create_label", http.MethodPost, "/labels", map[string]any{"label_id": "l1", "name": "Priority"}},
		{"delete_label", http.MethodDelete, "/labels/l1", nil},
		{"add_chat_label", http.MethodPost, "/labels/l1/chats/" + chatJID, nil},
		{"remove_chat_label", http.MethodDelete, "/labels/l1/chats/" + chatJID, nil},
		{"add_message_label", http.MethodPost, "/labels/l1/messages", map[string]any{"chat_jid": chatJID, "message_id": "M1"}},
		{"remove_message_label", http.MethodPost, "/labels/l1/messages/remove", map[string]any{"chat_jid": chatJID, "message_id": "M1"}},
		{"set_quick_reply", http.MethodPut, "/quick-replies", map[string]any{"id": "qr1", "shortcut": "/hi", "message": "Hello"}},
		{"delete_quick_reply", http.MethodDelete, "/quick-replies/qr1", nil},
		{"set_link_previews", http.MethodPost, "/settings/link-previews", map[string]any{"disabled": true}},
	}

	for _, tc := range routes {
		t.Run(tc.name, func(t *testing.T) {
			if rec, _ := doJSON(t, srv, tc.method, "/api/v1/sessions/lbl-off"+tc.suffix, "", tc.body); rec.Code != http.StatusUnauthorized {
				t.Fatalf("no token: got %d, want 401", rec.Code)
			}
			if rec, _ := doJSON(t, srv, tc.method, "/api/v1/sessions/missing"+tc.suffix, testSuperadmin, tc.body); rec.Code != http.StatusNotFound {
				t.Fatalf("unknown session: got %d, want 404", rec.Code)
			}
			if rec, _ := doJSON(t, srv, tc.method, "/api/v1/sessions/lbl-off"+tc.suffix, testSuperadmin, tc.body); rec.Code != http.StatusServiceUnavailable {
				t.Fatalf("disconnected session: got %d, want 503 (%s)", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestLabelRoutesSuccessAndValidation(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, _ := newTestServerWithDriver(t, drv)
	fc := setupConnectedSession(t, drv, srv, "lbl1")
	const base = "/api/v1/sessions/lbl1"
	const chatJID = "559999999999@s.whatsapp.net"

	// Validation errors (missing required fields / wrong types / bad JID).
	badCases := []struct {
		name   string
		method string
		path   string
		body   any
	}{
		{"create_label_missing_name", http.MethodPost, base + "/labels", map[string]any{"label_id": "l1"}},
		{"create_label_empty_name", http.MethodPost, base + "/labels", map[string]any{"label_id": "l1", "name": ""}},
		{"add_chat_label_bad_jid", http.MethodPost, base + "/labels/l1/chats/bad@", nil},
		{"add_message_label_missing_id", http.MethodPost, base + "/labels/l1/messages", map[string]any{"chat_jid": chatJID}},
		{"add_message_label_bad_jid", http.MethodPost, base + "/labels/l1/messages", map[string]any{"chat_jid": "bad@", "message_id": "M1"}},
		{"set_quick_reply_missing_shortcut", http.MethodPut, base + "/quick-replies", map[string]any{"id": "qr1", "message": "Hi"}},
		{"set_quick_reply_negative_count", http.MethodPut, base + "/quick-replies", map[string]any{"id": "qr1", "shortcut": "/hi", "message": "Hi", "count": -1}},
		{"set_link_previews_bad_type", http.MethodPost, base + "/settings/link-previews", map[string]any{"disabled": "yes"}},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			if rec, _ := doJSON(t, srv, tc.method, tc.path, testSuperadmin, tc.body); rec.Code != http.StatusBadRequest {
				t.Fatalf("got %d, want 400 (%s)", rec.Code, rec.Body.String())
			}
		})
	}

	// Success paths and exact JSON shapes.
	rec, out := doJSON(t, srv, http.MethodPost, base+"/labels", testSuperadmin, map[string]any{
		"label_id": "l1", "name": "Priority", "color_id": 5,
	})
	if rec.Code != http.StatusOK || out["success"] != true || out["label_id"] != "l1" {
		t.Fatalf("create_label: %d %v", rec.Code, out)
	}

	rec, out = doJSON(t, srv, http.MethodPost, base+"/labels/l1/chats/"+chatJID, testSuperadmin, nil)
	if rec.Code != http.StatusOK || out["success"] != true {
		t.Fatalf("add_chat_label: %d %v", rec.Code, out)
	}

	rec, out = doJSON(t, srv, http.MethodDelete, base+"/labels/l1/chats/"+chatJID, testSuperadmin, nil)
	if rec.Code != http.StatusOK || out["success"] != true {
		t.Fatalf("remove_chat_label: %d %v", rec.Code, out)
	}

	rec, out = doJSON(t, srv, http.MethodPost, base+"/labels/l1/messages", testSuperadmin, map[string]any{
		"chat_jid": chatJID, "message_id": "M1",
	})
	if rec.Code != http.StatusOK || out["success"] != true {
		t.Fatalf("add_message_label: %d %v", rec.Code, out)
	}

	rec, out = doJSON(t, srv, http.MethodPost, base+"/labels/l1/messages/remove", testSuperadmin, map[string]any{
		"chat_jid": chatJID, "message_id": "M1",
	})
	if rec.Code != http.StatusOK || out["success"] != true {
		t.Fatalf("remove_message_label: %d %v", rec.Code, out)
	}

	rec, out = doJSON(t, srv, http.MethodDelete, base+"/labels/l1", testSuperadmin, nil)
	if rec.Code != http.StatusOK || out["success"] != true {
		t.Fatalf("delete_label: %d %v", rec.Code, out)
	}

	rec, out = doJSON(t, srv, http.MethodPut, base+"/quick-replies", testSuperadmin, map[string]any{
		"id": "qr1", "shortcut": "/hello", "message": "Hello!", "keywords": []string{"hi"}, "count": 2,
	})
	if rec.Code != http.StatusOK || out["success"] != true || out["id"] != "qr1" {
		t.Fatalf("set_quick_reply: %d %v", rec.Code, out)
	}

	rec, out = doJSON(t, srv, http.MethodDelete, base+"/quick-replies/qr1", testSuperadmin, nil)
	if rec.Code != http.StatusOK || out["success"] != true {
		t.Fatalf("delete_quick_reply: %d %v", rec.Code, out)
	}

	rec, out = doJSON(t, srv, http.MethodPost, base+"/settings/link-previews", testSuperadmin, map[string]any{
		"disabled": false,
	})
	if rec.Code != http.StatusOK || out["success"] != true || out["disabled"] != false {
		t.Fatalf("set_link_previews: %d %v", rec.Code, out)
	}

	wantCalls := []string{
		"CreateLabel|l1|Priority|5",
		"SetChatLabel|l1|" + chatJID + "|true",
		"SetChatLabel|l1|" + chatJID + "|false",
		"SetMessageLabel|l1|" + chatJID + "|M1|true",
		"SetMessageLabel|l1|" + chatJID + "|M1|false",
		"DeleteLabel|l1",
		"SetQuickReply|qr1|/hello|Hello!|2",
		"DeleteQuickReply|qr1",
		"SetLinkPreviewsDisabled|false",
	}
	if got := fc.recorded(); !slices.Equal(got, wantCalls) {
		t.Fatalf("recorded calls = %v, want %v", got, wantCalls)
	}
}
