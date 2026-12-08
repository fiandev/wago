package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
)

// CreateCommunityRequest is the body for create_community.
type CreateCommunityRequest struct {
	Name        string  `json:"name" required:"true"`
	Description *string `json:"description,omitempty"`
}

// registerCommunityRoutes registers the communities routes.
func registerCommunityRoutes(api huma.API, a *app.App) {
	sec := []map[string][]string{{"bearer_auth": {}}}
	const base = "/api/v1/sessions/{session_id}/communities"

	huma.Register(api, huma.Operation{
		OperationID: "list_communities", Method: http.MethodGet, Path: base,
		Tags: []string{"communities"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
	}) (*struct{ Body model.CommunityListResponse }, error) {
		list, err := a.ListCommunities(ctx, in.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if list == nil {
			list = []model.CommunitySummary{}
		}
		return &struct{ Body model.CommunityListResponse }{
			Body: model.CommunityListResponse{Communities: list},
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "create_community", Method: http.MethodPost, Path: base,
		Tags: []string{"communities"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      CreateCommunityRequest
	}) (*struct{ Body model.CreateCommunityResponse }, error) {
		jid, err := a.CreateCommunity(ctx, in.SessionID, in.Body.Name, in.Body.Description)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body model.CreateCommunityResponse }{
			Body: model.CreateCommunityResponse{JID: jid},
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list_subgroups", Method: http.MethodGet, Path: base + "/{jid}/subgroups",
		Tags: []string{"communities"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
	}) (*struct {
		Body model.CommunitySubgroupsResponse
	}, error) {
		subgroups, err := a.ListSubgroups(ctx, in.SessionID, in.JID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if subgroups == nil {
			subgroups = []model.CommunitySubgroupItem{}
		}
		return &struct {
			Body model.CommunitySubgroupsResponse
		}{
			Body: model.CommunitySubgroupsResponse{Subgroups: subgroups},
		}, nil
	})

	type joinSubgroupIn struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
		Subgroup  string `path:"subgroup"`
	}
	registerDeferred[joinSubgroupIn, struct{ Body SuccessResponse }](
		api, a, http.MethodPost, base+"/{jid}/subgroups/{subgroup}/join",
		"join_subgroup", "communities", "join community subgroup",
		"deferred in Go v1; whatsmeow has no public join_linked_group IQ API",
		func(i *joinSubgroupIn) string { return i.SessionID },
	)
}
