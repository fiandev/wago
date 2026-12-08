package store

import (
	"testing"
	"time"

	"github.com/fiandev/wago/internal/model"
)

func TestChatStoreCRUDAndQueries(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()

	if _, err := db.CreateSession(ctx, "s1", nil, "/tmp/s1"); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	const chat1 = "628111111111@s.whatsapp.net"
	const chat2 = "120363012345678901@g.us"
	txt1 := "check https://example.com for lunch"
	txt2 := "sticker caption"
	ts1 := int64(1700000001000)
	ts2 := int64(1700000002000)

	// 1. Inbound text message with push name & business name
	ch, err := db.StoreApplyInboundMessage(ctx, "s1", MessageRecord{
		MessageID:    "m1",
		SessionID:    "s1",
		ChatJID:      chat1,
		SenderJID:    chat1,
		Direction:    "in",
		MsgTimestamp: time.UnixMilli(ts1).UTC(),
	}, &model.StoreMessageInput{
		Op:           model.StoreOpStore,
		ChatJID:      chat1,
		MessageID:    "m1",
		SenderJID:    chat1,
		FromMe:       false,
		TimestampMs:  ts1,
		Kind:         "text",
		Text:         &txt1,
		ProtoBytes:   []byte{1, 2, 3},
		Status:       model.MessageStatusDelivered,
		PushName:     "Alice",
		BusinessName: "Alice Shop",
	}, true)
	if err != nil {
		t.Fatalf("StoreApplyInboundMessage m1: %v", err)
	}
	if !ch.Chats || !ch.Contacts || len(ch.MessageChats) != 1 {
		t.Fatalf("unexpected change set: %+v", ch)
	}

	// 2. Reaction on m1
	if _, err := db.StoreApplyInboundMessage(ctx, "s1", MessageRecord{}, &model.StoreMessageInput{
		Op:            model.StoreOpReact,
		ChatJID:       chat1,
		MessageID:     "m-react",
		SenderJID:     chat1,
		TimestampMs:   ts1 + 500,
		TargetID:      "m1",
		ReactionEmoji: "👍",
	}, false); err != nil {
		t.Fatalf("StoreApplyInboundMessage react: %v", err)
	}
	reacts, err := db.StoreListReactions(ctx, "s1", []string{chat1}, "m1")
	if err != nil || len(reacts) != 1 || reacts[0].Emoji != "👍" {
		t.Fatalf("StoreListReactions = %+v, err=%v", reacts, err)
	}

	// Empty emoji clears reaction
	if _, err := db.StoreApplyInboundMessage(ctx, "s1", MessageRecord{}, &model.StoreMessageInput{
		Op:            model.StoreOpReact,
		ChatJID:       chat1,
		MessageID:     "m-react-2",
		SenderJID:     chat1,
		TimestampMs:   ts1 + 600,
		TargetID:      "m1",
		ReactionEmoji: "",
	}, false); err != nil {
		t.Fatalf("StoreApplyInboundMessage clear react: %v", err)
	}
	reacts, err = db.StoreListReactions(ctx, "s1", []string{chat1}, "m1")
	if err != nil || len(reacts) != 0 {
		t.Fatalf("expected 0 reactions after clear, got %+v, err=%v", reacts, err)
	}

	// 3. Outgoing message + receipt
	if err := db.StoreRecordOutgoing(ctx, "s1", "out-1", chat2, "sticker", &txt2, ts2, []byte{9}, nil, nil); err != nil {
		t.Fatalf("StoreRecordOutgoing: %v", err)
	}
	if _, err := db.StoreApplyReceipt(ctx, "s1", &model.StoreReceiptEvent{
		ChatJID:     chat2,
		SenderJID:   "628222222222:1@s.whatsapp.net",
		MessageIDs:  []string{"out-1"},
		Status:      model.MessageStatusRead,
		TimestampMs: ts2 + 100,
	}); err != nil {
		t.Fatalf("StoreApplyReceipt: %v", err)
	}
	receipts, err := db.StoreListReceipts(ctx, "s1", []string{chat2}, "out-1")
	if err != nil || len(receipts) != 1 || receipts[0].UserJID != "628222222222@s.whatsapp.net" || receipts[0].Status != int32(model.MessageStatusRead) {
		t.Fatalf("StoreListReceipts = %+v, err=%v", receipts, err)
	}

	// 4. Chats, Chat, Links, Kinds, Recent, Starred, Search, Contacts
	chats, err := db.StoreListChats(ctx, "s1", true, 100)
	if err != nil || len(chats) != 2 || chats[0].JID != chat2 {
		t.Fatalf("StoreListChats = %+v, err=%v", chats, err)
	}
	c1, err := db.StoreGetChat(ctx, "s1", []string{chat1})
	if err != nil || c1 == nil || c1.UnreadCount != 1 {
		t.Fatalf("StoreGetChat = %+v, err=%v", c1, err)
	}
	links, err := db.StoreMessagesWithLinks(ctx, "s1", []string{chat1}, 10)
	if err != nil || len(links) != 1 || links[0].ID != "m1" {
		t.Fatalf("StoreMessagesWithLinks = %+v, err=%v", links, err)
	}
	recent, err := db.StoreRecentOfKinds(ctx, "s1", []string{"sticker"}, 10)
	if err != nil || len(recent) != 1 || recent[0].ID != "out-1" {
		t.Fatalf("StoreRecentOfKinds = %+v, err=%v", recent, err)
	}
	if err := db.SetMessageStar(ctx, "s1", chat1, "m1", true); err != nil {
		t.Fatalf("SetMessageStar: %v", err)
	}
	starred, err := db.StoreStarred(ctx, "s1", 10)
	if err != nil || len(starred) != 1 || !starred[0].Starred {
		t.Fatalf("StoreStarred = %+v, err=%v", starred, err)
	}
	hits, err := db.StoreSearchMessages(ctx, "s1", "lun", nil, 10)
	if err != nil || len(hits) != 1 || hits[0].ID != "m1" {
		t.Fatalf("StoreSearchMessages prefix = %+v, err=%v", hits, err)
	}
	contacts, err := db.StoreListContacts(ctx, "s1")
	if err != nil || len(contacts) != 1 || *contacts[0].PushName != "Alice" {
		t.Fatalf("StoreListContacts = %+v, err=%v", contacts, err)
	}

	// 5. Edit & Revoke update FTS + chat preview
	editedTxt := "edited body without link"
	if _, err := db.StoreApplyInboundMessage(ctx, "s1", MessageRecord{}, &model.StoreMessageInput{
		Op:          model.StoreOpEdit,
		ChatJID:     chat1,
		TargetID:    "m1",
		SenderJID:   chat1,
		TimestampMs: ts1 + 1000,
		Kind:        "text",
		Text:        &editedTxt,
		ProtoBytes:  []byte{4, 5},
	}, false); err != nil {
		t.Fatalf("StoreApplyInboundMessage edit: %v", err)
	}
	hits, err = db.StoreSearchMessages(ctx, "s1", "edited", []string{chat1}, 10)
	if err != nil || len(hits) != 1 || hits[0].EditedAtMs == nil {
		t.Fatalf("StoreSearchMessages after edit = %+v, err=%v", hits, err)
	}

	if _, err := db.StoreApplyInboundMessage(ctx, "s1", MessageRecord{}, &model.StoreMessageInput{
		Op:          model.StoreOpRevoke,
		ChatJID:     chat1,
		TargetID:    "m1",
		SenderJID:   chat1,
		TimestampMs: ts1 + 2000,
	}, false); err != nil {
		t.Fatalf("StoreApplyInboundMessage revoke: %v", err)
	}
	m1, _, err := db.StoreGetMessage(ctx, "s1", []string{chat1}, "m1")
	if err != nil || m1 == nil || !m1.Revoked || m1.Text != nil || m1.Proto != nil {
		t.Fatalf("expected revoked m1 tombstone, got %+v, err=%v", m1, err)
	}
	hits, err = db.StoreSearchMessages(ctx, "s1", "edited", nil, 10)
	if err != nil || len(hits) != 0 {
		t.Fatalf("expected 0 hits after revoke, got %+v, err=%v", hits, err)
	}
}
