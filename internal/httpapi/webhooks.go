package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/webhook"
)

// RegisterWebhookRequest matches the OpenAPI RegisterWebhookRequest schema.
type RegisterWebhookRequest struct {
	URL    string               `json:"url" required:"true"`
	Events []model.WebhookEvent `json:"events" required:"true"`
	Secret *string              `json:"secret,omitempty"`
}

// WebhookListResponse matches the OpenAPI WebhookListResponse schema.
type WebhookListResponse struct {
	Webhooks []model.WebhookConfig `json:"webhooks"`
	Count    int                   `json:"count"`
}

// WebhookDLQListResponse matches the OpenAPI WebhookDlqListResponse schema.
type WebhookDLQListResponse struct {
	Entries []webhook.DLQEntry `json:"entries"`
	Count   int                `json:"count"`
}

func registerWebhookRoutes(api huma.API, a *app.App) {
	sec := []map[string][]string{{"bearerAuth": {}}}

	// 1. GET /api/v1/sessions/{session_id}/webhooks
	huma.Register(api, huma.Operation{
		OperationID: "list_webhooks",
		Method:      http.MethodGet,
		Path:        "/api/v1/sessions/{session_id}/webhooks",
		Tags:        []string{"webhooks"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
	}) (*struct {
		Body WebhookListResponse
	}, error) {
		list, err := a.ListWebhooks(ctx, input.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if list == nil {
			list = []model.WebhookConfig{}
		}
		return &struct {
			Body WebhookListResponse
		}{Body: WebhookListResponse{Webhooks: list, Count: len(list)}}, nil
	})

	// 2. POST /api/v1/sessions/{session_id}/webhooks
	huma.Register(api, huma.Operation{
		OperationID: "register_webhook",
		Method:      http.MethodPost,
		Path:        "/api/v1/sessions/{session_id}/webhooks",
		Tags:        []string{"webhooks"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Body      RegisterWebhookRequest
	}) (*struct {
		Body model.WebhookConfig
	}, error) {
		wh, err := a.RegisterWebhook(ctx, input.SessionID, model.WebhookConfig{
			URL:    input.Body.URL,
			Events: input.Body.Events,
			Secret: input.Body.Secret,
		})
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body model.WebhookConfig
		}{Body: wh}, nil
	})

	// 3. DELETE /api/v1/sessions/{session_id}/webhooks/{webhook_id}
	huma.Register(api, huma.Operation{
		OperationID: "unregister_webhook",
		Method:      http.MethodDelete,
		Path:        "/api/v1/sessions/{session_id}/webhooks/{webhook_id}",
		Tags:        []string{"webhooks"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		WebhookID string `path:"webhook_id"`
	}) (*struct {
		Body SuccessResponse
	}, error) {
		if err := a.UnregisterWebhook(ctx, input.SessionID, input.WebhookID); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body SuccessResponse
		}{Body: newSuccessMessage("Webhook unregistered")}, nil
	})

	// 4. POST /api/v1/sessions/{session_id}/webhooks/{webhook_id}/enable
	huma.Register(api, huma.Operation{
		OperationID: "reenable_webhook",
		Method:      http.MethodPost,
		Path:        "/api/v1/sessions/{session_id}/webhooks/{webhook_id}/enable",
		Tags:        []string{"webhooks"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		WebhookID string `path:"webhook_id"`
	}) (*struct {
		Body SuccessResponse
	}, error) {
		if err := a.ReenableWebhook(ctx, input.SessionID, input.WebhookID); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body SuccessResponse
		}{Body: newSuccessMessage("Webhook re-enabled")}, nil
	})

	// 5. GET /api/v1/sessions/{session_id}/webhooks/dlq
	huma.Register(api, huma.Operation{
		OperationID: "list_webhook_dlq",
		Method:      http.MethodGet,
		Path:        "/api/v1/sessions/{session_id}/webhooks/dlq",
		Tags:        []string{"webhooks"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
	}) (*struct {
		Body WebhookDLQListResponse
	}, error) {
		entries, err := a.ListWebhookDLQ(ctx, input.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if entries == nil {
			entries = []webhook.DLQEntry{}
		}
		return &struct {
			Body WebhookDLQListResponse
		}{Body: WebhookDLQListResponse{Entries: entries, Count: len(entries)}}, nil
	})

	// 6. POST /api/v1/sessions/{session_id}/webhooks/dlq/{entry_id}/replay
	huma.Register(api, huma.Operation{
		OperationID: "replay_webhook_dlq_entry",
		Method:      http.MethodPost,
		Path:        "/api/v1/sessions/{session_id}/webhooks/dlq/{entry_id}/replay",
		Tags:        []string{"webhooks"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		EntryID   string `path:"entry_id"`
	}) (*struct {
		Body SuccessResponse
	}, error) {
		if err := a.ReplayWebhookDLQEntry(ctx, input.SessionID, input.EntryID); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body SuccessResponse
		}{Body: newSuccessMessage("DLQ entry re-enqueued")}, nil
	})
}
