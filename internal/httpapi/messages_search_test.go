package httpapi

import (
	"net/http"
	"testing"
)

func TestMessageSearchAndList(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, a := newTestServerWithDriver(t, drv)
	a.Config.MessageHistoryEnabled = true
	setupConnectedSession(t, drv, srv, "srch1")

	// Send two messages so they are ingested into message history + FTS5.
	rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/srch1/messages/text", testSuperadmin, map[string]any{
		"to":   "6281234567890",
		"text": "lunch tomorrow at noon",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("send_text 1: %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/srch1/messages/text", testSuperadmin, map[string]any{
		"to":   "6289876543210",
		"text": "dinner tonight",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("send_text 2: %d %s", rec.Code, rec.Body.String())
	}

	// 1. search_all_messages
	rec, out := doJSON(t, srv, http.MethodGet, "/api/v1/messages/search?q=lunch", testSuperadmin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("search_all_messages: %d %s", rec.Code, rec.Body.String())
	}
	if int(out["count"].(float64)) != 1 {
		t.Fatalf("expected 1 hit for lunch, got %v", out)
	}

	// 2. search_session_messages
	rec, out = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/srch1/messages/search?q=dinner", testSuperadmin, nil)
	if rec.Code != http.StatusOK || int(out["count"].(float64)) != 1 {
		t.Fatalf("search_session_messages: %d %v", rec.Code, out)
	}

	// 3. list_session_messages with cursor pagination
	rec, out = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/srch1/messages?limit=1", testSuperadmin, nil)
	if rec.Code != http.StatusOK || int(out["count"].(float64)) != 1 {
		t.Fatalf("list_session_messages page 1: %d %v", rec.Code, out)
	}
	if out["next_cursor"] == nil {
		t.Fatalf("expected next_cursor on full page 1: %v", out)
	}

	// 4. list_chat_messages
	rec, out = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/srch1/messages/chat/6281234567890@s.whatsapp.net", testSuperadmin, nil)
	if rec.Code != http.StatusOK || int(out["count"].(float64)) != 1 {
		t.Fatalf("list_chat_messages: %d %v", rec.Code, out)
	}

	// 404 on unknown session
	rec, _ = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/missing/messages", testSuperadmin, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}
