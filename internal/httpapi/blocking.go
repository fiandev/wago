package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
)

// BlockRequest is the body for block and unblock.
type BlockRequest struct {
	JID string `json:"jid" example:"559999999999@s.whatsapp.net"`
}

// BlockStatusResponse is the result of a block check.
type BlockStatusResponse struct {
	JID       string `json:"jid"`
	IsBlocked bool   `json:"is_blocked"`
}

// BlocklistResponse lists blocked JIDs.
type BlocklistResponse struct {
	Blocked []string `json:"blocked"`
	Count   int      `json:"count" minimum:"0"`
}

type successBody = struct{ Body SuccessResponse }

func registerBlockingRoutes(api huma.API, a *app.App) {
	sec := []map[string][]string{{"bearer_auth": {}}}
	const base = "/api/v1/sessions/{session_id}/blocking"

	huma.Register(api, huma.Operation{
		OperationID: "get_blocklist", Method: http.MethodGet, Path: base + "/list",
		Tags: []string{"blocking"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
	}) (*struct{ Body BlocklistResponse }, error) {
		list, err := a.GetBlocklist(ctx, in.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if list == nil {
			list = []string{}
		}
		return &struct{ Body BlocklistResponse }{BlocklistResponse{Blocked: list, Count: len(list)}}, nil
	})

	setBlocked := func(opID, path, msg string, block bool) {
		huma.Register(api, huma.Operation{
			OperationID: opID, Method: http.MethodPost, Path: path,
			Tags: []string{"blocking"}, Security: sec,
		}, func(ctx context.Context, in *struct {
			SessionID string `path:"session_id"`
			Body      BlockRequest
		}) (*successBody, error) {
			if err := a.SetBlocked(ctx, in.SessionID, in.Body.JID, block); err != nil {
				return nil, MapError(a.Logger, err)
			}
			return &successBody{newSuccessMessage(msg)}, nil
		})
	}
	setBlocked("block_contact", base+"/block", "Contact blocked", true)
	setBlocked("unblock_contact", base+"/unblock", "Contact unblocked", false)

	huma.Register(api, huma.Operation{
		OperationID: "is_blocked", Method: http.MethodGet, Path: base + "/check/{jid}",
		Tags: []string{"blocking"}, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
	}) (*struct{ Body BlockStatusResponse }, error) {
		blocked, err := a.IsBlocked(ctx, in.SessionID, in.JID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body BlockStatusResponse }{BlockStatusResponse{JID: in.JID, IsBlocked: blocked}}, nil
	})
}
