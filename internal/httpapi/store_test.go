package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/store"
	"github.com/fiandev/wago/internal/wa"
)

func doJSONArray(t *testing.T, srv *Server, method, path, token string) (*httptest.ResponseRecorder, []map[string]any) {
	t.Helper()
	rec, _ := doJSON(t, srv, method, path, token, nil)
	var out []map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func TestOpenAPIContractStoreAndPolls(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "api", "openapi.json"))
	if err != nil {
		t.Fatalf("read api/openapi.json: %v", err)
	}
	var spec frozenSpec
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatalf("parse api/openapi.json: %v", err)
	}
	ops := map[string]bool{
		"chats": true, "chat": true, "kinds": true, "links": true,
		"messages": true, "message": true, "reactions": true, "receipts": true,
		"contacts": true, "contact": true, "events": true, "recent": true,
		"search": true, "starred": true, "poll_results": true, "vote": true,
	}
	subset := frozenSpec{OpenAPI: spec.OpenAPI, Paths: make(map[string]map[string]frozenOperation)}
	matched := 0
	for path, methods := range spec.Paths {
		for method, op := range methods {
			if ops[op.OperationID] {
				if subset.Paths[path] == nil {
					subset.Paths[path] = make(map[string]frozenOperation)
				}
				subset.Paths[path][method] = op
				matched++
			}
		}
	}
	if matched != len(ops) {
		t.Fatalf("expected %d store/polls ops in frozen spec, got %d", len(ops), matched)
	}
	srv, _ := newTestServer(t)
	if diffs := checkOpenAPIContract(subset, srv.API.OpenAPI()); len(diffs) > 0 {
		t.Fatalf("OpenAPI contract diffs for store/polls:\n%s", strings.Join(diffs, "\n"))
	}
}

func TestStoreGatesAndEndpoints(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, a := newTestServerWithDriver(t, drv)
	fc := setupConnectedSession(t, drv, srv, "st1")
	const base = "/api/v1/sessions/st1/store"
	const chat1 = "628111111111@s.whatsapp.net"
	const chat2 = "120363012345678901@g.us"

	// 1. Auth -> 401, unknown session -> 404, invalid JID -> 400
	if rec, _ := doJSON(t, srv, http.MethodGet, base+"/chats", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
	if rec, _ := doJSON(t, srv, http.MethodGet, "/api/v1/sessions/missing/store/chats", testSuperadmin, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
	if rec, _ := doJSON(t, srv, http.MethodGet, base+"/chats/bad@/messages", testSuperadmin, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid jid, got %d", rec.Code)
	}

	// 2. Unknown lookups return 200 null
	if rec, _ := doJSON(t, srv, http.MethodGet, base+"/chats/"+chat1, testSuperadmin, nil); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "null" {
		t.Fatalf("expected 200 null for unknown chat, got %d %q", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, srv, http.MethodGet, base+"/chats/"+chat1+"/messages/missing", testSuperadmin, nil); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "null" {
		t.Fatalf("expected 200 null for unknown message, got %d %q", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, srv, http.MethodGet, base+"/contacts/"+chat1, testSuperadmin, nil); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "null" {
		t.Fatalf("expected 200 null for unknown contact, got %d %q", rec.Code, rec.Body.String())
	}

	// 3. Emit inbound events through fc.onEvent to test end-to-end ingestion
	t1 := int64(1700000001000)
	t2 := int64(1700000002000)
	t3 := int64(1700000003000)
	txtLink := "visit https://example.org today"
	txtImg := "sunset photo"
	txtSticker := "hi"

	fc.onEvent(wa.Event{
		Kind: wa.EventMessage,
		Message: &model.MessageEventData{
			From: chat1, Chat: chat1, MessageID: "msg-1", Timestamp: t1 / 1000,
			Type: "text", MessageType: "text", Text: &txtLink,
		},
		StoreMsg: &model.StoreMessageInput{
			Op: model.StoreOpStore, ChatJID: chat1, MessageID: "msg-1", SenderJID: chat1,
			TimestampMs: t1, Kind: "text", Text: &txtLink, ProtoBytes: []byte{1, 2},
			Status: model.MessageStatusDelivered, PushName: "Alice",
		},
	})
	fc.onEvent(wa.Event{
		Kind: wa.EventMessage,
		Message: &model.MessageEventData{
			From: chat1, Chat: chat1, MessageID: "msg-2", Timestamp: t2 / 1000,
			Type: "media", MessageType: "image", Text: &txtImg,
		},
		StoreMsg: &model.StoreMessageInput{
			Op: model.StoreOpStore, ChatJID: chat1, MessageID: "msg-2", SenderJID: chat1,
			TimestampMs: t2, Kind: "image", Text: &txtImg, ProtoBytes: []byte{3, 4},
			Status: model.MessageStatusDelivered,
		},
	})
	fc.onEvent(wa.Event{
		Kind: wa.EventMessage,
		Message: &model.MessageEventData{
			From: chat1, Chat: chat1, MessageID: "react-1", Timestamp: t2/1000 + 1,
			Type: "reaction", MessageType: "reaction",
		},
		StoreMsg: &model.StoreMessageInput{
			Op: model.StoreOpReact, ChatJID: chat1, MessageID: "react-1", SenderJID: chat1,
			TimestampMs: t2 + 100, TargetID: "msg-1", ReactionEmoji: "❤️",
		},
	})
	// Outgoing sticker + receipt
	if err := a.DB.StoreRecordOutgoing(t.Context(), "st1", "out-stk", chat2, "sticker", &txtSticker, t3, []byte{5}, nil, nil); err != nil {
		t.Fatalf("StoreRecordOutgoing: %v", err)
	}
	fc.onEvent(wa.Event{
		Kind: wa.EventReceipt,
		Receipt: &model.StoreReceiptEvent{
			ChatJID: chat2, SenderJID: "628222222222:2@s.whatsapp.net",
			MessageIDs: []string{"out-stk"}, Status: model.MessageStatusRead, TimestampMs: t3 + 50,
		},
	})
	if err := a.DB.SetMessageStar(t.Context(), "st1", chat1, "msg-1", true); err != nil {
		t.Fatalf("SetMessageStar: %v", err)
	}

	// 4. Verify all 13 query endpoints
	rec, chats := doJSONArray(t, srv, http.MethodGet, base+"/chats", testSuperadmin)
	if rec.Code != http.StatusOK || len(chats) != 2 {
		t.Fatalf("chats: %d %v", rec.Code, chats)
	}
	if _, ok := chats[0]["last_message_at_ms"]; !ok {
		t.Fatalf("expected WireChat fields, got %v", chats[0])
	}

	rec, oneChat := doJSON(t, srv, http.MethodGet, base+"/chats/"+chat1, testSuperadmin, nil)
	if rec.Code != http.StatusOK || oneChat["jid"] != chat1 || oneChat["unread_count"] != float64(2) {
		t.Fatalf("chat: %d %v", rec.Code, oneChat)
	}

	// Cursor pagination on /messages
	rec, page1 := doJSONArray(t, srv, http.MethodGet, base+"/chats/"+chat1+"/messages?limit=1", testSuperadmin)
	if rec.Code != http.StatusOK || len(page1) != 1 || page1[0]["id"] != "msg-2" {
		t.Fatalf("messages page 1: %d %v", rec.Code, page1)
	}
	bms := int64(page1[0]["timestamp_ms"].(float64))
	bseq := int64(page1[0]["seq"].(float64))
	rec, page2 := doJSONArray(t, srv, http.MethodGet, base+"/chats/"+chat1+"/messages?limit=5&before_ms="+itoa64(bms)+"&before_seq="+itoa64(bseq), testSuperadmin)
	if rec.Code != http.StatusOK || len(page2) != 1 || page2[0]["id"] != "msg-1" {
		t.Fatalf("messages page 2: %d %v", rec.Code, page2)
	}

	rec, oneMsg := doJSON(t, srv, http.MethodGet, base+"/chats/"+chat1+"/messages/msg-1", testSuperadmin, nil)
	if rec.Code != http.StatusOK || oneMsg["id"] != "msg-1" || oneMsg["starred"] != true || oneMsg["proto"] == nil {
		t.Fatalf("message: %d %v", rec.Code, oneMsg)
	}

	rec, reacts := doJSONArray(t, srv, http.MethodGet, base+"/chats/"+chat1+"/messages/msg-1/reactions", testSuperadmin)
	if rec.Code != http.StatusOK || len(reacts) != 1 || reacts[0]["emoji"] != "❤️" {
		t.Fatalf("reactions: %d %v", rec.Code, reacts)
	}

	rec, rcpts := doJSONArray(t, srv, http.MethodGet, base+"/chats/"+chat2+"/messages/out-stk/receipts", testSuperadmin)
	if rec.Code != http.StatusOK || len(rcpts) != 1 || rcpts[0]["status"] != float64(model.MessageStatusRead) {
		t.Fatalf("receipts: %d %v", rec.Code, rcpts)
	}

	rec, kinds := doJSONArray(t, srv, http.MethodGet, base+"/chats/"+chat1+"/kinds?kinds=image,video", testSuperadmin)
	if rec.Code != http.StatusOK || len(kinds) != 1 || kinds[0]["id"] != "msg-2" {
		t.Fatalf("kinds: %d %v", rec.Code, kinds)
	}

	rec, links := doJSONArray(t, srv, http.MethodGet, base+"/chats/"+chat1+"/links", testSuperadmin)
	if rec.Code != http.StatusOK || len(links) != 1 || links[0]["id"] != "msg-1" {
		t.Fatalf("links: %d %v", rec.Code, links)
	}

	rec, recent := doJSONArray(t, srv, http.MethodGet, base+"/recent?kinds=sticker", testSuperadmin)
	if rec.Code != http.StatusOK || len(recent) != 1 || recent[0]["id"] != "out-stk" {
		t.Fatalf("recent: %d %v", rec.Code, recent)
	}

	rec, starred := doJSONArray(t, srv, http.MethodGet, base+"/starred", testSuperadmin)
	if rec.Code != http.StatusOK || len(starred) != 1 || starred[0]["id"] != "msg-1" {
		t.Fatalf("starred: %d %v", rec.Code, starred)
	}

	rec, hits := doJSONArray(t, srv, http.MethodGet, base+"/search?q=sunset&chat="+chat1, testSuperadmin)
	if rec.Code != http.StatusOK || len(hits) != 1 || hits[0]["id"] != "msg-2" {
		t.Fatalf("search: %d %v", rec.Code, hits)
	}

	rec, contacts := doJSONArray(t, srv, http.MethodGet, base+"/contacts", testSuperadmin)
	if rec.Code != http.StatusOK || len(contacts) != 1 || contacts[0]["push_name"] != "Alice" {
		t.Fatalf("contacts: %d %v", rec.Code, contacts)
	}

	rec, oneContact := doJSON(t, srv, http.MethodGet, base+"/contacts/"+chat1, testSuperadmin, nil)
	if rec.Code != http.StatusOK || oneContact["jid"] != chat1 {
		t.Fatalf("contact: %d %v", rec.Code, oneContact)
	}

	// 5. Disconnected session -> 503 on store endpoints
	if rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/st1/disconnect", testSuperadmin, nil); rec.Code != http.StatusOK {
		t.Fatalf("disconnect: %d", rec.Code)
	}
	if rec, _ := doJSON(t, srv, http.MethodGet, base+"/chats", testSuperadmin, nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 on disconnected session, got %d", rec.Code)
	}
	_ = store.DialectSQLite
}

func TestStoreEventsSSE(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, _ := newTestServerWithDriver(t, drv)
	fc := setupConnectedSession(t, drv, srv, "sse1")

	ts := httptest.NewServer(srv.Router)
	defer ts.Close()

	// Missing token -> 401
	unauthResp, err := http.Get(ts.URL + "/api/v1/sessions/sse1/store/events")
	if err != nil {
		t.Fatalf("unauth GET: %v", err)
	}
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", unauthResp.StatusCode)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/sessions/sse1/store/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+testSuperadmin)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("SSE GET: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 SSE, got %d", resp.StatusCode)
	}

	scanner := bufio.NewScanner(resp.Body)
	readEvent := func() map[string]any {
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "data: ") {
				var m map[string]any
				if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &m); err != nil {
					t.Fatalf("unmarshal sse data %q: %v", line, err)
				}
				return m
			}
		}
		t.Fatalf("SSE stream ended before event (err=%v)", scanner.Err())
		return nil
	}

	// Initial "chats" sync event
	first := readEvent()
	if first["type"] != "chats" {
		t.Fatalf("expected initial chats event, got %v", first)
	}

	// Emit realtime presence event
	avail := true
	fc.onEvent(wa.Event{
		Kind: wa.EventPresence,
		Realtime: &model.WireEvent{
			Type:       "presence",
			JID:        "628111@s.whatsapp.net",
			Available:  &avail,
			LastSeenMs: nil,
		},
	})

	var second map[string]any
	for i := 0; i < 4; i++ {
		ev := readEvent()
		if ev["type"] == "presence" {
			second = ev
			break
		}
	}
	if second == nil || second["type"] != "presence" || second["available"] != true {
		t.Fatalf("expected presence event, got %v", second)
	}
	if _, hasKey := second["last_seen_ms"]; !hasKey {
		t.Fatalf("expected explicit last_seen_ms: null key in presence event, got %v", second)
	}
}

func itoa64(v int64) string {
	return json.Number(strings.TrimSpace(func() string {
		b, _ := json.Marshal(v)
		return string(b)
	}())).String()
}
