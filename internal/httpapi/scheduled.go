package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
)

// registerSchedulerRoutes registers the scheduler routes.
func registerSchedulerRoutes(api huma.API, a *app.App) {
	sec := []map[string][]string{{"bearer_auth": {}}}

	huma.Register(api, huma.Operation{
		OperationID: "list_all_scheduled",
		Method:      http.MethodGet,
		Path:        "/api/v1/scheduled",
		Tags:        []string{"scheduler"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		Session string `query:"session" doc:"Only return rows belonging to this session id."`
		Status  string `query:"status" doc:"Only return rows with this status (pending, sending, sent, failed, cancelled)."`
	}) (*struct{ Body model.ScheduledListResponse }, error) {
		res, err := a.ListScheduled(ctx, input.Session, input.Status)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body model.ScheduledListResponse }{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list_session_scheduled",
		Method:      http.MethodGet,
		Path:        "/api/v1/sessions/{session_id}/scheduled",
		Tags:        []string{"scheduler"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id" doc:"Session ID"`
		Status    string `query:"status" doc:"Only return rows with this status (pending, sending, sent, failed, cancelled)."`
	}) (*struct{ Body model.ScheduledListResponse }, error) {
		res, err := a.ListScheduled(ctx, input.SessionID, input.Status)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body model.ScheduledListResponse }{Body: res}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "cancel_scheduled",
		Method:      http.MethodDelete,
		Path:        "/api/v1/sessions/{session_id}/scheduled/{id}",
		Tags:        []string{"scheduler"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id" doc:"Session ID"`
		ID        string `path:"id" doc:"Scheduled message ID"`
	}) (*struct{ Body model.ScheduledMessage }, error) {
		msg, err := a.CancelScheduled(ctx, input.SessionID, input.ID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body model.ScheduledMessage }{Body: msg}, nil
	})
}
