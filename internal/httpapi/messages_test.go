package httpapi

import (
	"bytes"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/store"
)

func setupConnectedSession(t *testing.T, drv *fakeDriver, srv *Server, id string) *fakeClient {
	t.Helper()
	rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions", testSuperadmin, map[string]any{"id": id})
	if rec.Code != http.StatusOK {
		t.Fatalf("create session %s: %d %s", id, rec.Code, rec.Body.String())
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if fc := drv.getClient(id); fc != nil && fc.IsLoggedIn() {
			return fc
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("expected fakeClient for %s to connect", id)
	return nil
}

func TestMessagesAuthAndGates(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, _ := newTestServerWithDriver(t, drv)

	// 1. Missing token -> 401
	rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/m1/messages/text", "", map[string]any{
		"to":   "628111111111",
		"text": "hi",
	})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	// 2. Unknown session -> 404
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/unknown/messages/text", testSuperadmin, map[string]any{
		"to":   "628111111111",
		"text": "hi",
	})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}

	// 3. Disconnected session -> 503
	setupConnectedSession(t, drv, srv, "m-disc")
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/m-disc/disconnect", testSuperadmin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("disconnect session: %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/m-disc/messages/text", testSuperadmin, map[string]any{
		"to":   "628111111111",
		"text": "hi",
	})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Connected session + invalid JID -> 400
	setupConnectedSession(t, drv, srv, "m-conn")
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/m-conn/messages/text", testSuperadmin, map[string]any{
		"to":   "not-a-jid",
		"text": "hi",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid JID, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestMessagesSendAll10Operations(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, a := newTestServerWithDriver(t, drv)
	a.Config.AutoPresenceOnSend = true
	fc := setupConnectedSession(t, drv, srv, "msg-all")

	// 1. send_text (with mentions & auto-presence)
	rec, out := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/msg-all/messages/text", testSuperadmin, map[string]any{
		"to":       "6281234567890",
		"text":     "hello world",
		"mentions": []string{"628222222222"},
	})
	if rec.Code != http.StatusOK || out["status"] != "sent" {
		t.Fatalf("send_text: %d %v", rec.Code, out)
	}
	if len(fc.composingTo) == 0 {
		t.Fatal("expected AutoPresenceOnSend to call SendComposing")
	}

	// mention_all on DM -> 400; on group -> 200
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/msg-all/messages/text", testSuperadmin, map[string]any{
		"to":          "6281234567890",
		"text":        "ping",
		"mention_all": true,
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for mention_all on DM, got %d", rec.Code)
	}
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/msg-all/messages/text", testSuperadmin, map[string]any{
		"to":          "120363012345678901@g.us",
		"text":        "ping all",
		"mention_all": true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for mention_all on group, got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. send_location
	rec, out = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/msg-all/messages/location", testSuperadmin, map[string]any{
		"to":        "6281234567890",
		"latitude":  -6.2,
		"longitude": 106.8,
		"name":      "Jakarta",
	})
	if rec.Code != http.StatusOK || out["status"] != "sent" {
		t.Fatalf("send_location: %d %v", rec.Code, out)
	}

	// 3. send_contact
	rec, out = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/msg-all/messages/contact", testSuperadmin, map[string]any{
		"to": "6281234567890",
		"contact": map[string]any{
			"display_name": "Alice",
			"phones":       []map[string]any{{"number": "+628111111111", "phone_type": "CELL"}},
		},
	})
	if rec.Code != http.StatusOK || out["status"] != "sent" {
		t.Fatalf("send_contact: %d %v", rec.Code, out)
	}

	// 4. send_poll
	rec, out = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/msg-all/messages/poll", testSuperadmin, map[string]any{
		"to":               "6281234567890",
		"name":             "Lunch?",
		"options":          []string{"Nasi Goreng", "Mie Ayam"},
		"selectable_count": 1,
	})
	if rec.Code != http.StatusOK || out["status"] != "sent" {
		t.Fatalf("send_poll: %d %v", rec.Code, out)
	}

	// 5. edit_message
	rec, out = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/msg-all/messages/edit", testSuperadmin, map[string]any{
		"to":         "6281234567890",
		"message_id": "msg-1",
		"text":       "edited text",
	})
	if rec.Code != http.StatusOK || out["message_id"] != "msg-1" {
		t.Fatalf("edit_message: %d %v", rec.Code, out)
	}

	// 6. revoke_message
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/msg-all/messages/revoke", testSuperadmin, map[string]any{
		"to":         "6281234567890",
		"message_id": "msg-1",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke_message: %d", rec.Code)
	}

	// 7. send_reaction
	rec, out = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/msg-all/messages/react", testSuperadmin, map[string]any{
		"to":         "6281234567890",
		"message_id": "msg-1",
		"emoji":      "👍",
	})
	if rec.Code != http.StatusOK || out["status"] != "sent" {
		t.Fatalf("send_reaction: %d %v", rec.Code, out)
	}

	// 8. mark_as_read
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/msg-all/messages/read", testSuperadmin, map[string]any{
		"chat_jid":    "6281234567890",
		"message_ids": []string{"msg-1"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("mark_as_read: %d", rec.Code)
	}

	// 9. send_pin_message
	rec, out = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/msg-all/messages/pin", testSuperadmin, map[string]any{
		"chat":             "6281234567890",
		"message_id":       "msg-1",
		"duration_seconds": 86400,
	})
	if rec.Code != http.StatusOK || out["status"] != "sent" {
		t.Fatalf("send_pin_message: %d %v", rec.Code, out)
	}

	// 10. forward_message
	rec, out = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/msg-all/messages/forward", testSuperadmin, map[string]any{
		"to":   "6281234567890",
		"text": "forwarded body",
	})
	if rec.Code != http.StatusOK || out["status"] != "sent" {
		t.Fatalf("forward_message: %d %v", rec.Code, out)
	}
}

func TestMessagesScheduleAndNewChatRollback(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, a := newTestServerWithDriver(t, drv)
	fc := setupConnectedSession(t, drv, srv, "msg-sched")

	// Future send_at -> scheduled (pending), client not called
	future := time.Now().UTC().Add(1 * time.Hour).Format(time.RFC3339)
	rec, out := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/msg-sched/messages/text", testSuperadmin, map[string]any{
		"to":      "6281234567890",
		"text":    "later",
		"send_at": future,
	})
	if rec.Code != http.StatusOK || out["status"] != "pending" || out["schedule_id"] == nil {
		t.Fatalf("expected scheduled pending response, got %d %v", rec.Code, out)
	}
	if len(fc.sentTexts) != 0 {
		t.Fatalf("expected 0 immediate sends for scheduled message, got %d", len(fc.sentTexts))
	}

	// New-chat limit 1/24h + rollback on send error
	if err := a.DB.SetNewChatLimit(t.Context(), "msg-sched", &[2]int64{1, 24}); err != nil {
		t.Fatalf("SetNewChatLimit: %v", err)
	}

	fc.mu.Lock()
	fc.sendErr = errors.New("network boom")
	fc.mu.Unlock()
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/msg-sched/messages/text", testSuperadmin, map[string]any{
		"to":   "628999000111",
		"text": "first fails",
	})
	if rec.Code == http.StatusOK {
		t.Fatalf("expected error on send failure, got 200")
	}

	// Because send failed, ForgetNewChat rolled it back; clearing sendErr allows 1 new chat now.
	fc.mu.Lock()
	fc.sendErr = nil
	fc.mu.Unlock()
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/msg-sched/messages/text", testSuperadmin, map[string]any{
		"to":   "628999000222",
		"text": "second succeeds",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 after rollback, got %d: %s", rec.Code, rec.Body.String())
	}

	// Second distinct new chat should hit 429 with Retry-After.
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/msg-sched/messages/text", testSuperadmin, map[string]any{
		"to":   "628999000333",
		"text": "exceeds limit",
	})
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("expected Retry-After header on 429")
	}
}

func TestSendTextReplyContext(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, a := newTestServerWithDriver(t, drv)
	fc := setupConnectedSession(t, drv, srv, "msg-reply")

	groupJID := "120363012345678901@g.us"
	senderJID := "628111111111@s.whatsapp.net"
	body := "pesan asli"
	_, err := a.DB.StoreApplyInboundMessage(t.Context(), "msg-reply", store.MessageRecord{
		MessageID:    "IN-1",
		SessionID:    "msg-reply",
		ChatJID:      groupJID,
		SenderJID:    senderJID,
		Direction:    "in",
		MsgType:      "text",
		Body:         &body,
		MsgTimestamp: time.Now().UTC(),
	}, &model.StoreMessageInput{
		Op:          model.StoreOpStore,
		ChatJID:     groupJID,
		MessageID:   "IN-1",
		SenderJID:   senderJID,
		TimestampMs: time.Now().UTC().UnixMilli(),
		Kind:        "text",
		Text:        &body,
		ProtoBytes:  []byte{1, 2, 3},
	}, true)
	if err != nil {
		t.Fatalf("StoreApplyInboundMessage: %v", err)
	}

	rec, out := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/msg-reply/messages/text", testSuperadmin, map[string]any{
		"to":       groupJID,
		"text":     "balasan",
		"reply_to": "IN-1",
	})
	if rec.Code != http.StatusOK || out["status"] != "sent" {
		t.Fatalf("reply send_text: %d %v", rec.Code, out)
	}

	fc.mu.Lock()
	defer fc.mu.Unlock()
	if len(fc.sentTexts) != 1 {
		t.Fatalf("expected 1 sentText, got %d", len(fc.sentTexts))
	}
	got := fc.sentTexts[0].Params
	if got.ReplyTo == nil || *got.ReplyTo != "IN-1" {
		t.Fatalf("ReplyTo = %v, want IN-1", got.ReplyTo)
	}
	if got.ReplyParticipant == nil || *got.ReplyParticipant != senderJID {
		t.Fatalf("ReplyParticipant = %v, want %q", got.ReplyParticipant, senderJID)
	}
	if len(got.ReplyQuotedProto) != 3 {
		t.Fatalf("ReplyQuotedProto len = %d, want 3", len(got.ReplyQuotedProto))
	}
	if got.ReplyBody == nil || *got.ReplyBody != body {
		t.Fatalf("ReplyBody = %v, want %q", got.ReplyBody, body)
	}
}

func TestSendStickerReplyContextAndStoreHistory(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, a := newTestServerWithDriver(t, drv)
	fc := setupConnectedSession(t, drv, srv, "msg-sticker-reply")

	groupJID := "120363413932579966@g.us"
	senderJID := "254275368255616@lid"
	body := "pesan grup"
	_, err := a.DB.StoreApplyInboundMessage(t.Context(), "msg-sticker-reply", store.MessageRecord{
		MessageID:    "AC3EFABA6337912886CED40C06A3256C",
		SessionID:    "msg-sticker-reply",
		ChatJID:      groupJID,
		SenderJID:    senderJID,
		Direction:    "in",
		MsgType:      "text",
		Body:         &body,
		MsgTimestamp: time.Now().UTC(),
	}, &model.StoreMessageInput{
		Op:          model.StoreOpStore,
		ChatJID:     groupJID,
		MessageID:   "AC3EFABA6337912886CED40C06A3256C",
		SenderJID:   senderJID,
		TimestampMs: time.Now().UTC().UnixMilli(),
		Kind:        "text",
		Text:        &body,
		ProtoBytes:  []byte{4, 5, 6},
	}, true)
	if err != nil {
		t.Fatalf("StoreApplyInboundMessage: %v", err)
	}

	rec, out := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/msg-sticker-reply/messages/sticker", testSuperadmin, map[string]any{
		"to":       groupJID,
		"reply_to": "AC3EFABA6337912886CED40C06A3256C",
		"sticker": map[string]any{
			"data":     base64.StdEncoding.EncodeToString([]byte("webp-bytes")),
			"mimetype": "image/webp",
		},
	})
	if rec.Code != http.StatusOK || out["status"] != "sent" {
		t.Fatalf("reply send_sticker: %d %v", rec.Code, out)
	}

	fc.mu.Lock()
	if len(fc.sentStickers) != 1 {
		fc.mu.Unlock()
		t.Fatalf("expected 1 sentSticker, got %d", len(fc.sentStickers))
	}
	got := fc.sentStickers[0]
	fc.mu.Unlock()

	if got.Reply == nil {
		t.Fatal("expected hydrated Reply on SendMediaPayload")
	}
	if got.Reply.StanzaID != "AC3EFABA6337912886CED40C06A3256C" {
		t.Fatalf("Reply.StanzaID = %q", got.Reply.StanzaID)
	}
	if got.Reply.Participant == nil || *got.Reply.Participant != senderJID {
		t.Fatalf("Reply.Participant = %v, want %q", got.Reply.Participant, senderJID)
	}
	if len(got.Reply.QuotedProto) != 3 {
		t.Fatalf("Reply.QuotedProto len = %d, want 3", len(got.Reply.QuotedProto))
	}

	rec, hist := doJSON(t, srv, http.MethodGet, "/api/v1/sessions/msg-sticker-reply/messages/chat/"+groupJID, testSuperadmin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get chat messages: %d %v", rec.Code, hist)
	}
	msgs, _ := hist["messages"].([]any)
	var foundOut map[string]any
	for _, item := range msgs {
		m, _ := item.(map[string]any)
		if m["direction"] == "out" && m["msg_type"] == "sticker" {
			foundOut = m
			break
		}
	}
	if foundOut == nil {
		t.Fatalf("expected outgoing sticker row in chat history, got %v", msgs)
	}
	if foundOut["quoted_message_id"] != "AC3EFABA6337912886CED40C06A3256C" {
		t.Fatalf("quoted_message_id = %v", foundOut["quoted_message_id"])
	}
	if foundOut["quoted_sender_jid"] != senderJID {
		t.Fatalf("quoted_sender_jid = %v, want %q", foundOut["quoted_sender_jid"], senderJID)
	}
}

func TestSendTextReplyPM_LIDLookupAndMissingWarning(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, a := newTestServerWithDriver(t, drv)
	var logBuf bytes.Buffer
	a.Logger = slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn}))
	fc := setupConnectedSession(t, drv, srv, "msg-pm-lid")

	lidJID := "254275368255616@lid"
	pnJID := "628123456789@s.whatsapp.net"
	body := "halo dari lid"
	_, err := a.DB.StoreApplyInboundMessage(t.Context(), "msg-pm-lid", store.MessageRecord{
		MessageID:    "PM-LID-1",
		SessionID:    "msg-pm-lid",
		ChatJID:      lidJID,
		SenderJID:    lidJID,
		Direction:    "in",
		MsgType:      "text",
		Body:         &body,
		MsgTimestamp: time.Now().UTC(),
	}, &model.StoreMessageInput{
		Op:          model.StoreOpStore,
		ChatJID:     lidJID,
		MessageID:   "PM-LID-1",
		SenderJID:   lidJID,
		TimestampMs: time.Now().UTC().UnixMilli(),
		Kind:        "text",
		Text:        &body,
		ProtoBytes:  []byte{7, 8, 9},
	}, true)
	if err != nil {
		t.Fatalf("StoreApplyInboundMessage: %v", err)
	}

	// Send reply targeting the PN JID even though the original message was stored under @lid.
	rec, out := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/msg-pm-lid/messages/text", testSuperadmin, map[string]any{
		"to":       pnJID,
		"text":     "balas ke pn",
		"reply_to": "PM-LID-1",
	})
	if rec.Code != http.StatusOK || out["status"] != "sent" {
		t.Fatalf("reply pm send_text: %d %v", rec.Code, out)
	}

	fc.mu.Lock()
	if len(fc.sentTexts) != 1 {
		fc.mu.Unlock()
		t.Fatalf("expected 1 sentText, got %d", len(fc.sentTexts))
	}
	got := fc.sentTexts[0].Params
	fc.mu.Unlock()
	if got.ReplyParticipant == nil || *got.ReplyParticipant != lidJID {
		t.Fatalf("ReplyParticipant = %v, want %q", got.ReplyParticipant, lidJID)
	}
	if len(got.ReplyQuotedProto) != 3 {
		t.Fatalf("ReplyQuotedProto len = %d, want 3", len(got.ReplyQuotedProto))
	}

	// Missing reply_to must log a warning instead of failing silently.
	rec, out = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/msg-pm-lid/messages/text", testSuperadmin, map[string]any{
		"to":       pnJID,
		"text":     "missing quote",
		"reply_to": "DOES-NOT-EXIST",
	})
	if rec.Code != http.StatusOK || out["status"] != "sent" {
		t.Fatalf("missing reply send_text: %d %v", rec.Code, out)
	}
	if !strings.Contains(logBuf.String(), "reply_to message not found in store") {
		t.Fatalf("expected warning log for missing reply_to, got %q", logBuf.String())
	}
}

func TestRevokeMessageChatJIDAlias(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, _ := newTestServerWithDriver(t, drv)
	_ = setupConnectedSession(t, drv, srv, "msg-revoke")

	// chat_jid accepted as alias for to
	rec, out := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/msg-revoke/messages/revoke", testSuperadmin, map[string]any{
		"chat_jid":   "120363407598259140@g.us",
		"message_id": "3EB0C047D82E6D9CDA111C",
	})
	if rec.Code != http.StatusOK || out["success"] != true {
		t.Fatalf("revoke with chat_jid: %d %v", rec.Code, out)
	}

	// missing both to and chat_jid returns 400
	rec, out = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/msg-revoke/messages/revoke", testSuperadmin, map[string]any{
		"message_id": "3EB0C047D82E6D9CDA111C",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("revoke missing target: got %d, want 400 (%v)", rec.Code, out)
	}
}
