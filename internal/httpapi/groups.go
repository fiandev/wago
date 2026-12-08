package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
)

// CreateGroupRequest is the body for create_group.
type CreateGroupRequest struct {
	Name                   string   `json:"name" required:"true" example:"My New Group"`
	Participants           []string `json:"participants" required:"true"`
	MembershipApprovalMode *string  `json:"membership_approval_mode,omitempty" enum:"off,on"`
	MemberAddMode          *string  `json:"member_add_mode,omitempty" enum:"admin_add,all_member_add"`
	MemberLinkMode         *string  `json:"member_link_mode,omitempty" enum:"admin_link,all_member_link"`
}

// ParticipantsRequest is the body for add/remove/promote/demote participants.
type ParticipantsRequest struct {
	Participants []string `json:"participants" required:"true"`
}

// SetSubjectRequest is the body for set_group_subject.
type SetSubjectRequest struct {
	Subject string `json:"subject" required:"true" example:"New Group Name"`
}

// SetDescriptionRequest is the body for set_group_description.
type SetDescriptionRequest struct {
	Description *string `json:"description,omitempty" example:"This is the group description"`
	PrevID      *string `json:"prev_id,omitempty"`
}

// SetGroupSettingsRequest is the body for set_group_settings.
type SetGroupSettingsRequest struct {
	MembershipApprovalMode *string `json:"membership_approval_mode,omitempty" enum:"off,on"`
	MemberAddMode          *string `json:"member_add_mode,omitempty" enum:"admin_add,all_member_add"`
	MemberLinkMode         *string `json:"member_link_mode,omitempty" enum:"admin_link,all_member_link"`
	Announce               *bool   `json:"announce,omitempty"`
	Locked                 *bool   `json:"locked,omitempty"`
}

// SetGroupPictureRequest is the body for set_group_picture.
type SetGroupPictureRequest struct {
	Image model.MediaData `json:"image" required:"true"`
}

// JoinGroupRequest is the body for join_group.
type JoinGroupRequest struct {
	Code string `json:"code" required:"true" example:"https://chat.whatsapp.com/AbCdEf123456"`
}

// registerGroupRoutes registers the groups routes.
func registerGroupRoutes(api huma.API, a *app.App) {
	sec := []map[string][]string{{"bearer_auth": {}}}
	const base = "/api/v1/sessions/{session_id}/groups"

	huma.Register(api, huma.Operation{
		OperationID: "list_groups", Method: http.MethodGet, Path: base,
		Tags: []string{"groups"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
	}) (*struct{ Body model.GroupListResponse }, error) {
		groups, err := a.ListGroups(ctx, in.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if groups == nil {
			groups = []model.GroupInfo{}
		}
		return &struct{ Body model.GroupListResponse }{
			Body: model.GroupListResponse{Groups: groups, Total: len(groups)},
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "create_group", Method: http.MethodPost, Path: base,
		Tags: []string{"groups"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      CreateGroupRequest
	}) (*struct{ Body model.CreateGroupResponse }, error) {
		groupJID, err := a.CreateGroup(ctx, in.SessionID, model.CreateGroupParams{
			Name:                   in.Body.Name,
			Participants:           in.Body.Participants,
			MembershipApprovalMode: in.Body.MembershipApprovalMode,
			MemberAddMode:          in.Body.MemberAddMode,
			MemberLinkMode:         in.Body.MemberLinkMode,
		})
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body model.CreateGroupResponse }{
			Body: model.CreateGroupResponse{GroupJID: groupJID},
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get_invite_info", Method: http.MethodGet, Path: base + "/invite/{code}",
		Tags: []string{"groups"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Code      string `path:"code"`
	}) (*struct{ Body model.InviteInfoResponse }, error) {
		info, err := a.GetInviteInfo(ctx, in.SessionID, in.Code)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body model.InviteInfoResponse }{Body: info}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "join_group", Method: http.MethodPost, Path: base + "/join",
		Tags: []string{"groups"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      JoinGroupRequest
	}) (*struct{ Body model.JoinGroupResponse }, error) {
		res, err := a.JoinGroup(ctx, in.SessionID, in.Body.Code)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body model.JoinGroupResponse }{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get_group", Method: http.MethodGet, Path: base + "/{group_jid}",
		Tags: []string{"groups"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		GroupJID  string `path:"group_jid"`
	}) (*struct{ Body model.GroupInfo }, error) {
		info, err := a.GetGroup(ctx, in.SessionID, in.GroupJID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body model.GroupInfo }{Body: info}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get_group_info", Method: http.MethodGet, Path: base + "/{group_jid}/info",
		Tags: []string{"groups"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		GroupJID  string `path:"group_jid"`
	}) (*struct{ Body model.GroupInfoCached }, error) {
		info, err := a.GetGroupInfo(ctx, in.SessionID, in.GroupJID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body model.GroupInfoCached }{Body: info}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "set_group_subject", Method: http.MethodPut, Path: base + "/{group_jid}/subject",
		Tags: []string{"groups"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		GroupJID  string `path:"group_jid"`
		Body      SetSubjectRequest
	}) (*successBody, error) {
		if err := a.SetGroupSubject(ctx, in.SessionID, in.GroupJID, in.Body.Subject); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "set_group_description", Method: http.MethodPut, Path: base + "/{group_jid}/description",
		Tags: []string{"groups"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		GroupJID  string `path:"group_jid"`
		Body      SetDescriptionRequest
	}) (*successBody, error) {
		if err := a.SetGroupDescription(ctx, in.SessionID, in.GroupJID, in.Body.Description, in.Body.PrevID); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "leave_group", Method: http.MethodPost, Path: base + "/{group_jid}/leave",
		Tags: []string{"groups"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		GroupJID  string `path:"group_jid"`
	}) (*successBody, error) {
		if err := a.LeaveGroup(ctx, in.SessionID, in.GroupJID); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "add_participants", Method: http.MethodPost, Path: base + "/{group_jid}/participants",
		Tags: []string{"groups"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		GroupJID  string `path:"group_jid"`
		Body      ParticipantsRequest
	}) (*struct{ Body model.ParticipantsResponse }, error) {
		res, err := a.AddParticipants(ctx, in.SessionID, in.GroupJID, in.Body.Participants)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if res == nil {
			res = []model.ParticipantChangeResult{}
		}
		return &struct{ Body model.ParticipantsResponse }{
			Body: model.ParticipantsResponse{Results: res},
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "remove_participants", Method: http.MethodDelete, Path: base + "/{group_jid}/participants",
		Tags: []string{"groups"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		GroupJID  string `path:"group_jid"`
		Body      ParticipantsRequest
	}) (*struct{ Body model.ParticipantsResponse }, error) {
		res, err := a.RemoveParticipants(ctx, in.SessionID, in.GroupJID, in.Body.Participants)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if res == nil {
			res = []model.ParticipantChangeResult{}
		}
		return &struct{ Body model.ParticipantsResponse }{
			Body: model.ParticipantsResponse{Results: res},
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "promote_participants", Method: http.MethodPost, Path: base + "/{group_jid}/admins",
		Tags: []string{"groups"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		GroupJID  string `path:"group_jid"`
		Body      ParticipantsRequest
	}) (*successBody, error) {
		if err := a.PromoteParticipants(ctx, in.SessionID, in.GroupJID, in.Body.Participants); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "demote_participants", Method: http.MethodDelete, Path: base + "/{group_jid}/admins",
		Tags: []string{"groups"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		GroupJID  string `path:"group_jid"`
		Body      ParticipantsRequest
	}) (*successBody, error) {
		if err := a.DemoteParticipants(ctx, in.SessionID, in.GroupJID, in.Body.Participants); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get_invite_link", Method: http.MethodGet, Path: base + "/{group_jid}/invite-link",
		Tags: []string{"groups"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		GroupJID  string `path:"group_jid"`
		Reset     bool   `query:"reset"`
	}) (*struct{ Body model.InviteLinkResponse }, error) {
		link, err := a.GetInviteLink(ctx, in.SessionID, in.GroupJID, in.Reset)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body model.InviteLinkResponse }{
			Body: model.InviteLinkResponse{InviteLink: link},
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "set_group_settings", Method: http.MethodPut, Path: base + "/{group_jid}/settings",
		Tags: []string{"groups"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		GroupJID  string `path:"group_jid"`
		Body      SetGroupSettingsRequest
	}) (*successBody, error) {
		err := a.SetGroupSettings(ctx, in.SessionID, in.GroupJID, model.SetGroupSettingsParams{
			MembershipApprovalMode: in.Body.MembershipApprovalMode,
			MemberAddMode:          in.Body.MemberAddMode,
			MemberLinkMode:         in.Body.MemberLinkMode,
			Announce:               in.Body.Announce,
			Locked:                 in.Body.Locked,
		})
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "set_group_picture", Method: http.MethodPut, Path: base + "/{group_jid}/picture",
		Tags: []string{"groups"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		GroupJID  string `path:"group_jid"`
		Body      SetGroupPictureRequest
	}) (*successBody, error) {
		if err := a.SetGroupPicture(ctx, in.SessionID, in.GroupJID, in.Body.Image); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})
}
