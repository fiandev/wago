package wa

import (
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"

	"github.com/fiandev/wago/internal/model"
)

func TestBuildTextContextInfo_SameChatWithQuotedProto(t *testing.T) {
	orig := &waE2E.Message{
		ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text: proto.String("original message"),
			ContextInfo: &waE2E.ContextInfo{
				StanzaID: proto.String("OLD-NESTED"),
			},
		},
	}
	raw, err := proto.Marshal(orig)
	if err != nil {
		t.Fatalf("marshal orig: %v", err)
	}

	replyTo := "MSG-1"
	replyChat := "120363012345678901@g.us"
	participant := "628111111111@s.whatsapp.net"
	ci := buildTextContextInfo("120363012345678901@g.us", model.SendTextParams{
		Text:             "reply text",
		ReplyTo:          &replyTo,
		ReplyChat:        &replyChat,
		ReplyParticipant: &participant,
		ReplyQuotedProto: raw,
	})
	if ci == nil {
		t.Fatal("expected non-nil ContextInfo")
	}
	if ci.GetStanzaID() != "MSG-1" {
		t.Fatalf("StanzaID = %q, want MSG-1", ci.GetStanzaID())
	}
	if ci.GetParticipant() != participant {
		t.Fatalf("Participant = %q, want %q", ci.GetParticipant(), participant)
	}
	if ci.RemoteJID != nil {
		t.Fatalf("expected RemoteJID nil for same-chat reply, got %q", ci.GetRemoteJID())
	}
	if ci.GetQuotedMessage().GetExtendedTextMessage().GetText() != "original message" {
		t.Fatalf("QuotedMessage text = %q, want original message", ci.GetQuotedMessage().GetExtendedTextMessage().GetText())
	}
	if ci.GetQuotedMessage().GetExtendedTextMessage().GetContextInfo() != nil {
		t.Fatal("expected nested ContextInfo to be stripped from QuotedMessage")
	}
}

func TestBuildTextContextInfo_CrossChatAndFallbackBody(t *testing.T) {
	replyTo := "MSG-2"
	replyChat := "120363012345678901@g.us"
	participant := "628222222222@s.whatsapp.net"
	body := "hello from group"
	ci := buildTextContextInfo("628333333333@s.whatsapp.net", model.SendTextParams{
		Text:             "dm reply",
		ReplyTo:          &replyTo,
		ReplyChat:        &replyChat,
		ReplyParticipant: &participant,
		ReplyBody:        &body,
	})
	if ci == nil {
		t.Fatal("expected non-nil ContextInfo")
	}
	if ci.GetRemoteJID() != replyChat {
		t.Fatalf("RemoteJID = %q, want %q", ci.GetRemoteJID(), replyChat)
	}
	if ci.GetQuotedMessage().GetConversation() != body {
		t.Fatalf("QuotedMessage.Conversation = %q, want %q", ci.GetQuotedMessage().GetConversation(), body)
	}
}

func TestBuildMediaContextInfo_WithReplyContext(t *testing.T) {
	orig := &waE2E.Message{
		Conversation: proto.String("pesan asli"),
	}
	raw, err := proto.Marshal(orig)
	if err != nil {
		t.Fatalf("marshal orig: %v", err)
	}

	replyTo := "MSG-STICKER-1"
	participant := "254275368255616@lid"
	body := "pesan asli"
	ci := buildMediaContextInfo("120363413932579966@g.us", &replyTo, &model.ReplyContext{
		StanzaID:    replyTo,
		Participant: &participant,
		QuotedProto: raw,
		Body:        &body,
	}, nil)
	if ci == nil {
		t.Fatal("expected non-nil ContextInfo")
	}
	if ci.GetStanzaID() != replyTo {
		t.Fatalf("StanzaID = %q, want %q", ci.GetStanzaID(), replyTo)
	}
	if ci.GetParticipant() != participant {
		t.Fatalf("Participant = %q, want %q", ci.GetParticipant(), participant)
	}
	if ci.RemoteJID != nil {
		t.Fatalf("expected RemoteJID nil for same-chat media reply, got %q", ci.GetRemoteJID())
	}
	if ci.GetQuotedMessage().GetConversation() != body {
		t.Fatalf("QuotedMessage.Conversation = %q, want %q", ci.GetQuotedMessage().GetConversation(), body)
	}
}
