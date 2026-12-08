package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
)

// SendNewsletterAdminInviteRequest matches the OpenAPI SendNewsletterAdminInviteRequest schema.
type SendNewsletterAdminInviteRequest struct {
	To               string  `json:"to" required:"true" example:"559999999999@s.whatsapp.net"`
	NewsletterJID    string  `json:"newsletter_jid" required:"true"`
	NewsletterName   string  `json:"newsletter_name" required:"true"`
	Caption          *string `json:"caption,omitempty"`
	InviteExpiration *int64  `json:"invite_expiration,omitempty"`
	ReplyTo          *string `json:"reply_to,omitempty"`
	SendAt           *string `json:"send_at,omitempty"`
}

// SendNewsletterFollowerInviteRequest matches the OpenAPI SendNewsletterFollowerInviteRequest schema.
type SendNewsletterFollowerInviteRequest struct {
	To             string  `json:"to" required:"true" example:"559999999999@s.whatsapp.net"`
	NewsletterJID  string  `json:"newsletter_jid" required:"true"`
	NewsletterName string  `json:"newsletter_name" required:"true"`
	Caption        *string `json:"caption,omitempty"`
	ReplyTo        *string `json:"reply_to,omitempty"`
	SendAt         *string `json:"send_at,omitempty"`
}

// SendNewsletterForwardRequest matches the OpenAPI SendNewsletterForwardRequest schema.
type SendNewsletterForwardRequest struct {
	To              string  `json:"to" required:"true" example:"559999999999@s.whatsapp.net"`
	Text            string  `json:"text" required:"true"`
	NewsletterJID   string  `json:"newsletter_jid" required:"true"`
	ServerMessageID int32   `json:"server_message_id" required:"true"`
	NewsletterName  *string `json:"newsletter_name,omitempty"`
	ContentType     *string `json:"content_type,omitempty"`
	SendAt          *string `json:"send_at,omitempty"`
}

// CreateNewsletterRequest matches the OpenAPI CreateNewsletterRequest schema.
type CreateNewsletterRequest struct {
	Name        string  `json:"name" required:"true"`
	Description *string `json:"description,omitempty"`
	PictureB64  *string `json:"picture_b64,omitempty"`
}

// ChangeOwnerRequest matches the OpenAPI ChangeOwnerRequest schema.
type ChangeOwnerRequest struct {
	User string `json:"user" required:"true" example:"559999999999@s.whatsapp.net"`
}

// MuteNewsletterRequest matches the OpenAPI MuteRequest schema.
type MuteNewsletterRequest struct {
	Muted bool `json:"muted" required:"true"`
}

// NewsletterMuteResponse is returned by set_mute.
type NewsletterMuteResponse struct {
	Success bool `json:"success"`
	Muted   bool `json:"muted"`
}

// NewsletterReactRequest matches the OpenAPI NewsletterReactRequest schema.
type NewsletterReactRequest struct {
	Emoji string `json:"emoji" required:"true"`
}

// NewsletterMetadataResponse matches the OpenAPI NewsletterMetadataResponse schema.
type NewsletterMetadataResponse struct {
	Metadata model.NewsletterMetadata `json:"metadata"`
}

// NewsletterListResponse matches the OpenAPI NewsletterListResponse schema.
type NewsletterListResponse struct {
	Newsletters []model.NewsletterMetadata `json:"newsletters"`
}

// NewsletterAdminInfoResponse matches the OpenAPI NewsletterAdminInfoResponse schema.
type NewsletterAdminInfoResponse struct {
	AdminInfo model.NewsletterAdminInfo `json:"admin_info"`
}

// NewsletterFollowersResponse matches the OpenAPI NewsletterFollowersResponse schema.
type NewsletterFollowersResponse struct {
	Followers []model.NewsletterFollower `json:"followers"`
}

// NewsletterMessagesResponse matches the OpenAPI NewsletterMessagesResponse schema.
type NewsletterMessagesResponse struct {
	Messages []model.NewsletterMessageItem `json:"messages"`
}

// registerNewsletterRoutes registers the newsletter routes.
func registerNewsletterRoutes(api huma.API, a *app.App) {
	sec := []map[string][]string{{"bearer_auth": {}}}
	const msgBase = "/api/v1/sessions/{session_id}/messages"
	const nlBase = "/api/v1/sessions/{session_id}/newsletters"

	registerSendDispatch(api, a, "newsletter-admin-invite", func(ctx context.Context, sid string, b SendNewsletterAdminInviteRequest) (model.SendResponse, error) {
		return a.SendNewsletterAdminInvite(ctx, sid, b.To, model.SendNewsletterAdminInviteParams{
			NewsletterJID:    b.NewsletterJID,
			NewsletterName:   b.NewsletterName,
			Caption:          b.Caption,
			InviteExpiration: b.InviteExpiration,
			ReplyTo:          b.ReplyTo,
		})
	})
	registerSendDispatch(api, a, "newsletter-follower-invite", func(ctx context.Context, sid string, b SendNewsletterFollowerInviteRequest) (model.SendResponse, error) {
		return a.SendNewsletterFollowerInvite(ctx, sid, b.To, model.SendNewsletterFollowerInviteParams{
			NewsletterJID:  b.NewsletterJID,
			NewsletterName: b.NewsletterName,
			Caption:        b.Caption,
			ReplyTo:        b.ReplyTo,
		})
	})
	registerSendDispatch(api, a, "newsletter-forward", func(ctx context.Context, sid string, b SendNewsletterForwardRequest) (model.SendResponse, error) {
		return a.SendNewsletterForward(ctx, sid, b.To, model.SendNewsletterForwardParams{
			Text:            b.Text,
			NewsletterJID:   b.NewsletterJID,
			ServerMessageID: b.ServerMessageID,
			NewsletterName:  b.NewsletterName,
			ContentType:     b.ContentType,
		})
	})

	// 1. POST /api/v1/sessions/{session_id}/messages/newsletter-admin-invite
	huma.Register(api, huma.Operation{
		OperationID: "send_newsletter_admin_invite",
		Method:      http.MethodPost,
		Path:        msgBase + "/newsletter-admin-invite",
		Tags:        []string{"newsletter"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      SendNewsletterAdminInviteRequest
	}) (*struct{ Body model.SendResponse }, error) {
		if sched, err := a.MaybeSchedule(ctx, in.SessionID, "newsletter-admin-invite", in.Body.SendAt, in.Body); err != nil {
			return nil, MapError(a.Logger, err)
		} else if sched != nil {
			return &struct{ Body model.SendResponse }{Body: *sched}, nil
		}
		resp, err := a.SendNewsletterAdminInvite(ctx, in.SessionID, in.Body.To, model.SendNewsletterAdminInviteParams{
			NewsletterJID:    in.Body.NewsletterJID,
			NewsletterName:   in.Body.NewsletterName,
			Caption:          in.Body.Caption,
			InviteExpiration: in.Body.InviteExpiration,
			ReplyTo:          in.Body.ReplyTo,
		})
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body model.SendResponse }{Body: resp}, nil
	})

	// 2. POST /api/v1/sessions/{session_id}/messages/newsletter-follower-invite
	huma.Register(api, huma.Operation{
		OperationID: "send_newsletter_follower_invite",
		Method:      http.MethodPost,
		Path:        msgBase + "/newsletter-follower-invite",
		Tags:        []string{"newsletter"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      SendNewsletterFollowerInviteRequest
	}) (*struct{ Body model.SendResponse }, error) {
		if sched, err := a.MaybeSchedule(ctx, in.SessionID, "newsletter-follower-invite", in.Body.SendAt, in.Body); err != nil {
			return nil, MapError(a.Logger, err)
		} else if sched != nil {
			return &struct{ Body model.SendResponse }{Body: *sched}, nil
		}
		resp, err := a.SendNewsletterFollowerInvite(ctx, in.SessionID, in.Body.To, model.SendNewsletterFollowerInviteParams{
			NewsletterJID:  in.Body.NewsletterJID,
			NewsletterName: in.Body.NewsletterName,
			Caption:        in.Body.Caption,
			ReplyTo:        in.Body.ReplyTo,
		})
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body model.SendResponse }{Body: resp}, nil
	})

	// 3. POST /api/v1/sessions/{session_id}/messages/newsletter-forward
	huma.Register(api, huma.Operation{
		OperationID: "send_newsletter_forward",
		Method:      http.MethodPost,
		Path:        msgBase + "/newsletter-forward",
		Tags:        []string{"newsletter"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      SendNewsletterForwardRequest
	}) (*struct{ Body model.SendResponse }, error) {
		if sched, err := a.MaybeSchedule(ctx, in.SessionID, "newsletter-forward", in.Body.SendAt, in.Body); err != nil {
			return nil, MapError(a.Logger, err)
		} else if sched != nil {
			return &struct{ Body model.SendResponse }{Body: *sched}, nil
		}
		resp, err := a.SendNewsletterForward(ctx, in.SessionID, in.Body.To, model.SendNewsletterForwardParams{
			Text:            in.Body.Text,
			NewsletterJID:   in.Body.NewsletterJID,
			ServerMessageID: in.Body.ServerMessageID,
			NewsletterName:  in.Body.NewsletterName,
			ContentType:     in.Body.ContentType,
		})
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body model.SendResponse }{Body: resp}, nil
	})

	// 4. GET /api/v1/sessions/{session_id}/newsletters/subscribed
	huma.Register(api, huma.Operation{
		OperationID: "list_subscribed",
		Method:      http.MethodGet,
		Path:        nlBase + "/subscribed",
		Tags:        []string{"newsletter"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
	}) (*struct{ Body NewsletterListResponse }, error) {
		list, err := a.ListSubscribedNewsletters(ctx, in.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if list == nil {
			list = []model.NewsletterMetadata{}
		}
		return &struct{ Body NewsletterListResponse }{Body: NewsletterListResponse{Newsletters: list}}, nil
	})

	// 5. GET /api/v1/sessions/{session_id}/newsletters/invite/{code}
	huma.Register(api, huma.Operation{
		OperationID: "get_metadata_by_invite",
		Method:      http.MethodGet,
		Path:        nlBase + "/invite/{code}",
		Tags:        []string{"newsletter"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Code      string `path:"code"`
	}) (*struct{ Body NewsletterMetadataResponse }, error) {
		meta, err := a.GetNewsletterMetadataByInvite(ctx, in.SessionID, in.Code)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body NewsletterMetadataResponse }{Body: NewsletterMetadataResponse{Metadata: meta}}, nil
	})

	// 6. POST /api/v1/sessions/{session_id}/newsletters
	huma.Register(api, huma.Operation{
		OperationID: "create_newsletter",
		Method:      http.MethodPost,
		Path:        nlBase,
		Tags:        []string{"newsletter"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      CreateNewsletterRequest
	}) (*struct{ Body NewsletterMetadataResponse }, error) {
		meta, err := a.CreateNewsletter(ctx, in.SessionID, in.Body.Name, in.Body.Description, in.Body.PictureB64)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body NewsletterMetadataResponse }{Body: NewsletterMetadataResponse{Metadata: meta}}, nil
	})

	// 7. GET /api/v1/sessions/{session_id}/newsletters/{jid}/metadata
	huma.Register(api, huma.Operation{
		OperationID: "get_metadata",
		Method:      http.MethodGet,
		Path:        nlBase + "/{jid}/metadata",
		Tags:        []string{"newsletter"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
	}) (*struct{ Body NewsletterMetadataResponse }, error) {
		meta, err := a.GetNewsletterMetadata(ctx, in.SessionID, in.JID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body NewsletterMetadataResponse }{Body: NewsletterMetadataResponse{Metadata: meta}}, nil
	})

	// 8. POST /api/v1/sessions/{session_id}/newsletters/{jid}/join
	huma.Register(api, huma.Operation{
		OperationID: "join_newsletter",
		Method:      http.MethodPost,
		Path:        nlBase + "/{jid}/join",
		Tags:        []string{"newsletter"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
	}) (*struct{ Body NewsletterMetadataResponse }, error) {
		meta, err := a.JoinNewsletter(ctx, in.SessionID, in.JID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body NewsletterMetadataResponse }{Body: NewsletterMetadataResponse{Metadata: meta}}, nil
	})

	// 9. POST /api/v1/sessions/{session_id}/newsletters/{jid}/leave
	huma.Register(api, huma.Operation{
		OperationID: "leave_newsletter",
		Method:      http.MethodPost,
		Path:        nlBase + "/{jid}/leave",
		Tags:        []string{"newsletter"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
	}) (*successBody, error) {
		if err := a.LeaveNewsletter(ctx, in.SessionID, in.JID); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})

	// 10. DELETE /api/v1/sessions/{session_id}/newsletters/{jid}
	huma.Register(api, huma.Operation{
		OperationID: "delete_newsletter",
		Method:      http.MethodDelete,
		Path:        nlBase + "/{jid}",
		Tags:        []string{"newsletter"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
	}) (*successBody, error) {
		if err := a.DeleteNewsletter(ctx, in.SessionID, in.JID); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})

	// 11. POST /api/v1/sessions/{session_id}/newsletters/{jid}/change-owner
	huma.Register(api, huma.Operation{
		OperationID: "change_owner",
		Method:      http.MethodPost,
		Path:        nlBase + "/{jid}/change-owner",
		Tags:        []string{"newsletter"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
		Body      ChangeOwnerRequest
	}) (*successBody, error) {
		if err := a.ChangeNewsletterOwner(ctx, in.SessionID, in.JID, in.Body.User); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})

	// 12. POST /api/v1/sessions/{session_id}/newsletters/{jid}/demote
	huma.Register(api, huma.Operation{
		OperationID: "demote_admin",
		Method:      http.MethodPost,
		Path:        nlBase + "/{jid}/demote",
		Tags:        []string{"newsletter"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
		Body      ChangeOwnerRequest
	}) (*successBody, error) {
		if err := a.DemoteNewsletterAdmin(ctx, in.SessionID, in.JID, in.Body.User); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})

	// 13. GET /api/v1/sessions/{session_id}/newsletters/{jid}/admin-info
	huma.Register(api, huma.Operation{
		OperationID: "get_admin_info",
		Method:      http.MethodGet,
		Path:        nlBase + "/{jid}/admin-info",
		Tags:        []string{"newsletter"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
	}) (*struct{ Body NewsletterAdminInfoResponse }, error) {
		info, err := a.GetNewsletterAdminInfo(ctx, in.SessionID, in.JID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body NewsletterAdminInfoResponse }{Body: NewsletterAdminInfoResponse{AdminInfo: info}}, nil
	})

	// 14. GET /api/v1/sessions/{session_id}/newsletters/{jid}/followers
	huma.Register(api, huma.Operation{
		OperationID: "get_followers",
		Method:      http.MethodGet,
		Path:        nlBase + "/{jid}/followers",
		Tags:        []string{"newsletter"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
		Limit     uint32 `query:"limit"`
	}) (*struct{ Body NewsletterFollowersResponse }, error) {
		var limitPtr *uint32
		if in.Limit > 0 {
			limitPtr = &in.Limit
		}
		followers, err := a.GetNewsletterFollowers(ctx, in.SessionID, in.JID, limitPtr)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if followers == nil {
			followers = []model.NewsletterFollower{}
		}
		return &struct{ Body NewsletterFollowersResponse }{Body: NewsletterFollowersResponse{Followers: followers}}, nil
	})

	// 15. POST /api/v1/sessions/{session_id}/newsletters/{jid}/mute
	huma.Register(api, huma.Operation{
		OperationID: "set_mute",
		Method:      http.MethodPost,
		Path:        nlBase + "/{jid}/mute",
		Tags:        []string{"newsletter"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
		Body      MuteNewsletterRequest
	}) (*struct{ Body NewsletterMuteResponse }, error) {
		if err := a.SetNewsletterMute(ctx, in.SessionID, in.JID, in.Body.Muted); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body NewsletterMuteResponse }{Body: NewsletterMuteResponse{Success: true, Muted: in.Body.Muted}}, nil
	})

	// 16. GET /api/v1/sessions/{session_id}/newsletters/{jid}/messages
	huma.Register(api, huma.Operation{
		OperationID: "list_messages",
		Method:      http.MethodGet,
		Path:        nlBase + "/{jid}/messages",
		Tags:        []string{"newsletter"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
		Count     uint32 `query:"count"`
		Before    uint64 `query:"before"`
	}) (*struct{ Body NewsletterMessagesResponse }, error) {
		var countPtr *uint32
		if in.Count > 0 {
			countPtr = &in.Count
		}
		var beforePtr *uint64
		if in.Before > 0 {
			beforePtr = &in.Before
		}
		msgs, err := a.ListNewsletterMessages(ctx, in.SessionID, in.JID, countPtr, beforePtr)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if msgs == nil {
			msgs = []model.NewsletterMessageItem{}
		}
		return &struct{ Body NewsletterMessagesResponse }{Body: NewsletterMessagesResponse{Messages: msgs}}, nil
	})

	// 17. POST /api/v1/sessions/{session_id}/newsletters/{jid}/messages/{server_id}/react
	huma.Register(api, huma.Operation{
		OperationID: "react_to_post",
		Method:      http.MethodPost,
		Path:        nlBase + "/{jid}/messages/{server_id}/react",
		Tags:        []string{"newsletter"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
		ServerID  uint64 `path:"server_id" minimum:"0"`
		Body      NewsletterReactRequest
	}) (*successBody, error) {
		if err := a.ReactToNewsletterPost(ctx, in.SessionID, in.JID, in.ServerID, in.Body.Emoji); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})
}
