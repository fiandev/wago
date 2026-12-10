package wa

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/fiandev/wago/internal/model"
)

const (
	docIDDeleteNewsletter         = "30062808666639665"
	docIDChangeNewsletterOwner    = "9546742745432473"
	docIDDemoteNewsletterAdmin    = "9880997548630971"
	docIDFetchNewsletterAdminInfo = "26278439461859188"
	docIDFetchNewsletterFollowers = "27472091235714801"
)

// NewsletterClient defines WhatsApp Web newsletter/channel operations.
type NewsletterClient interface {
	SendNewsletterAdminInvite(ctx context.Context, to string, params model.SendNewsletterAdminInviteParams) (string, error)
	SendNewsletterFollowerInvite(ctx context.Context, to string, params model.SendNewsletterFollowerInviteParams) (string, error)
	SendNewsletterForward(ctx context.Context, to string, params model.SendNewsletterForwardParams) (string, error)
	CreateNewsletter(ctx context.Context, params model.CreateNewsletterParams) (model.NewsletterMetadata, error)
	GetNewsletterMetadata(ctx context.Context, jid string) (model.NewsletterMetadata, error)
	GetNewsletterMetadataByInvite(ctx context.Context, code string) (model.NewsletterMetadata, error)
	ListSubscribedNewsletters(ctx context.Context) ([]model.NewsletterMetadata, error)
	JoinNewsletter(ctx context.Context, jid string) (model.NewsletterMetadata, error)
	LeaveNewsletter(ctx context.Context, jid string) error
	DeleteNewsletter(ctx context.Context, jid string) error
	ChangeNewsletterOwner(ctx context.Context, jid, userJID string) error
	DemoteNewsletterAdmin(ctx context.Context, jid, userJID string) error
	GetNewsletterAdminInfo(ctx context.Context, jid string) (model.NewsletterAdminInfo, error)
	GetNewsletterFollowers(ctx context.Context, jid string, limit uint32) ([]model.NewsletterFollower, error)
	SetNewsletterMute(ctx context.Context, jid string, muted bool) error
	ListNewsletterMessages(ctx context.Context, jid string, count uint32, before *uint64) ([]model.NewsletterMessageItem, error)
	ReactToNewsletterPost(ctx context.Context, jid string, serverID uint64, emoji string) error
}

var _ NewsletterClient = (*whatsmeowClient)(nil)

func (w *whatsmeowClient) SendNewsletterAdminInvite(ctx context.Context, to string, params model.SendNewsletterAdminInviteParams) (string, error) {
	jid, err := types.ParseJID(to)
	if err != nil {
		return "", &model.InvalidJIDError{Raw: to}
	}
	msg := buildNewsletterAdminInviteMessage(to, params)
	resp, err := w.client.SendMessage(ctx, jid, msg)
	if err != nil {
		return "", fmt.Errorf("send newsletter admin invite: %w", err)
	}
	return resp.ID, nil
}

func (w *whatsmeowClient) SendNewsletterFollowerInvite(ctx context.Context, to string, params model.SendNewsletterFollowerInviteParams) (string, error) {
	jid, err := types.ParseJID(to)
	if err != nil {
		return "", &model.InvalidJIDError{Raw: to}
	}
	msg := buildNewsletterFollowerInviteMessage(to, params)
	resp, err := w.client.SendMessage(ctx, jid, msg)
	if err != nil {
		return "", fmt.Errorf("send newsletter follower invite: %w", err)
	}
	return resp.ID, nil
}

func (w *whatsmeowClient) SendNewsletterForward(ctx context.Context, to string, params model.SendNewsletterForwardParams) (string, error) {
	jid, err := types.ParseJID(to)
	if err != nil {
		return "", &model.InvalidJIDError{Raw: to}
	}
	msg := buildNewsletterForwardMessage(params)
	resp, err := w.client.SendMessage(ctx, jid, msg)
	if err != nil {
		return "", fmt.Errorf("send newsletter forward: %w", err)
	}
	return resp.ID, nil
}

func buildNewsletterAdminInviteMessage(to string, params model.SendNewsletterAdminInviteParams) *waE2E.Message {
	return &waE2E.Message{
		NewsletterAdminInviteMessage: &waE2E.NewsletterAdminInviteMessage{
			NewsletterJID:    proto.String(params.NewsletterJID),
			NewsletterName:   proto.String(params.NewsletterName),
			Caption:          params.Caption,
			InviteExpiration: params.InviteExpiration,
			ContextInfo:      buildMediaContextInfo(to, params.ReplyTo, nil, nil),
		},
	}
}

func buildNewsletterFollowerInviteMessage(to string, params model.SendNewsletterFollowerInviteParams) *waE2E.Message {
	return &waE2E.Message{
		NewsletterFollowerInviteMessageV2: &waE2E.NewsletterFollowerInviteMessage{
			NewsletterJID:  proto.String(params.NewsletterJID),
			NewsletterName: proto.String(params.NewsletterName),
			Caption:        params.Caption,
			ContextInfo:    buildMediaContextInfo(to, params.ReplyTo, nil, nil),
		},
	}
}

func buildNewsletterForwardMessage(params model.SendNewsletterForwardParams) *waE2E.Message {
	ct := waE2E.ContextInfo_ForwardedNewsletterMessageInfo_UPDATE
	if params.ContentType != nil {
		switch *params.ContentType {
		case "update_card":
			ct = waE2E.ContextInfo_ForwardedNewsletterMessageInfo_UPDATE_CARD
		case "link_card":
			ct = waE2E.ContextInfo_ForwardedNewsletterMessageInfo_LINK_CARD
		}
	}
	return &waE2E.Message{
		ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text: proto.String(params.Text),
			ContextInfo: &waE2E.ContextInfo{
				IsForwarded:     proto.Bool(true),
				ForwardingScore: proto.Uint32(1),
				ForwardedNewsletterMessageInfo: &waE2E.ContextInfo_ForwardedNewsletterMessageInfo{
					NewsletterJID:   proto.String(params.NewsletterJID),
					ServerMessageID: proto.Int32(params.ServerMessageID),
					NewsletterName:  params.NewsletterName,
					ContentType:     ct.Enum(),
				},
			},
		},
	}
}

func (w *whatsmeowClient) CreateNewsletter(ctx context.Context, params model.CreateNewsletterParams) (model.NewsletterMetadata, error) {
	meta, err := w.client.CreateNewsletter(ctx, whatsmeow.CreateNewsletterParams{
		Name:        params.Name,
		Description: params.Description,
		Picture:     params.Picture,
	})
	if err != nil {
		return model.NewsletterMetadata{}, fmt.Errorf("create newsletter: %w", err)
	}
	if meta == nil {
		return model.NewsletterMetadata{}, fmt.Errorf("create newsletter: empty response")
	}
	return mapNewsletterMetadata(meta), nil
}

func (w *whatsmeowClient) GetNewsletterMetadata(ctx context.Context, rawJID string) (model.NewsletterMetadata, error) {
	jid, err := types.ParseJID(rawJID)
	if err != nil {
		return model.NewsletterMetadata{}, &model.InvalidJIDError{Raw: rawJID}
	}
	meta, err := w.client.GetNewsletterInfo(ctx, jid)
	if err != nil {
		return model.NewsletterMetadata{}, fmt.Errorf("get newsletter metadata: %w", err)
	}
	if meta == nil || meta.ID.IsEmpty() {
		return model.NewsletterMetadata{}, &model.NotFoundError{Kind: "Newsletter", ID: rawJID}
	}
	return mapNewsletterMetadata(meta), nil
}

func (w *whatsmeowClient) GetNewsletterMetadataByInvite(ctx context.Context, code string) (model.NewsletterMetadata, error) {
	cleaned := stripInviteCode(code)
	if cleaned == "" {
		return model.NewsletterMetadata{}, &model.BadRequestError{Message: "invite code must not be empty"}
	}
	meta, err := w.client.GetNewsletterInfoWithInvite(ctx, cleaned)
	if err != nil {
		return model.NewsletterMetadata{}, &model.BadRequestError{Message: err.Error()}
	}
	if meta == nil || meta.ID.IsEmpty() {
		return model.NewsletterMetadata{}, &model.BadRequestError{Message: fmt.Sprintf("newsletter not found for invite: %s", cleaned)}
	}
	return mapNewsletterMetadata(meta), nil
}

func (w *whatsmeowClient) ListSubscribedNewsletters(ctx context.Context) ([]model.NewsletterMetadata, error) {
	list, err := w.client.GetSubscribedNewsletters(ctx)
	if err != nil {
		return nil, fmt.Errorf("list subscribed newsletters: %w", err)
	}
	out := make([]model.NewsletterMetadata, 0, len(list))
	for _, m := range list {
		if m == nil || m.ID.IsEmpty() {
			continue
		}
		out = append(out, mapNewsletterMetadata(m))
	}
	return out, nil
}

func (w *whatsmeowClient) JoinNewsletter(ctx context.Context, rawJID string) (model.NewsletterMetadata, error) {
	jid, err := types.ParseJID(rawJID)
	if err != nil {
		return model.NewsletterMetadata{}, &model.InvalidJIDError{Raw: rawJID}
	}
	if err := w.client.FollowNewsletter(ctx, jid); err != nil {
		return model.NewsletterMetadata{}, fmt.Errorf("join newsletter: %w", err)
	}
	meta, err := w.client.GetNewsletterInfo(ctx, jid)
	if err != nil || meta == nil || meta.ID.IsEmpty() {
		role := string(types.NewsletterRoleSubscriber)
		return model.NewsletterMetadata{
			JID:  jid.String(),
			Role: &role,
		}, nil
	}
	return mapNewsletterMetadata(meta), nil
}

func (w *whatsmeowClient) LeaveNewsletter(ctx context.Context, rawJID string) error {
	jid, err := types.ParseJID(rawJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: rawJID}
	}
	if err := w.client.UnfollowNewsletter(ctx, jid); err != nil {
		return fmt.Errorf("leave newsletter: %w", err)
	}
	return nil
}

func (w *whatsmeowClient) DeleteNewsletter(ctx context.Context, rawJID string) error {
	jid, err := types.ParseJID(rawJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: rawJID}
	}
	raw, err := w.client.DangerousInternals().SendMexIQ(ctx, docIDDeleteNewsletter, map[string]any{
		"newsletter_id": jid.String(),
	})
	if err != nil {
		return fmt.Errorf("delete newsletter: %w", err)
	}
	if err := requireNonNullMexField(raw, "xwa2_newsletter_delete_v2"); err != nil {
		return fmt.Errorf("delete newsletter: %w", err)
	}
	return nil
}

func (w *whatsmeowClient) ChangeNewsletterOwner(ctx context.Context, rawJID, userJID string) error {
	jid, err := types.ParseJID(rawJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: rawJID}
	}
	user, err := types.ParseJID(userJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: userJID}
	}
	raw, err := w.client.DangerousInternals().SendMexIQ(ctx, docIDChangeNewsletterOwner, map[string]any{
		"newsletter_id": jid.String(),
		"user_id":       user.ToNonAD().String(),
	})
	if err != nil {
		return fmt.Errorf("change newsletter owner: %w", err)
	}
	if err := requireNonNullMexField(raw, "xwa2_newsletter_change_owner"); err != nil {
		return fmt.Errorf("change newsletter owner: %w", err)
	}
	return nil
}

func (w *whatsmeowClient) DemoteNewsletterAdmin(ctx context.Context, rawJID, userJID string) error {
	jid, err := types.ParseJID(rawJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: rawJID}
	}
	user, err := types.ParseJID(userJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: userJID}
	}
	raw, err := w.client.DangerousInternals().SendMexIQ(ctx, docIDDemoteNewsletterAdmin, map[string]any{
		"newsletter_id": jid.String(),
		"user_id":       user.ToNonAD().String(),
	})
	if err != nil {
		return fmt.Errorf("demote newsletter admin: %w", err)
	}
	if err := requireNonNullMexField(raw, "xwa2_newsletter_admin_demote"); err != nil {
		return fmt.Errorf("demote newsletter admin: %w", err)
	}
	return nil
}

func (w *whatsmeowClient) GetNewsletterAdminInfo(ctx context.Context, rawJID string) (model.NewsletterAdminInfo, error) {
	jid, err := types.ParseJID(rawJID)
	if err != nil {
		return model.NewsletterAdminInfo{}, &model.InvalidJIDError{Raw: rawJID}
	}
	raw, err := w.client.DangerousInternals().SendMexIQ(ctx, docIDFetchNewsletterAdminInfo, map[string]any{
		"newsletter_id": jid.String(),
	})
	if err != nil {
		return model.NewsletterAdminInfo{}, fmt.Errorf("get newsletter admin info: %w", err)
	}
	return parseNewsletterAdminInfoJSON(raw)
}

func (w *whatsmeowClient) GetNewsletterFollowers(ctx context.Context, rawJID string, limit uint32) ([]model.NewsletterFollower, error) {
	jid, err := types.ParseJID(rawJID)
	if err != nil {
		return nil, &model.InvalidJIDError{Raw: rawJID}
	}
	if limit == 0 {
		limit = 50
	}
	raw, err := w.client.DangerousInternals().SendMexIQ(ctx, docIDFetchNewsletterFollowers, map[string]any{
		"input": map[string]any{
			"newsletter_id": jid.String(),
			"count":         limit,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("get newsletter followers: %w", err)
	}
	return parseNewsletterFollowersJSON(raw)
}

func (w *whatsmeowClient) SetNewsletterMute(ctx context.Context, rawJID string, muted bool) error {
	jid, err := types.ParseJID(rawJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: rawJID}
	}
	if err := w.client.NewsletterToggleMute(ctx, jid, muted); err != nil {
		return fmt.Errorf("set newsletter mute: %w", err)
	}
	return nil
}

func (w *whatsmeowClient) ListNewsletterMessages(ctx context.Context, rawJID string, count uint32, before *uint64) ([]model.NewsletterMessageItem, error) {
	jid, err := types.ParseJID(rawJID)
	if err != nil {
		return nil, &model.InvalidJIDError{Raw: rawJID}
	}
	params := &whatsmeow.GetNewsletterMessagesParams{
		Count: int(count),
	}
	if before != nil {
		params.Before = types.MessageServerID(*before)
	}
	msgs, err := w.client.GetNewsletterMessages(ctx, jid, params)
	if err != nil {
		return nil, fmt.Errorf("list newsletter messages: %w", err)
	}
	out := make([]model.NewsletterMessageItem, 0, len(msgs))
	for _, m := range msgs {
		if m == nil {
			continue
		}
		out = append(out, mapNewsletterMessage(m))
	}
	return out, nil
}

func (w *whatsmeowClient) ReactToNewsletterPost(ctx context.Context, rawJID string, serverID uint64, emoji string) error {
	jid, err := types.ParseJID(rawJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: rawJID}
	}
	if err := w.client.NewsletterSendReaction(ctx, jid, types.MessageServerID(serverID), emoji, ""); err != nil {
		return fmt.Errorf("react to newsletter post: %w", err)
	}
	return nil
}

func stripInviteCode(code string) string {
	code = strings.TrimSpace(code)
	code = strings.TrimSuffix(code, "/")
	if idx := strings.LastIndex(code, "/"); idx >= 0 {
		code = code[idx+1:]
	}
	return strings.TrimSpace(code)
}

func mapNewsletterMetadata(m *types.NewsletterMetadata) model.NewsletterMetadata {
	var desc *string
	if m.ThreadMeta.Description.Text != "" {
		d := m.ThreadMeta.Description.Text
		desc = &d
	}
	var picURL *string
	if m.ThreadMeta.Picture != nil {
		if m.ThreadMeta.Picture.DirectPath != "" {
			u := m.ThreadMeta.Picture.DirectPath
			picURL = &u
		} else if m.ThreadMeta.Picture.URL != "" {
			u := m.ThreadMeta.Picture.URL
			picURL = &u
		}
	}
	var prevURL *string
	if m.ThreadMeta.Preview.DirectPath != "" {
		u := m.ThreadMeta.Preview.DirectPath
		prevURL = &u
	} else if m.ThreadMeta.Preview.URL != "" {
		u := m.ThreadMeta.Preview.URL
		prevURL = &u
	}
	var invite *string
	if m.ThreadMeta.InviteCode != "" {
		c := m.ThreadMeta.InviteCode
		invite = &c
	}
	var role *string
	var muted bool
	if m.ViewerMeta != nil {
		if m.ViewerMeta.Role != "" {
			r := strings.ToLower(string(m.ViewerMeta.Role))
			role = &r
		}
		muted = m.ViewerMeta.Mute == types.NewsletterMuteOn
	}
	var createdAt *int64
	if !m.ThreadMeta.CreationTime.IsZero() {
		ts := m.ThreadMeta.CreationTime.Unix()
		createdAt = &ts
	}
	return model.NewsletterMetadata{
		JID:              m.ID.String(),
		Name:             m.ThreadMeta.Name.Text,
		Description:      desc,
		SubscribersCount: m.ThreadMeta.SubscriberCount,
		Verified:         m.ThreadMeta.VerificationState == types.NewsletterVerificationStateVerified,
		PictureURL:       picURL,
		PreviewURL:       prevURL,
		InviteCode:       invite,
		Role:             role,
		Muted:            muted,
		CreatedAt:        createdAt,
	}
}

func mapNewsletterMessage(m *types.NewsletterMessage) model.NewsletterMessageItem {
	reactions := make([]model.NewsletterReaction, 0, len(m.ReactionCounts))
	for code, count := range m.ReactionCounts {
		if count < 0 {
			continue
		}
		reactions = append(reactions, model.NewsletterReaction{
			Emoji: code,
			Count: uint64(count),
		})
	}
	sort.Slice(reactions, func(i, j int) bool {
		return reactions[i].Emoji < reactions[j].Emoji
	})

	var views *uint64
	if m.ViewsCount > 0 {
		v := uint64(m.ViewsCount)
		views = &v
	}

	var protoB64 *string
	if m.Message != nil {
		if raw, err := proto.Marshal(m.Message); err == nil {
			s := base64.StdEncoding.EncodeToString(raw)
			protoB64 = &s
		}
	}

	var ts uint64
	if !m.Timestamp.IsZero() && m.Timestamp.Unix() > 0 {
		ts = uint64(m.Timestamp.Unix())
	}

	var serverID uint64
	if m.MessageServerID > 0 {
		serverID = uint64(m.MessageServerID)
	}

	return model.NewsletterMessageItem{
		MessageID:    m.MessageID,
		ServerID:     serverID,
		Timestamp:    ts,
		Text:         extractNewsletterMessageText(m.Message),
		Views:        views,
		Reactions:    reactions,
		MessageProto: protoB64,
	}
}

func extractNewsletterMessageText(msg *waE2E.Message) *string {
	if msg == nil {
		return nil
	}
	base := unwrapBaseMessage(msg)
	if base.Conversation != nil {
		return base.Conversation
	}
	if base.ExtendedTextMessage != nil && base.ExtendedTextMessage.Text != nil {
		return base.ExtendedTextMessage.Text
	}
	if base.ImageMessage != nil && base.ImageMessage.Caption != nil {
		return base.ImageMessage.Caption
	}
	if base.VideoMessage != nil && base.VideoMessage.Caption != nil {
		return base.VideoMessage.Caption
	}
	return nil
}

func unwrapBaseMessage(msg *waE2E.Message) *waE2E.Message {
	for range 4 {
		switch {
		case msg.DeviceSentMessage != nil && msg.DeviceSentMessage.Message != nil:
			msg = msg.DeviceSentMessage.Message
		case msg.EphemeralMessage != nil && msg.EphemeralMessage.Message != nil:
			msg = msg.EphemeralMessage.Message
		case msg.ViewOnceMessage != nil && msg.ViewOnceMessage.Message != nil:
			msg = msg.ViewOnceMessage.Message
		case msg.ViewOnceMessageV2 != nil && msg.ViewOnceMessageV2.Message != nil:
			msg = msg.ViewOnceMessageV2.Message
		default:
			return msg
		}
	}
	return msg
}

func requireNonNullMexField(raw json.RawMessage, field string) error {
	if len(raw) == 0 {
		return fmt.Errorf("empty mex response")
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(raw, &root); err != nil {
		return fmt.Errorf("parse mex response: %w", err)
	}
	val, ok := root[field]
	if !ok || len(val) == 0 || string(val) == "null" {
		return fmt.Errorf("mex response missing %s", field)
	}
	return nil
}

type mexAdminPicture struct {
	ID         *string `json:"id"`
	DirectPath *string `json:"direct_path"`
}

type mexAdminProfile struct {
	ID      *string          `json:"id"`
	Name    *string          `json:"name"`
	Picture *mexAdminPicture `json:"picture"`
}

type mexAdminInfoPayload struct {
	AdminCount    json.RawMessage  `json:"admin_count"`
	AdminProfile  *mexAdminProfile `json:"admin_profile"`
	AdminSettings *struct {
		AdminProfilesEnabled *bool `json:"admin_profiles_enabled"`
	} `json:"admin_settings"`
}

func parseNewsletterAdminInfoJSON(raw json.RawMessage) (model.NewsletterAdminInfo, error) {
	var root map[string]*mexAdminInfoPayload
	if err := json.Unmarshal(raw, &root); err != nil {
		return model.NewsletterAdminInfo{}, fmt.Errorf("parse newsletter admin info: %w", err)
	}
	payload := root["xwa2_newsletter_admin"]
	if payload == nil {
		return model.NewsletterAdminInfo{}, fmt.Errorf("newsletter response missing xwa2_newsletter_admin")
	}
	var countPtr *uint32
	if n, ok := parseFlexUint64(payload.AdminCount); ok {
		c := uint32(n)
		countPtr = &c
	}
	var enabledPtr *bool
	if payload.AdminSettings != nil {
		enabledPtr = payload.AdminSettings.AdminProfilesEnabled
	}
	return model.NewsletterAdminInfo{
		AdminCount:           countPtr,
		AdminProfile:         mapMexAdminProfile(payload.AdminProfile),
		AdminProfilesEnabled: enabledPtr,
	}, nil
}

type mexFollowersEdge struct {
	Node *struct {
		ID           *string `json:"id"`
		PN           *string `json:"pn"`
		DisplayName  *string `json:"display_name"`
		UsernameInfo *struct {
			Username *string `json:"username"`
		} `json:"username_info"`
	} `json:"node"`
	Role         *string          `json:"role"`
	FollowTime   json.RawMessage  `json:"follow_time"`
	AdminProfile *mexAdminProfile `json:"admin_profile"`
}

type mexFollowersPayload struct {
	Followers *struct {
		Edges []mexFollowersEdge `json:"edges"`
	} `json:"followers"`
}

func parseNewsletterFollowersJSON(raw json.RawMessage) ([]model.NewsletterFollower, error) {
	var root map[string]*mexFollowersPayload
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, fmt.Errorf("parse newsletter followers: %w", err)
	}
	payload := root["xwa2_newsletter_followers"]
	if payload == nil {
		return nil, fmt.Errorf("newsletter response missing xwa2_newsletter_followers")
	}
	if payload.Followers == nil || len(payload.Followers.Edges) == 0 {
		return []model.NewsletterFollower{}, nil
	}
	out := make([]model.NewsletterFollower, 0, len(payload.Followers.Edges))
	for _, edge := range payload.Followers.Edges {
		if edge.Node == nil || edge.Node.ID == nil || *edge.Node.ID == "" {
			continue
		}
		var username *string
		if edge.Node.UsernameInfo != nil {
			username = edge.Node.UsernameInfo.Username
		}
		var role *string
		if edge.Role != nil && *edge.Role != "" {
			r := strings.ToLower(*edge.Role)
			role = &r
		}
		var followTime *uint64
		if ft, ok := parseFlexUint64(edge.FollowTime); ok {
			followTime = &ft
		}
		out = append(out, model.NewsletterFollower{
			JID:          *edge.Node.ID,
			PhoneJID:     edge.Node.PN,
			DisplayName:  edge.Node.DisplayName,
			Username:     username,
			Role:         role,
			FollowTime:   followTime,
			AdminProfile: mapMexAdminProfile(edge.AdminProfile),
		})
	}
	return out, nil
}

func mapMexAdminProfile(p *mexAdminProfile) *model.NewsletterAdminProfile {
	if p == nil || p.Name == nil {
		return nil
	}
	prof := &model.NewsletterAdminProfile{
		ID:   p.ID,
		Name: *p.Name,
	}
	if p.Picture != nil {
		prof.PictureID = p.Picture.ID
		prof.PictureDirectPath = p.Picture.DirectPath
	}
	return prof
}

func parseFlexUint64(raw json.RawMessage) (uint64, bool) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return 0, false
	}
	if strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`) {
		s = strings.Trim(s, `"`)
	}
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}
