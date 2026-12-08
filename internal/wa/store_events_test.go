package wa

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/proto/waSyncAction"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"go.mau.fi/whatsmeow/util/gcmutil"
	"go.mau.fi/whatsmeow/util/hkdfutil"
	"google.golang.org/protobuf/proto"

	"github.com/fiandev/wago/internal/model"
)

func TestStoreMessageClassificationAndOps(t *testing.T) {
	chat := types.JID{User: "628111111111", Server: types.DefaultUserServer}
	now := time.Now().UTC()

	// 1. Plain text
	in := normalizeStoreMessage(context.Background(), nil, &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: chat, Sender: chat},
			ID:            "m-text",
			PushName:      "Alice",
			Timestamp:     now,
		},
		Message: &waE2E.Message{Conversation: proto.String("hello")},
	})
	if in.Op != model.StoreOpStore || in.Kind != "text" || in.Text == nil || *in.Text != "hello" {
		t.Fatalf("plain text mismatch: %+v", in)
	}
	if len(in.ProtoBytes) == 0 {
		t.Fatal("expected proto bytes")
	}

	// 2. PTT vs Audio
	ptt := normalizeStoreMessage(context.Background(), nil, &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: chat, Sender: chat},
			ID:            "m-ptt",
			Timestamp:     now,
		},
		Message: &waE2E.Message{AudioMessage: &waE2E.AudioMessage{PTT: proto.Bool(true)}},
	})
	if ptt.Kind != "ptt" {
		t.Fatalf("expected ptt, got %q", ptt.Kind)
	}
	audio := normalizeStoreMessage(context.Background(), nil, &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: chat, Sender: chat},
			ID:            "m-audio",
			Timestamp:     now,
		},
		Message: &waE2E.Message{AudioMessage: &waE2E.AudioMessage{PTT: proto.Bool(false)}},
	})
	if audio.Kind != "audio" {
		t.Fatalf("expected audio, got %q", audio.Kind)
	}

	// 3. Reaction
	react := normalizeStoreMessage(context.Background(), nil, &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: chat, Sender: chat},
			ID:            "m-react",
			Timestamp:     now,
		},
		Message: &waE2E.Message{
			ReactionMessage: &waE2E.ReactionMessage{
				Key:  &waCommon.MessageKey{ID: proto.String("m-text")},
				Text: proto.String("🔥"),
			},
		},
	})
	if react.Op != model.StoreOpReact || react.TargetID != "m-text" || react.ReactionEmoji != "🔥" {
		t.Fatalf("reaction mismatch: %+v", react)
	}

	// 4. Edit (ProtocolMessage MESSAGE_EDIT)
	edit := normalizeStoreMessage(context.Background(), nil, &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: chat, Sender: chat},
			ID:            "m-edit-wrap",
			Timestamp:     now,
		},
		Message: &waE2E.Message{
			ProtocolMessage: &waE2E.ProtocolMessage{
				Key:  &waCommon.MessageKey{ID: proto.String("m-text")},
				Type: waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(),
				EditedMessage: &waE2E.Message{
					ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("edited")},
				},
			},
		},
	})
	if edit.Op != model.StoreOpEdit || edit.TargetID != "m-text" || edit.Text == nil || *edit.Text != "edited" {
		t.Fatalf("edit mismatch: %+v", edit)
	}

	// 5. Revoke
	rev := normalizeStoreMessage(context.Background(), nil, &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: chat, Sender: chat},
			ID:            "m-rev-wrap",
			Timestamp:     now,
		},
		Message: &waE2E.Message{
			ProtocolMessage: &waE2E.ProtocolMessage{
				Key:  &waCommon.MessageKey{ID: proto.String("m-text"), FromMe: proto.Bool(true)},
				Type: waE2E.ProtocolMessage_REVOKE.Enum(),
			},
		},
	})
	if rev.Op != model.StoreOpRevoke || rev.TargetID != "m-text" || !rev.TargetFromMe {
		t.Fatalf("revoke mismatch: %+v", rev)
	}

	// 6. Album parent ignored, child stored
	album := normalizeStoreMessage(context.Background(), nil, &events.Message{
		Info:    types.MessageInfo{MessageSource: types.MessageSource{Chat: chat, Sender: chat}, ID: "m-alb", Timestamp: now},
		Message: &waE2E.Message{AlbumMessage: &waE2E.AlbumMessage{}},
	})
	if album.Op != model.StoreOpIgnore {
		t.Fatalf("expected album ignore, got %v", album.Op)
	}
	child := normalizeStoreMessage(context.Background(), nil, &events.Message{
		Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: chat, Sender: chat}, ID: "m-child", Timestamp: now},
		Message: &waE2E.Message{
			AssociatedChildMessage: &waE2E.FutureProofMessage{
				Message: &waE2E.Message{ImageMessage: &waE2E.ImageMessage{Caption: proto.String("pic")}},
			},
		},
	})
	if child.Op != model.StoreOpStore || child.Kind != "image" || child.Text == nil || *child.Text != "pic" {
		t.Fatalf("child mismatch: %+v", child)
	}
}

func TestPollSecretDecryptRoundTrip(t *testing.T) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		t.Fatal(err)
	}
	pollID := "POLL-1"
	creator := types.JID{User: "628111111111", Server: types.DefaultUserServer}
	voter := types.JID{User: "628222222222", Server: types.DefaultUserServer}

	h1 := sha256.Sum256([]byte("Yes"))
	voteProto := &waE2E.PollVoteMessage{SelectedOptions: [][]byte{h1[:]}}
	pt, err := proto.Marshal(voteProto)
	if err != nil {
		t.Fatal(err)
	}
	useCase := []byte(pollID + creator.String() + voter.String() + string(whatsmeow.EncSecretPollVote))
	key := hkdfutil.SHA256(secret, nil, useCase, 32)
	iv := make([]byte, 12)
	_, _ = rand.Read(iv)
	aad := []byte(pollID + "\x00" + voter.String())
	ct, err := gcmutil.Encrypt(key, iv, pt, aad)
	if err != nil {
		t.Fatal(err)
	}

	got, err := DecryptPollVoteWithSecret(ct, iv, pollID, creator, voter, secret)
	if err != nil {
		t.Fatalf("DecryptPollVoteWithSecret: %v", err)
	}
	if len(got) != 1 || string(got[0]) != string(h1[:]) {
		t.Fatalf("unexpected decrypted hashes: %v", got)
	}
}

func TestNormalizeRealtimeAndHistory(t *testing.T) {
	chat := types.JID{User: "123", Server: types.GroupServer}
	sender := types.JID{User: "628111", Server: types.DefaultUserServer}

	pres := normalizePresence(&events.Presence{From: sender, Unavailable: false, LastSeen: time.Unix(1700000000, 0)})
	if pres.Type != "presence" || pres.Available == nil || !*pres.Available || *pres.LastSeenMs != 1700000000000 {
		t.Fatalf("presence mismatch: %+v", pres)
	}

	cp := normalizeChatPresence(&events.ChatPresence{
		MessageSource: types.MessageSource{Chat: chat, Sender: sender, IsGroup: true},
		State:         types.ChatPresenceComposing,
		Media:         types.ChatPresenceMediaAudio,
	})
	if cp.Type != "typing" || cp.State != "composing" || !*cp.Audio || !*cp.Group {
		t.Fatalf("chat presence mismatch: %+v", cp)
	}

	pic := normalizePicture(&events.Picture{JID: sender})
	if pic.Type != "picture" || pic.JID != sender.String() {
		t.Fatalf("picture mismatch: %+v", pic)
	}

	contact := normalizeContact(&events.Contact{
		JID:    sender,
		Action: &waSyncAction.ContactAction{FullName: proto.String("Alice Doe"), FirstName: proto.String("Alice")},
	})
	if contact == nil || *contact.FullName != "Alice Doe" {
		t.Fatalf("contact mismatch: %+v", contact)
	}

	hs := normalizeHistorySync(context.Background(), nil, &events.HistorySync{
		Data: &waHistorySync.HistorySync{
			Pushnames: []*waHistorySync.Pushname{{ID: proto.String(sender.String()), Pushname: proto.String("Ali")}},
			Conversations: []*waHistorySync.Conversation{{
				ID:   proto.String(chat.String()),
				Name: proto.String("Test Group"),
				Messages: []*waHistorySync.HistorySyncMsg{{
					Message: &waWeb.WebMessageInfo{
						Key: &waCommon.MessageKey{
							RemoteJID:   proto.String(chat.String()),
							ID:          proto.String("hm-1"),
							Participant: proto.String(sender.String()),
						},
						MessageTimestamp: proto.Uint64(1700000100),
						Message:          &waE2E.Message{Conversation: proto.String("from history")},
						Starred:          proto.Bool(true),
					},
				}},
			}},
		},
	})
	if len(hs.PushNames) != 1 || len(hs.Conversations) != 1 || len(hs.Conversations[0].Messages) != 1 {
		t.Fatalf("history sync mismatch: %+v", hs)
	}
	if !hs.Conversations[0].Messages[0].Starred || *hs.Conversations[0].Messages[0].Text != "from history" {
		t.Fatalf("history message mismatch: %+v", hs.Conversations[0].Messages[0])
	}
}
