package wa

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"

	"github.com/fiandev/wago/internal/model"
)

// GroupsClient defines the WhatsApp group management operations backed by a live session.
type GroupsClient interface {
	ListGroups(ctx context.Context) ([]model.GroupInfo, error)
	GetGroup(ctx context.Context, groupJID string) (model.GroupInfo, error)
	GetGroupInfo(ctx context.Context, groupJID string) (model.GroupInfoCached, error)
	CreateGroup(ctx context.Context, params model.CreateGroupParams) (string, error)
	SetGroupSubject(ctx context.Context, groupJID, subject string) error
	SetGroupDescription(ctx context.Context, groupJID string, description, prevID *string) error
	LeaveGroup(ctx context.Context, groupJID string) error
	AddParticipants(ctx context.Context, groupJID string, participants []string) ([]model.ParticipantChangeResult, error)
	RemoveParticipants(ctx context.Context, groupJID string, participants []string) ([]model.ParticipantChangeResult, error)
	PromoteParticipants(ctx context.Context, groupJID string, participants []string) error
	DemoteParticipants(ctx context.Context, groupJID string, participants []string) error
	GetInviteLink(ctx context.Context, groupJID string, reset bool) (string, error)
	SetGroupSettings(ctx context.Context, groupJID string, settings model.SetGroupSettingsParams) error
	SetGroupPhoto(ctx context.Context, groupJID string, jpeg []byte) error
	JoinGroup(ctx context.Context, code string) (model.JoinGroupResponse, error)
	GetInviteInfo(ctx context.Context, code string) (model.InviteInfoResponse, error)
}

var _ GroupsClient = (*whatsmeowClient)(nil)

func (w *whatsmeowClient) ListGroups(ctx context.Context) ([]model.GroupInfo, error) {
	joined, err := w.client.GetJoinedGroups(ctx)
	if err != nil {
		return nil, fmt.Errorf("list joined groups: %w", err)
	}
	out := make([]model.GroupInfo, 0, len(joined))
	for _, g := range joined {
		if g == nil {
			continue
		}
		out = append(out, toModelGroupInfo(g))
	}
	return out, nil
}

func (w *whatsmeowClient) GetGroup(ctx context.Context, groupJID string) (model.GroupInfo, error) {
	jid, err := types.ParseJID(groupJID)
	if err != nil {
		return model.GroupInfo{}, &model.InvalidJIDError{Raw: groupJID}
	}
	info, err := w.client.GetGroupInfo(ctx, jid)
	if err != nil {
		return model.GroupInfo{}, mapGroupError(groupJID, err)
	}
	return toModelGroupInfo(info), nil
}

func (w *whatsmeowClient) GetGroupInfo(ctx context.Context, groupJID string) (model.GroupInfoCached, error) {
	jid, err := types.ParseJID(groupJID)
	if err != nil {
		return model.GroupInfoCached{}, &model.InvalidJIDError{Raw: groupJID}
	}
	info, err := w.client.GetGroupInfo(ctx, jid)
	if err != nil {
		return model.GroupInfoCached{}, mapGroupError(groupJID, err)
	}
	participants := make([]model.GroupParticipant, 0, len(info.Participants))
	for _, p := range info.Participants {
		participants = append(participants, toModelParticipant(p, true))
	}
	var subject, desc, creator *string
	if info.Name != "" {
		s := info.Name
		subject = &s
	}
	if info.Topic != "" && !info.TopicDeleted {
		d := info.Topic
		desc = &d
	}
	if !info.OwnerJID.IsEmpty() {
		c := info.OwnerJID.String()
		creator = &c
	}
	var creationTime *int64
	if !info.GroupCreated.IsZero() {
		ts := info.GroupCreated.Unix()
		creationTime = &ts
	}
	var ephemeral *int32
	if info.IsEphemeral && info.DisappearingTimer > 0 {
		v := int32(info.DisappearingTimer)
		ephemeral = &v
	}
	return model.GroupInfoCached{
		Participants:        participants,
		AddressingMode:      mapAddressingMode(info.AddressingMode),
		Subject:             subject,
		Description:         desc,
		Creator:             creator,
		CreationTime:        creationTime,
		IsAnnounce:          info.IsAnnounce,
		IsLocked:            info.IsLocked,
		EphemeralExpiration: ephemeral,
		MembershipApproval:  info.IsJoinApprovalRequired,
	}, nil
}

func (w *whatsmeowClient) CreateGroup(ctx context.Context, params model.CreateGroupParams) (string, error) {
	if params.MemberLinkMode != nil {
		return "", &model.DeferredError{
			Feature: "member_link_mode",
			Reason:  "whatsmeow ReqCreateGroup does not expose member_link_mode",
		}
	}
	jids, err := parseParticipantJIDs(params.Participants)
	if err != nil {
		return "", err
	}
	req := whatsmeow.ReqCreateGroup{
		Name:         params.Name,
		Participants: jids,
	}
	if params.MembershipApprovalMode != nil {
		req.IsJoinApprovalRequired = *params.MembershipApprovalMode == "on"
	}
	if params.MemberAddMode != nil {
		switch *params.MemberAddMode {
		case string(types.GroupMemberAddModeAdmin):
			req.MemberAddMode = types.GroupMemberAddModeAdmin
		case string(types.GroupMemberAddModeAllMember):
			req.MemberAddMode = types.GroupMemberAddModeAllMember
		default:
			return "", &model.BadRequestError{Message: fmt.Sprintf("invalid member_add_mode: %s", *params.MemberAddMode)}
		}
	}
	info, err := w.client.CreateGroup(ctx, req)
	if err != nil {
		return "", mapGroupError("", err)
	}
	return info.JID.String(), nil
}

func (w *whatsmeowClient) SetGroupSubject(ctx context.Context, groupJID, subject string) error {
	jid, err := types.ParseJID(groupJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: groupJID}
	}
	if err := w.client.SetGroupName(ctx, jid, subject); err != nil {
		return mapGroupError(groupJID, err)
	}
	return nil
}

func (w *whatsmeowClient) SetGroupDescription(ctx context.Context, groupJID string, description, prevID *string) error {
	jid, err := types.ParseJID(groupJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: groupJID}
	}
	var prev, desc string
	if prevID != nil {
		prev = *prevID
	}
	if description != nil {
		desc = *description
	}
	if err := w.client.SetGroupTopic(ctx, jid, prev, "", desc); err != nil {
		return mapGroupError(groupJID, err)
	}
	return nil
}

func (w *whatsmeowClient) LeaveGroup(ctx context.Context, groupJID string) error {
	jid, err := types.ParseJID(groupJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: groupJID}
	}
	if err := w.client.LeaveGroup(ctx, jid); err != nil {
		return mapGroupError(groupJID, err)
	}
	return nil
}

func (w *whatsmeowClient) AddParticipants(ctx context.Context, groupJID string, participants []string) ([]model.ParticipantChangeResult, error) {
	return w.updateParticipants(ctx, groupJID, participants, whatsmeow.ParticipantChangeAdd)
}

func (w *whatsmeowClient) RemoveParticipants(ctx context.Context, groupJID string, participants []string) ([]model.ParticipantChangeResult, error) {
	return w.updateParticipants(ctx, groupJID, participants, whatsmeow.ParticipantChangeRemove)
}

func (w *whatsmeowClient) PromoteParticipants(ctx context.Context, groupJID string, participants []string) error {
	_, err := w.updateParticipants(ctx, groupJID, participants, whatsmeow.ParticipantChangePromote)
	return err
}

func (w *whatsmeowClient) DemoteParticipants(ctx context.Context, groupJID string, participants []string) error {
	_, err := w.updateParticipants(ctx, groupJID, participants, whatsmeow.ParticipantChangeDemote)
	return err
}

func (w *whatsmeowClient) updateParticipants(ctx context.Context, groupJID string, participants []string, action whatsmeow.ParticipantChange) ([]model.ParticipantChangeResult, error) {
	jid, err := types.ParseJID(groupJID)
	if err != nil {
		return nil, &model.InvalidJIDError{Raw: groupJID}
	}
	jids, err := parseParticipantJIDs(participants)
	if err != nil {
		return nil, err
	}
	res, err := w.client.UpdateGroupParticipants(ctx, jid, jids, action)
	if err != nil {
		return nil, mapGroupError(groupJID, err)
	}
	out := make([]model.ParticipantChangeResult, 0, len(res))
	for _, p := range res {
		status := "ok"
		if p.Error != 0 {
			status = strconv.Itoa(p.Error)
		}
		out = append(out, model.ParticipantChangeResult{
			JID:    p.JID.String(),
			Status: status,
		})
	}
	return out, nil
}

func (w *whatsmeowClient) GetInviteLink(ctx context.Context, groupJID string, reset bool) (string, error) {
	jid, err := types.ParseJID(groupJID)
	if err != nil {
		return "", &model.InvalidJIDError{Raw: groupJID}
	}
	link, err := w.client.GetGroupInviteLink(ctx, jid, reset)
	if err != nil {
		return "", mapGroupError(groupJID, err)
	}
	return link, nil
}

func (w *whatsmeowClient) SetGroupSettings(ctx context.Context, groupJID string, settings model.SetGroupSettingsParams) error {
	jid, err := types.ParseJID(groupJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: groupJID}
	}
	if settings.MemberLinkMode != nil {
		return &model.DeferredError{
			Feature: "member_link_mode",
			Reason:  "whatsmeow has no public MEX group property update API",
		}
	}
	if settings.MembershipApprovalMode != nil {
		if err := w.client.SetGroupJoinApprovalMode(ctx, jid, *settings.MembershipApprovalMode == "on"); err != nil {
			return mapGroupError(groupJID, err)
		}
	}
	if settings.MemberAddMode != nil {
		if err := w.client.SetGroupMemberAddMode(ctx, jid, types.GroupMemberAddMode(*settings.MemberAddMode)); err != nil {
			return mapGroupError(groupJID, err)
		}
	}
	if settings.Announce != nil {
		if err := w.client.SetGroupAnnounce(ctx, jid, *settings.Announce); err != nil {
			return mapGroupError(groupJID, err)
		}
	}
	if settings.Locked != nil {
		if err := w.client.SetGroupLocked(ctx, jid, *settings.Locked); err != nil {
			return mapGroupError(groupJID, err)
		}
	}
	return nil
}

func (w *whatsmeowClient) SetGroupPhoto(ctx context.Context, groupJID string, jpeg []byte) error {
	jid, err := types.ParseJID(groupJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: groupJID}
	}
	if _, err := w.client.SetGroupPhoto(ctx, jid, jpeg); err != nil {
		return mapGroupError(groupJID, err)
	}
	return nil
}

func (w *whatsmeowClient) JoinGroup(ctx context.Context, code string) (model.JoinGroupResponse, error) {
	jid, err := w.client.JoinGroupWithLink(ctx, code)
	if err != nil {
		return model.JoinGroupResponse{}, mapInviteError(err)
	}
	// whatsmeow JoinGroupWithLink returns the group JID for both immediate joins
	// and membership_approval_request responses without distinguishing them.
	return model.JoinGroupResponse{
		GroupJID:        jid.String(),
		PendingApproval: false,
	}, nil
}

func (w *whatsmeowClient) GetInviteInfo(ctx context.Context, code string) (model.InviteInfoResponse, error) {
	info, err := w.client.GetGroupInfoFromLink(ctx, code)
	if err != nil {
		return model.InviteInfoResponse{}, mapInviteError(err)
	}
	var subject, creator *string
	if info.Name != "" {
		s := info.Name
		subject = &s
	}
	if !info.OwnerJID.IsEmpty() {
		c := info.OwnerJID.String()
		creator = &c
	}
	var createdAt *int64
	if !info.GroupCreated.IsZero() {
		ts := info.GroupCreated.Unix()
		createdAt = &ts
	}
	count := len(info.Participants)
	if count == 0 && info.ParticipantCount > 0 {
		count = info.ParticipantCount
	}
	return model.InviteInfoResponse{
		GroupJID:     info.JID.String(),
		Subject:      subject,
		Participants: count,
		Creator:      creator,
		CreatedAt:    createdAt,
	}, nil
}

func toModelGroupInfo(g *types.GroupInfo) model.GroupInfo {
	participants := make([]model.GroupParticipant, 0, len(g.Participants))
	for _, p := range g.Participants {
		participants = append(participants, toModelParticipant(p, false))
	}
	return model.GroupInfo{
		JID:            g.JID.String(),
		Subject:        g.Name,
		Participants:   participants,
		AddressingMode: mapAddressingMode(g.AddressingMode),
	}
}

func toModelParticipant(p types.GroupParticipant, includeSuperAdmin bool) model.GroupParticipant {
	var phone *string
	if !p.PhoneNumber.IsEmpty() {
		s := p.PhoneNumber.String()
		phone = &s
	}
	role := model.ParticipantRoleMember
	if includeSuperAdmin && p.IsSuperAdmin {
		role = model.ParticipantRoleSuperAdmin
	} else if p.IsAdmin || p.IsSuperAdmin {
		role = model.ParticipantRoleAdmin
	}
	return model.GroupParticipant{
		JID:         p.JID.String(),
		PhoneNumber: phone,
		Role:        role,
	}
}

func mapAddressingMode(mode types.AddressingMode) string {
	switch mode {
	case types.AddressingModeLID:
		return "Lid"
	case types.AddressingModePN, "":
		return "Pn"
	default:
		return string(mode)
	}
}

func parseParticipantJIDs(raw []string) ([]types.JID, error) {
	out := make([]types.JID, 0, len(raw))
	for _, s := range raw {
		jid, err := types.ParseJID(s)
		if err != nil {
			return nil, &model.InvalidJIDError{Raw: s}
		}
		out = append(out, jid)
	}
	return out, nil
}

func mapGroupError(groupJID string, err error) error {
	switch {
	case errors.Is(err, whatsmeow.ErrGroupNotFound), errors.Is(err, whatsmeow.ErrIQNotFound):
		return &model.NotFoundError{Kind: "Group", ID: groupJID}
	case errors.Is(err, whatsmeow.ErrInvalidImageFormat),
		errors.Is(err, whatsmeow.ErrIQBadRequest),
		errors.Is(err, whatsmeow.ErrIQNotAcceptable):
		return &model.BadRequestError{Message: err.Error()}
	default:
		return err
	}
}

func mapInviteError(err error) error {
	switch {
	case errors.Is(err, whatsmeow.ErrInviteLinkInvalid),
		errors.Is(err, whatsmeow.ErrInviteLinkRevoked),
		errors.Is(err, whatsmeow.ErrIQBadRequest),
		errors.Is(err, whatsmeow.ErrIQNotAcceptable),
		errors.Is(err, whatsmeow.ErrIQGone),
		errors.Is(err, whatsmeow.ErrIQNotFound),
		errors.Is(err, whatsmeow.ErrIQNotAuthorized),
		errors.Is(err, whatsmeow.ErrIQForbidden),
		errors.Is(err, whatsmeow.ErrIQLocked):
		return &model.BadRequestError{Message: err.Error()}
	default:
		return &model.BadRequestError{Message: err.Error()}
	}
}
