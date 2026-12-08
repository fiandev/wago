package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
)

func registerPollRoutes(api huma.API, a *app.App) {
	sec := []map[string][]string{{"bearer_auth": {}}}
	const base = "/api/v1/sessions/{session_id}/polls"

	huma.Register(api, huma.Operation{
		OperationID: "poll_results",
		Method:      http.MethodGet,
		Path:        base + "/{chat}/{message_id}",
		Tags:        []string{"polls"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Chat      string `path:"chat"`
		MessageID string `path:"message_id"`
	}) (*struct{ Body model.PollResultsResponse }, error) {
		res, err := a.GetPollResults(ctx, in.SessionID, in.Chat, in.MessageID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body model.PollResultsResponse }{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "vote",
		Method:      http.MethodPost,
		Path:        base + "/{chat}/{message_id}/vote",
		Tags:        []string{"polls"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Chat      string `path:"chat"`
		MessageID string `path:"message_id"`
		Body      model.PollVoteRequest
	}) (*struct{ Body model.PollVoteResponse }, error) {
		res, err := a.VotePoll(ctx, in.SessionID, in.Chat, in.MessageID, in.Body.Options)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body model.PollVoteResponse }{Body: res}, nil
	})
}
