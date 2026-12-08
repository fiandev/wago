package httpapi

import (
	"context"
	"fmt"
	"strings"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/wa"
)

var (
	_ wa.GroupsClient      = (*fakeClient)(nil)
	_ wa.CommunitiesClient = (*fakeClient)(nil)
)

const (
	extGroupsKey      = "groups"
	extGroupCachedKey = "group_cached"
	extGroupPhotoKey  = "group_photo"
	extInviteInfoKey  = "invite_info"
	extCommunitiesKey = "communities"
	extSubgroupsKey   = "subgroups"
)

func (f *fakeClient) ListGroups(_ context.Context) ([]model.GroupInfo, error) {
	f.record("ListGroups")
	if v, ok := f.getExt(extGroupsKey).([]model.GroupInfo); ok {
		return v, nil
	}
	phone := "559999999999@s.whatsapp.net"
	return []model.GroupInfo{
		{
			JID:            "120363000000000001@g.us",
			Subject:        "Test Group",
			AddressingMode: "Pn",
			Participants: []model.GroupParticipant{
				{
					JID:         phone,
					PhoneNumber: &phone,
					Role:        model.ParticipantRoleAdmin,
				},
			},
		},
	}, nil
}

func (f *fakeClient) GetGroup(_ context.Context, groupJID string) (model.GroupInfo, error) {
	f.record("GetGroup|" + groupJID)
	if v, ok := f.getExt(extGroupsKey).([]model.GroupInfo); ok {
		for _, g := range v {
			if g.JID == groupJID {
				return g, nil
			}
		}
		return model.GroupInfo{}, &model.NotFoundError{Kind: "Group", ID: groupJID}
	}
	phone := "559999999999@s.whatsapp.net"
	return model.GroupInfo{
		JID:            groupJID,
		Subject:        "Test Group",
		AddressingMode: "Pn",
		Participants: []model.GroupParticipant{
			{
				JID:         phone,
				PhoneNumber: &phone,
				Role:        model.ParticipantRoleAdmin,
			},
		},
	}, nil
}

func (f *fakeClient) GetGroupInfo(_ context.Context, groupJID string) (model.GroupInfoCached, error) {
	f.record("GetGroupInfo|" + groupJID)
	if v, ok := f.getExt(extGroupCachedKey).(model.GroupInfoCached); ok {
		return v, nil
	}
	subj := "Test Group"
	desc := "Group description"
	creator := "559999999999@s.whatsapp.net"
	created := int64(1700000000)
	exp := int32(86400)
	return model.GroupInfoCached{
		Participants: []model.GroupParticipant{
			{
				JID:         creator,
				PhoneNumber: &creator,
				Role:        model.ParticipantRoleSuperAdmin,
			},
		},
		AddressingMode:      "Pn",
		Subject:             &subj,
		Description:         &desc,
		Creator:             &creator,
		CreationTime:        &created,
		IsAnnounce:          true,
		IsLocked:            false,
		EphemeralExpiration: &exp,
		MembershipApproval:  true,
	}, nil
}

func (f *fakeClient) CreateGroup(_ context.Context, params model.CreateGroupParams) (string, error) {
	f.record("CreateGroup|" + params.Name + "|" + strings.Join(params.Participants, ","))
	if params.MemberLinkMode != nil {
		return "", &model.DeferredError{
			Feature: "member_link_mode",
			Reason:  "whatsmeow ReqCreateGroup does not expose member_link_mode",
		}
	}
	return "120363000000000099@g.us", nil
}

func (f *fakeClient) SetGroupSubject(_ context.Context, groupJID, subject string) error {
	f.record("SetGroupSubject|" + groupJID + "|" + subject)
	return nil
}

func (f *fakeClient) SetGroupDescription(_ context.Context, groupJID string, description, prevID *string) error {
	descVal := "<nil>"
	if description != nil {
		descVal = *description
	}
	prevVal := "<nil>"
	if prevID != nil {
		prevVal = *prevID
	}
	f.record("SetGroupDescription|" + groupJID + "|" + descVal + "|" + prevVal)
	return nil
}

func (f *fakeClient) LeaveGroup(_ context.Context, groupJID string) error {
	f.record("LeaveGroup|" + groupJID)
	return nil
}

func (f *fakeClient) AddParticipants(_ context.Context, groupJID string, participants []string) ([]model.ParticipantChangeResult, error) {
	f.record("AddParticipants|" + groupJID + "|" + strings.Join(participants, ","))
	out := make([]model.ParticipantChangeResult, 0, len(participants))
	for _, p := range participants {
		out = append(out, model.ParticipantChangeResult{JID: p, Status: "ok"})
	}
	return out, nil
}

func (f *fakeClient) RemoveParticipants(_ context.Context, groupJID string, participants []string) ([]model.ParticipantChangeResult, error) {
	f.record("RemoveParticipants|" + groupJID + "|" + strings.Join(participants, ","))
	out := make([]model.ParticipantChangeResult, 0, len(participants))
	for _, p := range participants {
		out = append(out, model.ParticipantChangeResult{JID: p, Status: "ok"})
	}
	return out, nil
}

func (f *fakeClient) PromoteParticipants(_ context.Context, groupJID string, participants []string) error {
	f.record("PromoteParticipants|" + groupJID + "|" + strings.Join(participants, ","))
	return nil
}

func (f *fakeClient) DemoteParticipants(_ context.Context, groupJID string, participants []string) error {
	f.record("DemoteParticipants|" + groupJID + "|" + strings.Join(participants, ","))
	return nil
}

func (f *fakeClient) GetInviteLink(_ context.Context, groupJID string, reset bool) (string, error) {
	f.record(fmt.Sprintf("GetInviteLink|%s|%v", groupJID, reset))
	if reset {
		return "https://chat.whatsapp.com/ResetCode999", nil
	}
	return "https://chat.whatsapp.com/InviteCode123", nil
}

func (f *fakeClient) SetGroupSettings(_ context.Context, groupJID string, settings model.SetGroupSettingsParams) error {
	f.record("SetGroupSettings|" + groupJID)
	if settings.MemberLinkMode != nil {
		return &model.DeferredError{
			Feature: "member_link_mode",
			Reason:  "whatsmeow has no public MEX group property update API",
		}
	}
	return nil
}

func (f *fakeClient) SetGroupPhoto(_ context.Context, groupJID string, jpeg []byte) error {
	f.record(fmt.Sprintf("SetGroupPhoto|%s|%d", groupJID, len(jpeg)))
	f.setExt(extGroupPhotoKey, append([]byte(nil), jpeg...))
	return nil
}

func (f *fakeClient) JoinGroup(_ context.Context, code string) (model.JoinGroupResponse, error) {
	f.record("JoinGroup|" + code)
	return model.JoinGroupResponse{
		GroupJID:        "120363000000000077@g.us",
		PendingApproval: false,
	}, nil
}

func (f *fakeClient) GetInviteInfo(_ context.Context, code string) (model.InviteInfoResponse, error) {
	f.record("GetInviteInfo|" + code)
	if v, ok := f.getExt(extInviteInfoKey).(model.InviteInfoResponse); ok {
		return v, nil
	}
	subj := "Invited Group"
	creator := "559999999999@s.whatsapp.net"
	ts := int64(1700000000)
	return model.InviteInfoResponse{
		GroupJID:     "120363000000000077@g.us",
		Subject:      &subj,
		Participants: 5,
		Creator:      &creator,
		CreatedAt:    &ts,
	}, nil
}

func (f *fakeClient) ListCommunities(_ context.Context) ([]model.CommunitySummary, error) {
	f.record("ListCommunities")
	if v, ok := f.getExt(extCommunitiesKey).([]model.CommunitySummary); ok {
		return v, nil
	}
	desc := "Community description"
	return []model.CommunitySummary{
		{
			JID:          "120363000000000200@g.us",
			Name:         "Alpha Community",
			Description:  &desc,
			Participants: 12,
		},
	}, nil
}

func (f *fakeClient) CreateCommunity(_ context.Context, name string, description *string) (string, error) {
	descVal := "<nil>"
	if description != nil {
		descVal = *description
	}
	f.record("CreateCommunity|" + name + "|" + descVal)
	return "120363000000000201@g.us", nil
}

func (f *fakeClient) ListSubgroups(_ context.Context, communityJID string) ([]model.CommunitySubgroupItem, error) {
	f.record("ListSubgroups|" + communityJID)
	if v, ok := f.getExt(extSubgroupsKey).([]model.CommunitySubgroupItem); ok {
		return v, nil
	}
	return []model.CommunitySubgroupItem{
		{
			JID:          "120363000000000202@g.us",
			Subject:      "Announcements",
			Participants: nil,
			Announcement: true,
			GeneralChat:  false,
		},
	}, nil
}
