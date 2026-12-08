package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
)

// CreateLabelRequest is the body for POST /labels.
type CreateLabelRequest struct {
	LabelID string  `json:"label_id" example:"my-label-id"`
	Name    string  `json:"name" example:"My Label"`
	Color   *string `json:"color,omitempty"`
	ColorID *int32  `json:"color_id,omitempty"`
}

// CreateLabelResponse is returned by create_label.
type CreateLabelResponse struct {
	Success bool   `json:"success"`
	LabelID string `json:"label_id"`
}

// MessageLabelRequest is the body for adding or removing a message label.
type MessageLabelRequest struct {
	ChatJID     string  `json:"chat_jid" example:"559999999999@s.whatsapp.net"`
	MessageID   string  `json:"message_id" example:"ABCD1234"`
	FromMe      *bool   `json:"from_me,omitempty"`
	Participant *string `json:"participant,omitempty"`
}

// QuickReplyRequest is the body for PUT /quick-replies.
type QuickReplyRequest struct {
	ID       string   `json:"id" example:"qr-id-1"`
	Shortcut string   `json:"shortcut" example:"/hello"`
	Message  string   `json:"message" example:"Hello! How can I help?"`
	Keywords []string `json:"keywords,omitempty"`
	Count    *int32   `json:"count,omitempty"`
}

// QuickReplyResponse is returned by set_quick_reply.
type QuickReplyResponse struct {
	Success bool   `json:"success"`
	ID      string `json:"id"`
}

// LinkPreviewsRequest is the body for POST /settings/link-previews.
type LinkPreviewsRequest struct {
	Disabled bool `json:"disabled"`
}

// LinkPreviewsResponse is returned by set_link_previews.
type LinkPreviewsResponse struct {
	Success  bool `json:"success"`
	Disabled bool `json:"disabled"`
}

// registerLabelRoutes registers the labels, quick-reply, and link-preview routes.
func registerLabelRoutes(api huma.API, a *app.App) {
	sec := []map[string][]string{{"bearer_auth": {}}}
	const base = "/api/v1/sessions/{session_id}"
	tags := []string{"labels"}

	huma.Register(api, huma.Operation{
		OperationID: "create_label", Method: http.MethodPost, Path: base + "/labels",
		Tags: tags, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      CreateLabelRequest
	}) (*struct{ Body CreateLabelResponse }, error) {
		if err := a.CreateLabel(ctx, in.SessionID, in.Body.LabelID, in.Body.Name, in.Body.ColorID); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body CreateLabelResponse }{CreateLabelResponse{
			Success: true,
			LabelID: in.Body.LabelID,
		}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete_label", Method: http.MethodDelete, Path: base + "/labels/{label_id}",
		Tags: tags, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		LabelID   string `path:"label_id"`
	}) (*successBody, error) {
		if err := a.DeleteLabel(ctx, in.SessionID, in.LabelID); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})

	registerChatLabel := func(opID, method string, labeled bool) {
		huma.Register(api, huma.Operation{
			OperationID: opID, Method: method, Path: base + "/labels/{label_id}/chats/{chat_jid}",
			Tags: tags, Security: sec,
		}, func(ctx context.Context, in *struct {
			SessionID string `path:"session_id"`
			LabelID   string `path:"label_id"`
			ChatJID   string `path:"chat_jid"`
		}) (*successBody, error) {
			if err := a.SetChatLabel(ctx, in.SessionID, in.LabelID, in.ChatJID, labeled); err != nil {
				return nil, MapError(a.Logger, err)
			}
			return &successBody{SuccessResponse{Success: true}}, nil
		})
	}
	registerChatLabel("add_chat_label", http.MethodPost, true)
	registerChatLabel("remove_chat_label", http.MethodDelete, false)

	registerMessageLabel := func(opID, suffix string, labeled bool) {
		huma.Register(api, huma.Operation{
			OperationID: opID, Method: http.MethodPost, Path: base + "/labels/{label_id}/messages" + suffix,
			Tags: tags, Security: sec,
		}, func(ctx context.Context, in *struct {
			SessionID string `path:"session_id"`
			LabelID   string `path:"label_id"`
			Body      MessageLabelRequest
		}) (*successBody, error) {
			if err := a.SetMessageLabel(ctx, in.SessionID, in.LabelID, in.Body.ChatJID, in.Body.MessageID, labeled); err != nil {
				return nil, MapError(a.Logger, err)
			}
			return &successBody{SuccessResponse{Success: true}}, nil
		})
	}
	registerMessageLabel("add_message_label", "", true)
	registerMessageLabel("remove_message_label", "/remove", false)

	huma.Register(api, huma.Operation{
		OperationID: "set_quick_reply", Method: http.MethodPut, Path: base + "/quick-replies",
		Tags: tags, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      QuickReplyRequest
	}) (*struct{ Body QuickReplyResponse }, error) {
		var count int32
		if in.Body.Count != nil {
			count = *in.Body.Count
		}
		err := a.SetQuickReply(ctx, in.SessionID, model.QuickReplyParams{
			ID:       in.Body.ID,
			Shortcut: in.Body.Shortcut,
			Message:  in.Body.Message,
			Keywords: in.Body.Keywords,
			Count:    count,
		})
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body QuickReplyResponse }{QuickReplyResponse{
			Success: true,
			ID:      in.Body.ID,
		}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "delete_quick_reply", Method: http.MethodDelete, Path: base + "/quick-replies/{id}",
		Tags: tags, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		ID        string `path:"id"`
	}) (*successBody, error) {
		if err := a.DeleteQuickReply(ctx, in.SessionID, in.ID); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "set_link_previews", Method: http.MethodPost, Path: base + "/settings/link-previews",
		Tags: tags, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      LinkPreviewsRequest
	}) (*struct{ Body LinkPreviewsResponse }, error) {
		if err := a.SetLinkPreviewsDisabled(ctx, in.SessionID, in.Body.Disabled); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body LinkPreviewsResponse }{LinkPreviewsResponse{
			Success:  true,
			Disabled: in.Body.Disabled,
		}}, nil
	})
}
