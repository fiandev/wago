package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
)

// CheckOnWhatsAppRequest matches the OpenAPI CheckOnWhatsAppRequest schema.
type CheckOnWhatsAppRequest struct {
	Phones []string `json:"phones" required:"true" example:"559999999999"`
}

// CheckOnWhatsAppResponse matches the OpenAPI CheckOnWhatsAppResponse schema.
type CheckOnWhatsAppResponse struct {
	Results []model.WhatsAppCheckResult `json:"results"`
}

// GetContactInfoRequest matches the OpenAPI GetContactInfoRequest schema.
type GetContactInfoRequest struct {
	Phones []string `json:"phones" required:"true"`
}

// ContactInfoResponse matches the OpenAPI ContactInfoResponse schema.
type ContactInfoResponse struct {
	Contacts []model.ContactInfo `json:"contacts"`
}

// GetUserInfoRequest matches the OpenAPI GetUserInfoRequest schema.
type GetUserInfoRequest struct {
	JIDs []string `json:"jids" required:"true"`
}

// UserInfoResponse matches the OpenAPI UserInfoResponse schema.
type UserInfoResponse struct {
	Users []model.UserInfo `json:"users"`
}

// SaveContactRequest matches the OpenAPI SaveContactRequest schema.
type SaveContactRequest struct {
	FullName                 *string `json:"full_name,omitempty"`
	FirstName                *string `json:"first_name,omitempty"`
	SaveOnPrimaryAddressbook bool    `json:"save_on_primary_addressbook,omitempty"`
}

// registerContactRoutes registers the contacts routes.
func registerContactRoutes(api huma.API, a *app.App) {
	sec := []map[string][]string{{"bearer_auth": {}}}
	const base = "/api/v1/sessions/{session_id}/contacts"

	huma.Register(api, huma.Operation{
		OperationID: "list_contacts",
		Method:      http.MethodGet,
		Path:        base,
		Summary:     "Paginated dump of locally-cached contacts for a session",
		Tags:        []string{"contacts"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Q         string `query:"q"`
		Limit     int32  `query:"limit" default:"100" minimum:"0"`
		Offset    int32  `query:"offset" minimum:"0"`
	}) (*struct {
		Body model.StoredContactListResponse
	}, error) {
		var qPtr *string
		if in.Q != "" {
			q := in.Q
			qPtr = &q
		}
		limit := int(in.Limit)
		if limit < 1 {
			limit = 1
		}
		res, err := a.ListContacts(ctx, in.SessionID, qPtr, limit, int(in.Offset))
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body model.StoredContactListResponse
		}{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "check_on_whatsapp",
		Method:      http.MethodPost,
		Path:        base + "/check",
		Tags:        []string{"contacts"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      CheckOnWhatsAppRequest
	}) (*struct{ Body CheckOnWhatsAppResponse }, error) {
		results, err := a.CheckOnWhatsApp(ctx, in.SessionID, in.Body.Phones)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body CheckOnWhatsAppResponse }{Body: CheckOnWhatsAppResponse{Results: results}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get_contact_info",
		Method:      http.MethodPost,
		Path:        base + "/info",
		Tags:        []string{"contacts"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      GetContactInfoRequest
	}) (*struct{ Body ContactInfoResponse }, error) {
		contacts, err := a.GetContactInfo(ctx, in.SessionID, in.Body.Phones)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body ContactInfoResponse }{Body: ContactInfoResponse{Contacts: contacts}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get_user_info",
		Method:      http.MethodPost,
		Path:        base + "/users",
		Tags:        []string{"contacts"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      GetUserInfoRequest
	}) (*struct{ Body UserInfoResponse }, error) {
		users, err := a.GetUserInfo(ctx, in.SessionID, in.Body.JIDs)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body UserInfoResponse }{Body: UserInfoResponse{Users: users}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "save_contact",
		Method:      http.MethodPut,
		Path:        base + "/{jid}",
		Tags:        []string{"contacts"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
		Body      SaveContactRequest
	}) (*successBody, error) {
		err := a.SaveContact(ctx, in.SessionID, in.JID, model.SaveContactInput{
			FullName:                 in.Body.FullName,
			FirstName:                in.Body.FirstName,
			SaveOnPrimaryAddressbook: in.Body.SaveOnPrimaryAddressbook,
		})
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{SuccessResponse{Success: true}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "resolve_lid",
		Method:      http.MethodGet,
		Path:        base + "/{jid}/lid",
		Tags:        []string{"contacts"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
	}) (*struct{ Body model.LidPnEntry }, error) {
		entry, err := a.ResolveLID(ctx, in.SessionID, in.JID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body model.LidPnEntry }{Body: entry}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get_profile_picture",
		Method:      http.MethodGet,
		Path:        base + "/{jid}/picture",
		Tags:        []string{"contacts"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
	}) (*struct{ Body model.ProfilePictureInfo }, error) {
		pic, err := a.GetProfilePicture(ctx, in.SessionID, in.JID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body model.ProfilePictureInfo }{Body: pic}, nil
	})
}
