package httpapi

import (
	"context"
	"fmt"
	"strconv"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/wa"
)

var (
	_ wa.NewsletterClient = (*fakeClient)(nil)
	_ wa.StatusClient     = (*fakeClient)(nil)
)

const (
	extNewsletterList      = "newsletter:list"
	extNewsletterMeta      = "newsletter:meta"
	extNewsletterAdminInfo = "newsletter:admin_info"
	extNewsletterFollowers = "newsletter:followers"
	extNewsletterMessages  = "newsletter:messages"
	extStatusRecipients    = "status:recipients"
)

func (f *fakeClient) SendNewsletterAdminInvite(_ context.Context, to string, params model.SendNewsletterAdminInviteParams) (string, error) {
	f.mu.RLock()
	err := f.sendErr
	f.mu.RUnlock()
	if err != nil {
		return "", err
	}
	f.record("SendNewsletterAdminInvite|" + to + "|" + params.NewsletterJID + "|" + params.NewsletterName)
	return f.nextID("nl-admin"), nil
}

func (f *fakeClient) SendNewsletterFollowerInvite(_ context.Context, to string, params model.SendNewsletterFollowerInviteParams) (string, error) {
	f.mu.RLock()
	err := f.sendErr
	f.mu.RUnlock()
	if err != nil {
		return "", err
	}
	f.record("SendNewsletterFollowerInvite|" + to + "|" + params.NewsletterJID + "|" + params.NewsletterName)
	return f.nextID("nl-follow"), nil
}

func (f *fakeClient) SendNewsletterForward(_ context.Context, to string, params model.SendNewsletterForwardParams) (string, error) {
	f.mu.RLock()
	err := f.sendErr
	f.mu.RUnlock()
	if err != nil {
		return "", err
	}
	f.record(fmt.Sprintf("SendNewsletterForward|%s|%s|%d|%s", to, params.NewsletterJID, params.ServerMessageID, params.Text))
	return f.nextID("nl-fwd"), nil
}

func (f *fakeClient) CreateNewsletter(_ context.Context, params model.CreateNewsletterParams) (model.NewsletterMetadata, error) {
	f.record("CreateNewsletter|" + params.Name)
	var desc *string
	if params.Description != "" {
		d := params.Description
		desc = &d
	}
	role := "owner"
	return model.NewsletterMetadata{
		JID:              "120363000000000001@newsletter",
		Name:             params.Name,
		Description:      desc,
		SubscribersCount: 1,
		Verified:         false,
		Role:             &role,
		Muted:            false,
	}, nil
}

func (f *fakeClient) GetNewsletterMetadata(_ context.Context, jid string) (model.NewsletterMetadata, error) {
	f.record("GetNewsletterMetadata|" + jid)
	if v, ok := f.getExt(extNewsletterMeta).(model.NewsletterMetadata); ok {
		return v, nil
	}
	role := "subscriber"
	return model.NewsletterMetadata{
		JID:              jid,
		Name:             "Fake Channel",
		SubscribersCount: 42,
		Verified:         true,
		Role:             &role,
		Muted:            false,
	}, nil
}

func (f *fakeClient) GetNewsletterMetadataByInvite(_ context.Context, code string) (model.NewsletterMetadata, error) {
	f.record("GetNewsletterMetadataByInvite|" + code)
	if code == "bad-invite" {
		return model.NewsletterMetadata{}, &model.BadRequestError{Message: "invalid invite code"}
	}
	c := code
	return model.NewsletterMetadata{
		JID:              "120363000000000099@newsletter",
		Name:             "Invited Channel",
		SubscribersCount: 10,
		InviteCode:       &c,
	}, nil
}

func (f *fakeClient) ListSubscribedNewsletters(_ context.Context) ([]model.NewsletterMetadata, error) {
	f.record("ListSubscribedNewsletters")
	if v, ok := f.getExt(extNewsletterList).([]model.NewsletterMetadata); ok {
		return v, nil
	}
	role := "subscriber"
	return []model.NewsletterMetadata{
		{
			JID:              "120363000000000000@newsletter",
			Name:             "Daily Updates",
			SubscribersCount: 100,
			Role:             &role,
		},
	}, nil
}

func (f *fakeClient) JoinNewsletter(_ context.Context, jid string) (model.NewsletterMetadata, error) {
	f.record("JoinNewsletter|" + jid)
	role := "subscriber"
	return model.NewsletterMetadata{
		JID:              jid,
		Name:             "Joined Channel",
		SubscribersCount: 11,
		Role:             &role,
	}, nil
}

func (f *fakeClient) LeaveNewsletter(_ context.Context, jid string) error {
	f.record("LeaveNewsletter|" + jid)
	return nil
}

func (f *fakeClient) DeleteNewsletter(_ context.Context, jid string) error {
	f.record("DeleteNewsletter|" + jid)
	return nil
}

func (f *fakeClient) ChangeNewsletterOwner(_ context.Context, jid, userJID string) error {
	f.record("ChangeNewsletterOwner|" + jid + "|" + userJID)
	return nil
}

func (f *fakeClient) DemoteNewsletterAdmin(_ context.Context, jid, userJID string) error {
	f.record("DemoteNewsletterAdmin|" + jid + "|" + userJID)
	return nil
}

func (f *fakeClient) GetNewsletterAdminInfo(_ context.Context, jid string) (model.NewsletterAdminInfo, error) {
	f.record("GetNewsletterAdminInfo|" + jid)
	if v, ok := f.getExt(extNewsletterAdminInfo).(model.NewsletterAdminInfo); ok {
		return v, nil
	}
	cnt := uint32(2)
	enabled := true
	return model.NewsletterAdminInfo{
		AdminCount:           &cnt,
		AdminProfilesEnabled: &enabled,
	}, nil
}

func (f *fakeClient) GetNewsletterFollowers(_ context.Context, jid string, limit uint32) ([]model.NewsletterFollower, error) {
	f.record(fmt.Sprintf("GetNewsletterFollowers|%s|%d", jid, limit))
	if v, ok := f.getExt(extNewsletterFollowers).([]model.NewsletterFollower); ok {
		return v, nil
	}
	role := "subscriber"
	name := "Alice"
	return []model.NewsletterFollower{
		{
			JID:         "111111@lid",
			DisplayName: &name,
			Role:        &role,
		},
	}, nil
}

func (f *fakeClient) SetNewsletterMute(_ context.Context, jid string, muted bool) error {
	f.record("SetNewsletterMute|" + jid + "|" + strconv.FormatBool(muted))
	return nil
}

func (f *fakeClient) ListNewsletterMessages(_ context.Context, jid string, count uint32, before *uint64) ([]model.NewsletterMessageItem, error) {
	b := "nil"
	if before != nil {
		b = strconv.FormatUint(*before, 10)
	}
	f.record(fmt.Sprintf("ListNewsletterMessages|%s|%d|%s", jid, count, b))
	if v, ok := f.getExt(extNewsletterMessages).([]model.NewsletterMessageItem); ok {
		return v, nil
	}
	text := "Hello followers"
	views := uint64(25)
	return []model.NewsletterMessageItem{
		{
			MessageID: "NL-MSG-1",
			ServerID:  101,
			Timestamp: 1700000000,
			Text:      &text,
			Views:     &views,
			Reactions: []model.NewsletterReaction{{Emoji: "+1", Count: 3}},
		},
	}, nil
}

func (f *fakeClient) ReactToNewsletterPost(_ context.Context, jid string, serverID uint64, emoji string) error {
	f.record(fmt.Sprintf("ReactToNewsletterPost|%s|%d|%s", jid, serverID, emoji))
	return nil
}

func (f *fakeClient) PostTextStatus(_ context.Context, text string, bgARGB uint32, font int32) (model.StatusPostResult, error) {
	f.record(fmt.Sprintf("PostTextStatus|%s|%08x|%d", text, bgARGB, font))
	recips := 3
	if v, ok := f.getExt(extStatusRecipients).(int); ok {
		recips = v
	}
	return model.StatusPostResult{
		MessageID:  f.nextID("st-text"),
		Recipients: recips,
	}, nil
}

func (f *fakeClient) PostImageStatus(_ context.Context, payload model.ImageStatusPayload) (model.StatusPostResult, error) {
	capStr := ""
	if payload.Caption != nil {
		capStr = *payload.Caption
	}
	f.record(fmt.Sprintf("PostImageStatus|%d|%s|%s", len(payload.Data), payload.Mimetype, capStr))
	recips := 3
	if v, ok := f.getExt(extStatusRecipients).(int); ok {
		recips = v
	}
	return model.StatusPostResult{
		MessageID:  f.nextID("st-img"),
		Recipients: recips,
	}, nil
}

func (f *fakeClient) SendStatusReaction(_ context.Context, ownerJID, messageID, reaction string) error {
	f.record("SendStatusReaction|" + ownerJID + "|" + messageID + "|" + reaction)
	return nil
}

func (f *fakeClient) RevokeStatus(_ context.Context, messageID string) error {
	f.record("RevokeStatus|" + messageID)
	return nil
}
