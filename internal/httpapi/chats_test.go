package httpapi

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/fiandev/wago/internal/store"
)

func TestChatsEndpoints(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, appInst := newTestServerWithDriver(t, drv)
	fc := setupConnectedSession(t, drv, srv, "ch1")
	const base = "/api/v1/sessions/ch1"
	const chatJID = "628123456789@s.whatsapp.net"

	bodyText := "hello world"
	if err := appInst.DB.InsertMessage(context.Background(), store.MessageRecord{
		MessageID:    "m1",
		SessionID:    "ch1",
		ChatJID:      chatJID,
		SenderJID:    chatJID,
		Direction:    "in",
		MsgType:      "text",
		Body:         &bodyText,
		MsgTimestamp: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("seed message m1: %v", err)
	}
	bodyText2 := "second msg"
	if err := appInst.DB.InsertMessage(context.Background(), store.MessageRecord{
		MessageID:    "m2",
		SessionID:    "ch1",
		ChatJID:      chatJID,
		SenderJID:    chatJID,
		Direction:    "in",
		MsgType:      "text",
		Body:         &bodyText2,
		MsgTimestamp: time.Now().UTC().Add(time.Second),
	}); err != nil {
		t.Fatalf("seed message m2: %v", err)
	}

	// 401 / 404 / 400 checks across endpoints.
	if rec, _ := doJSON(t, srv, http.MethodGet, base+"/chats", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("list_chats no token: %d", rec.Code)
	}
	if rec, _ := doJSON(t, srv, http.MethodGet, "/api/v1/sessions/missing/chats", testSuperadmin, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("list_chats unknown session: %d", rec.Code)
	}
	if rec, _ := doJSON(t, srv, http.MethodPost, base+"/chats/bad@/pin", testSuperadmin, map[string]any{"pinned": true}); rec.Code != http.StatusBadRequest {
		t.Fatalf("pin bad jid: %d", rec.Code)
	}

	// list_chats
	rec, out := doJSON(t, srv, http.MethodGet, base+"/chats", testSuperadmin, nil)
	if rec.Code != http.StatusOK || out["count"] != float64(1) {
		t.Fatalf("list_chats: %d %v", rec.Code, out)
	}

	// pin_chat
	if rec, out := doJSON(t, srv, http.MethodPost, base+"/chats/"+chatJID+"/pin", testSuperadmin, map[string]any{"pinned": true}); rec.Code != http.StatusOK || out["success"] != true {
		t.Fatalf("pin_chat: %d %v", rec.Code, out)
	}

	// mute_chat
	if rec, _ := doJSON(t, srv, http.MethodPost, base+"/chats/"+chatJID+"/mute", testSuperadmin, map[string]any{"muted": true, "until": 1800000000}); rec.Code != http.StatusOK {
		t.Fatalf("mute_chat: %d", rec.Code)
	}

	// mark_chat_read (unread -> -1)
	if rec, _ := doJSON(t, srv, http.MethodPost, base+"/chats/"+chatJID+"/read", testSuperadmin, map[string]any{"read": false}); rec.Code != http.StatusOK {
		t.Fatalf("mark_chat_read: %d", rec.Code)
	}

	// set_disappearing
	if rec, _ := doJSON(t, srv, http.MethodPut, base+"/chats/"+chatJID+"/disappearing", testSuperadmin, map[string]any{"seconds": 86400}); rec.Code != http.StatusOK {
		t.Fatalf("set_disappearing: %d", rec.Code)
	}

	// Verify metadata reflected in list_chats
	_, out = doJSON(t, srv, http.MethodGet, base+"/chats", testSuperadmin, nil)
	chats := out["chats"].([]any)
	c0 := chats[0].(map[string]any)
	if c0["pinned"] != true || c0["unread_count"] != float64(-1) || c0["muted_until"] != float64(1800000000) || c0["ephemeral_expiration"] != float64(86400) {
		t.Fatalf("unexpected chat summary: %v", c0)
	}

	// archive_chat moves chat to archived=true and unpins it
	if rec, _ := doJSON(t, srv, http.MethodPost, base+"/chats/"+chatJID+"/archive", testSuperadmin, map[string]any{"archived": true}); rec.Code != http.StatusOK {
		t.Fatalf("archive_chat: %d", rec.Code)
	}
	_, out = doJSON(t, srv, http.MethodGet, base+"/chats", testSuperadmin, nil)
	if out["count"] != float64(0) {
		t.Fatalf("expected 0 unarchived chats, got %v", out)
	}
	_, out = doJSON(t, srv, http.MethodGet, base+"/chats?archived=true", testSuperadmin, nil)
	if out["count"] != float64(1) {
		t.Fatalf("expected 1 archived chat, got %v", out)
	}

	// star_message & list_starred
	if rec, _ := doJSON(t, srv, http.MethodPost, base+"/messages/star", testSuperadmin, map[string]any{
		"chat": chatJID, "message_id": "m1", "starred": true,
	}); rec.Code != http.StatusOK {
		t.Fatalf("star_message: %d", rec.Code)
	}
	rec, out = doJSON(t, srv, http.MethodGet, base+"/messages/starred", testSuperadmin, nil)
	if rec.Code != http.StatusOK || out["count"] != float64(1) {
		t.Fatalf("list_starred: %d %v", rec.Code, out)
	}

	// clear_chat with keep_starred default (true) keeps m1 and deletes m2
	if rec, _ := doJSON(t, srv, http.MethodPost, base+"/chats/"+chatJID+"/clear", testSuperadmin, map[string]any{}); rec.Code != http.StatusOK {
		t.Fatalf("clear_chat: %d", rec.Code)
	}
	_, out = doJSON(t, srv, http.MethodGet, base+"/messages/starred", testSuperadmin, nil)
	if out["count"] != float64(1) {
		t.Fatalf("expected starred message kept after clear_chat, got %v", out)
	}

	// delete_for_me removes m1
	if rec, _ := doJSON(t, srv, http.MethodPost, base+"/messages/delete-for-me", testSuperadmin, map[string]any{
		"chat": chatJID, "message_id": "m1",
	}); rec.Code != http.StatusOK {
		t.Fatalf("delete_for_me: %d", rec.Code)
	}
	_, out = doJSON(t, srv, http.MethodGet, base+"/messages/starred", testSuperadmin, nil)
	if out["count"] != float64(0) {
		t.Fatalf("expected 0 starred after delete_for_me, got %v", out)
	}

	// delete_chat
	if rec, _ := doJSON(t, srv, http.MethodDelete, base+"/chats/"+chatJID, testSuperadmin, nil); rec.Code != http.StatusOK {
		t.Fatalf("delete_chat: %d", rec.Code)
	}
	_, out = doJSON(t, srv, http.MethodGet, base+"/chats?archived=true", testSuperadmin, nil)
	if out["count"] != float64(0) {
		t.Fatalf("expected 0 chats after delete_chat, got %v", out)
	}

	// Disconnected session -> 503
	if rec, _ := doJSON(t, srv, http.MethodPost, base+"/disconnect", testSuperadmin, nil); rec.Code != http.StatusOK {
		t.Fatalf("disconnect ch1: %d", rec.Code)
	}
	if rec, _ := doJSON(t, srv, http.MethodGet, base+"/chats", testSuperadmin, nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("disconnected list_chats: got %d, want 503", rec.Code)
	}
	_ = fc
	_ = appInst
}

func TestChatStateEndpoints(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, appInst := newTestServerWithDriver(t, drv)
	fc := setupConnectedSession(t, drv, srv, "cs1")
	const base = "/api/v1/sessions/cs1/chatstate"

	if rec, _ := doJSON(t, srv, http.MethodPost, base+"/typing", "", map[string]any{"to": "628123456789"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", rec.Code)
	}
	if rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/missing/chatstate/typing", testSuperadmin, map[string]any{"to": "628123456789"}); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown session: %d", rec.Code)
	}
	if rec, _ := doJSON(t, srv, http.MethodPost, base+"/send", testSuperadmin, map[string]any{"to": "628123456789", "state": "invalid"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid state: %d", rec.Code)
	}

	for _, st := range []string{"composing", "recording", "paused"} {
		rec, out := doJSON(t, srv, http.MethodPost, base+"/send", testSuperadmin, map[string]any{
			"to": "628123456789@s.whatsapp.net", "state": st,
		})
		if rec.Code != http.StatusOK || out["success"] != true {
			t.Fatalf("send_chatstate %s: %d %v", st, rec.Code, out)
		}
	}
	rec, out := doJSON(t, srv, http.MethodPost, base+"/typing", testSuperadmin, map[string]any{
		"to": "628123456789@s.whatsapp.net",
	})
	if rec.Code != http.StatusOK || out["success"] != true {
		t.Fatalf("send_typing: %d %v", rec.Code, out)
	}

	fc.mu.RLock()
	got := append([]string{}, fc.chatStates...)
	fc.mu.RUnlock()
	if len(got) != 4 {
		t.Fatalf("expected 4 chatstates recorded, got %v", got)
	}

	if rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/cs1/disconnect", testSuperadmin, nil); rec.Code != http.StatusOK {
		t.Fatalf("disconnect cs1: %d", rec.Code)
	}
	if rec, _ := doJSON(t, srv, http.MethodPost, base+"/typing", testSuperadmin, map[string]any{"to": "628123456789"}); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("disconnected send_typing: got %d, want 503", rec.Code)
	}
	_ = appInst
}
