package httpapi

import (
	"net/http"
	"testing"
	"time"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/store"
	"github.com/fiandev/wago/internal/wa"
)

func TestPollsGatesValidationAndLifecycle(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, a := newTestServerWithDriver(t, drv)
	fc := setupConnectedSession(t, drv, srv, "pl1")
	const chatJID = "120363012345678901@g.us"
	const base = "/api/v1/sessions/pl1/polls/" + chatJID

	// 1. 401 / 404 / 400 gates
	if rec, _ := doJSON(t, srv, http.MethodGet, base+"/poll-1", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
	if rec, _ := doJSON(t, srv, http.MethodGet, "/api/v1/sessions/missing/polls/"+chatJID+"/poll-1", testSuperadmin, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 unknown session, got %d", rec.Code)
	}
	if rec, _ := doJSON(t, srv, http.MethodGet, base+"/missing-poll", testSuperadmin, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 unknown poll message, got %d", rec.Code)
	}
	if rec, _ := doJSON(t, srv, http.MethodGet, "/api/v1/sessions/pl1/polls/bad@/poll-1", testSuperadmin, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 invalid jid, got %d", rec.Code)
	}

	// Non-poll message -> 400
	txt := "not a poll"
	if err := a.DB.StoreRecordOutgoing(t.Context(), "pl1", "text-1", chatJID, "text", &txt, time.Now().UnixMilli(), nil, nil, nil); err != nil {
		t.Fatalf("seed text: %v", err)
	}
	if rec, _ := doJSON(t, srv, http.MethodGet, base+"/text-1", testSuperadmin, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-poll message, got %d", rec.Code)
	}

	// Poll without secret -> 400
	if err := a.DB.StoreRecordOutgoing(t.Context(), "pl1", "poll-nosec", chatJID, "poll", &txt, time.Now().UnixMilli(), nil, nil, nil); err != nil {
		t.Fatalf("seed poll-nosec: %v", err)
	}
	_ = a.DB.StoreSavePoll(t.Context(), "pl1", chatJID, "poll-nosec", &model.PollCreationData{
		Question: "No secret?", Options: []string{"A", "B"}, SelectableCount: 1,
	}, "628111111111@s.whatsapp.net", true)
	if rec, _ := doJSON(t, srv, http.MethodGet, base+"/poll-nosec", testSuperadmin, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for poll without secret, got %d", rec.Code)
	}

	// 2. Inbound poll with secret + incoming vote from peer
	secret := make([]byte, 32)
	for i := range secret {
		secret[i] = byte(i + 1)
	}
	q := "Favorite language?"
	fc.onEvent(wa.Event{
		Kind: wa.EventMessage,
		Message: &model.MessageEventData{
			From: "628999999999@s.whatsapp.net", Chat: chatJID, MessageID: "poll-1",
			Timestamp: time.Now().Unix(), Type: "poll", MessageType: "poll", Text: &q,
		},
		StoreMsg: &model.StoreMessageInput{
			Op:          model.StoreOpStore,
			ChatJID:     chatJID,
			MessageID:   "poll-1",
			SenderJID:   "628999999999@s.whatsapp.net",
			FromMe:      false,
			TimestampMs: time.Now().UnixMilli(),
			Kind:        "poll",
			Text:        &q,
			Status:      model.MessageStatusDelivered,
			PollCreation: &model.PollCreationData{
				Question:        q,
				Options:         []string{"Go", "Rust", "Zig"},
				SelectableCount: 1,
				Secret:          secret,
			},
		},
	})

	// Peer vote arrives decrypted
	fc.onEvent(wa.Event{
		Kind: wa.EventMessage,
		Message: &model.MessageEventData{
			From: "628222222222@s.whatsapp.net", Chat: chatJID, MessageID: "vote-in-1",
			Timestamp: time.Now().Unix(), Type: "unknown", MessageType: "unknown",
		},
		StoreMsg: &model.StoreMessageInput{
			Op:          model.StoreOpStore,
			ChatJID:     chatJID,
			MessageID:   "vote-in-1",
			SenderJID:   "628222222222@s.whatsapp.net",
			FromMe:      false,
			TimestampMs: time.Now().UnixMilli(),
			Kind:        "unknown",
			Status:      model.MessageStatusDelivered,
			PollVote: &model.StorePollVoteData{
				PollMsgID:      "poll-1",
				VoterJID:       "628222222222@s.whatsapp.net",
				SelectedHashes: [][]byte{wa.HashPollOption("Rust")},
				SenderTsMs:     time.Now().UnixMilli(),
			},
		},
	})

	// 3. Vote validation errors
	if rec, _ := doJSON(t, srv, http.MethodPost, base+"/poll-1/vote", testSuperadmin, map[string]any{
		"options": []string{"Python"},
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unknown option, got %d", rec.Code)
	}
	if rec, _ := doJSON(t, srv, http.MethodPost, base+"/poll-1/vote", testSuperadmin, map[string]any{
		"options": []string{"Go", "Rust"},
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for too many options, got %d", rec.Code)
	}

	// 4. Cast valid vote
	rec, voteOut := doJSON(t, srv, http.MethodPost, base+"/poll-1/vote", testSuperadmin, map[string]any{
		"options": []string{"Go"},
	})
	if rec.Code != http.StatusOK || voteOut["message_id"] == "" {
		t.Fatalf("vote: %d %v", rec.Code, voteOut)
	}

	// Verify fake recorded call
	foundCall := false
	for _, c := range fc.recorded() {
		if c == "SendPollVote|"+chatJID+"|poll-1|Go" {
			foundCall = true
		}
	}
	if !foundCall {
		t.Fatalf("expected SendPollVote recorded, got %v", fc.recorded())
	}

	// 5. Poll results show both voters and my_votes
	rec, resOut := doJSON(t, srv, http.MethodGet, base+"/poll-1", testSuperadmin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("poll_results: %d %v", rec.Code, resOut)
	}
	if resOut["question"] != q || resOut["selectable_count"] != float64(1) {
		t.Fatalf("unexpected poll header: %v", resOut)
	}
	myVotes := resOut["my_votes"].([]any)
	if len(myVotes) != 1 || myVotes[0] != "Go" {
		t.Fatalf("expected my_votes=[Go], got %v", myVotes)
	}

	// 6. Withdraw vote with empty options
	rec, _ = doJSON(t, srv, http.MethodPost, base+"/poll-1/vote", testSuperadmin, map[string]any{
		"options": []string{},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("withdraw vote: %d", rec.Code)
	}
	rec, resOut = doJSON(t, srv, http.MethodGet, base+"/poll-1", testSuperadmin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("poll_results after withdraw: %d", rec.Code)
	}
	if len(resOut["my_votes"].([]any)) != 0 {
		t.Fatalf("expected empty my_votes after withdraw, got %v", resOut["my_votes"])
	}

	// 7. SendPoll via /messages/poll + HasPollSecret -> poll_results works
	rec, sentPoll := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/pl1/messages/poll", testSuperadmin, map[string]any{
		"to":               chatJID,
		"name":             "Dinner?",
		"options":          []string{"Pizza", "Sushi"},
		"selectable_count": 1,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("send_poll: %d %v", rec.Code, sentPoll)
	}
	sentID := sentPoll["message_id"].(string)
	fc.setPollSecret(sentID, secret)
	rec, sentRes := doJSON(t, srv, http.MethodGet, base+"/"+sentID, testSuperadmin, nil)
	if rec.Code != http.StatusOK || sentRes["question"] != "Dinner?" {
		t.Fatalf("poll_results for sent poll: %d %v", rec.Code, sentRes)
	}

	// 8. Disconnected session -> 503
	if rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/pl1/disconnect", testSuperadmin, nil); rec.Code != http.StatusOK {
		t.Fatalf("disconnect: %d", rec.Code)
	}
	if rec, _ := doJSON(t, srv, http.MethodGet, base+"/poll-1", testSuperadmin, nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 on disconnected session, got %d", rec.Code)
	}
	_ = store.DialectSQLite
}
