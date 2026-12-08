package wa

import (
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"go.mau.fi/util/jsontime"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/fiandev/wago/internal/model"
)

func TestStripInviteCode(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"ABC123", "ABC123"},
		{"https://whatsapp.com/channel/ABC123", "ABC123"},
		{"https://whatsapp.com/channel/ABC123/", "ABC123"},
		{"  channel/XYZ  ", "XYZ"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := stripInviteCode(tc.in); got != tc.want {
			t.Errorf("stripInviteCode(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestBuildNewsletterMessages(t *testing.T) {
	capText := "Join us"
	exp := int64(1800000000)
	replyID := "R1"
	adminMsg := buildNewsletterAdminInviteMessage("559999999999@s.whatsapp.net", model.SendNewsletterAdminInviteParams{
		NewsletterJID:    "120363000000000000@newsletter",
		NewsletterName:   "Chan",
		Caption:          &capText,
		InviteExpiration: &exp,
		ReplyTo:          &replyID,
	})
	ai := adminMsg.GetNewsletterAdminInviteMessage()
	if ai == nil || ai.GetNewsletterJID() != "120363000000000000@newsletter" || ai.GetNewsletterName() != "Chan" || ai.GetInviteExpiration() != exp {
		t.Fatalf("unexpected admin invite proto: %+v", ai)
	}
	if ai.GetContextInfo().GetStanzaID() != "R1" {
		t.Fatalf("expected reply_to R1 in ContextInfo, got %+v", ai.GetContextInfo())
	}

	followerMsg := buildNewsletterFollowerInviteMessage("559999999999@s.whatsapp.net", model.SendNewsletterFollowerInviteParams{
		NewsletterJID:  "120363000000000000@newsletter",
		NewsletterName: "Chan",
		Caption:        &capText,
	})
	fi := followerMsg.GetNewsletterFollowerInviteMessageV2()
	if fi == nil || fi.GetNewsletterJID() != "120363000000000000@newsletter" || fi.GetCaption() != "Join us" {
		t.Fatalf("unexpected follower invite proto: %+v", fi)
	}

	for _, tc := range []struct {
		ct   string
		want waE2E.ContextInfo_ForwardedNewsletterMessageInfo_ContentType
	}{
		{"update_card", waE2E.ContextInfo_ForwardedNewsletterMessageInfo_UPDATE_CARD},
		{"link_card", waE2E.ContextInfo_ForwardedNewsletterMessageInfo_LINK_CARD},
		{"update", waE2E.ContextInfo_ForwardedNewsletterMessageInfo_UPDATE},
		{"other", waE2E.ContextInfo_ForwardedNewsletterMessageInfo_UPDATE},
	} {
		ct := tc.ct
		name := "Chan"
		fwd := buildNewsletterForwardMessage(model.SendNewsletterForwardParams{
			Text:            "Post body",
			NewsletterJID:   "120363000000000000@newsletter",
			ServerMessageID: 42,
			NewsletterName:  &name,
			ContentType:     &ct,
		})
		et := fwd.GetExtendedTextMessage()
		if et == nil || et.GetText() != "Post body" {
			t.Fatalf("unexpected forward extended text: %+v", et)
		}
		fn := et.GetContextInfo().GetForwardedNewsletterMessageInfo()
		if fn == nil || fn.GetServerMessageID() != 42 || fn.GetContentType() != tc.want {
			t.Fatalf("content_type %q: got %+v", tc.ct, fn)
		}
	}
}

func TestMapNewsletterMetadataAndMessage(t *testing.T) {
	created := time.Unix(1700000000, 0).UTC()
	raw := &types.NewsletterMetadata{
		ID: types.NewJID("120363000000000000", types.NewsletterServer),
		ThreadMeta: types.NewsletterThreadMetadata{
			CreationTime:      jsontime.UnixString{Time: created},
			InviteCode:        "INV",
			Name:              types.NewsletterText{Text: "Chan"},
			Description:       types.NewsletterText{Text: "Desc"},
			SubscriberCount:   123,
			VerificationState: types.NewsletterVerificationStateVerified,
			Picture:           &types.ProfilePictureInfo{DirectPath: "/pic"},
			Preview:           types.ProfilePictureInfo{URL: "https://example.com/prev"},
		},
		ViewerMeta: &types.NewsletterViewerMetadata{
			Mute: types.NewsletterMuteOn,
			Role: types.NewsletterRoleAdmin,
		},
	}
	meta := mapNewsletterMetadata(raw)
	if meta.JID != "120363000000000000@newsletter" || !meta.Verified || !meta.Muted || meta.SubscribersCount != 123 {
		t.Fatalf("unexpected mapped metadata: %+v", meta)
	}
	if meta.Role == nil || *meta.Role != "admin" {
		t.Fatalf("expected role=admin, got %v", meta.Role)
	}
	if meta.PictureURL == nil || *meta.PictureURL != "/pic" {
		t.Fatalf("expected picture_url=/pic, got %v", meta.PictureURL)
	}
	if meta.PreviewURL == nil || *meta.PreviewURL != "https://example.com/prev" {
		t.Fatalf("expected preview_url fallback, got %v", meta.PreviewURL)
	}
	if meta.CreatedAt == nil || *meta.CreatedAt != 1700000000 {
		t.Fatalf("expected created_at=1700000000, got %v", meta.CreatedAt)
	}

	protoMsg := &waE2E.Message{
		ImageMessage: &waE2E.ImageMessage{Caption: proto.String("Photo caption")},
	}
	item := mapNewsletterMessage(&types.NewsletterMessage{
		MessageID:       "M1",
		MessageServerID: 55,
		Timestamp:       created,
		ViewsCount:      9,
		ReactionCounts:  map[string]int{"b": 2, "a": 1},
		Message:         protoMsg,
	})
	if item.MessageID != "M1" || item.ServerID != 55 || item.Text == nil || *item.Text != "Photo caption" {
		t.Fatalf("unexpected mapped message: %+v", item)
	}
	if item.Views == nil || *item.Views != 9 {
		t.Fatalf("expected views=9, got %v", item.Views)
	}
	if len(item.Reactions) != 2 || item.Reactions[0].Emoji != "a" || item.Reactions[1].Emoji != "b" {
		t.Fatalf("expected sorted reactions, got %+v", item.Reactions)
	}
	if item.MessageProto == nil {
		t.Fatal("expected message_proto")
	}
	if _, err := base64.StdEncoding.DecodeString(*item.MessageProto); err != nil {
		t.Fatalf("invalid base64 message_proto: %v", err)
	}
}

func TestParseMexNewsletterResponses(t *testing.T) {
	if err := requireNonNullMexField(json.RawMessage(`{"xwa2_newsletter_delete_v2":{"id":"1"}}`), "xwa2_newsletter_delete_v2"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := requireNonNullMexField(json.RawMessage(`{"xwa2_newsletter_delete_v2":null}`), "xwa2_newsletter_delete_v2"); err == nil {
		t.Fatal("expected error for null field")
	}

	adminRaw := json.RawMessage(`{
		"xwa2_newsletter_admin": {
			"admin_count": "3",
			"admin_profile": {"id": "p1", "name": "Ed", "picture": {"id": "pic1", "direct_path": "/p"}},
			"admin_settings": {"admin_profiles_enabled": true}
		}
	}`)
	info, err := parseNewsletterAdminInfoJSON(adminRaw)
	if err != nil {
		t.Fatalf("parseNewsletterAdminInfoJSON: %v", err)
	}
	if info.AdminCount == nil || *info.AdminCount != 3 || info.AdminProfile == nil || info.AdminProfile.Name != "Ed" {
		t.Fatalf("unexpected admin info: %+v", info)
	}

	followersRaw := json.RawMessage(`{
		"xwa2_newsletter_followers": {
			"followers": {
				"edges": [
					{
						"node": {"id": "123@lid", "pn": "628111@s.whatsapp.net", "display_name": "Bob", "username_info": {"username": "bob"}},
						"role": "SUBSCRIBER",
						"follow_time": "1700000123"
					}
				]
			}
		}
	}`)
	followers, err := parseNewsletterFollowersJSON(followersRaw)
	if err != nil {
		t.Fatalf("parseNewsletterFollowersJSON: %v", err)
	}
	if len(followers) != 1 || followers[0].JID != "123@lid" || *followers[0].Role != "subscriber" || *followers[0].FollowTime != 1700000123 {
		t.Fatalf("unexpected followers: %+v", followers)
	}
}
