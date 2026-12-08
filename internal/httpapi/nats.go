package httpapi

import (
	"context"
	"fmt"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/natsbus"
)

// NatsConsumersResponse matches the JSON response returned by nats_list_consumers.
type NatsConsumersResponse struct {
	Success       bool   `json:"success"`
	Stream        string `json:"stream"`
	ConsumerCount int    `json:"consumer_count"`
}

// registerNATSRoutes registers the nats routes.
func registerNATSRoutes(api huma.API, a *app.App) {
	sec := []map[string][]string{{"bearer_auth": {}}}

	huma.Register(api, huma.Operation{
		OperationID: "nats_status",
		Method:      http.MethodGet,
		Path:        "/api/v1/nats/status",
		Summary:     "Get NATS JetStream status",
		Description: "Returns connection status and stream information.",
		Tags:        []string{"nats"},
		Security:    sec,
	}, func(ctx context.Context, _ *struct{}) (*struct{ Body natsbus.StatusResponse }, error) {
		return &struct{ Body natsbus.StatusResponse }{Body: a.NATSStatus(ctx)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "nats_list_consumers",
		Method:      http.MethodGet,
		Path:        "/api/v1/nats/streams/{stream_name}/consumers",
		Summary:     "List NATS JetStream consumers",
		Description: "Returns all consumers for the specified stream.",
		Tags:        []string{"nats"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		StreamName string `path:"stream_name" doc:"Stream name (e.g., WA_EVENTS or WA_SEND)"`
	}) (*struct{ Body NatsConsumersResponse }, error) {
		count, err := a.NATSListConsumers(ctx, input.StreamName)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body NatsConsumersResponse }{
			Body: NatsConsumersResponse{
				Success:       true,
				Stream:        input.StreamName,
				ConsumerCount: count,
			},
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "nats_purge_stream",
		Method:      http.MethodPost,
		Path:        "/api/v1/nats/streams/{stream_name}/purge",
		Summary:     "Purge a NATS JetStream stream",
		Description: "Removes all messages from the specified stream.",
		Tags:        []string{"nats"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		StreamName string `path:"stream_name" doc:"Stream name to purge (e.g., WA_EVENTS or WA_SEND)"`
	}) (*struct{ Body SuccessResponse }, error) {
		if err := a.NATSPurgeStream(ctx, input.StreamName); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body SuccessResponse }{
			Body: newSuccessMessage(fmt.Sprintf("Stream '%s' purged", input.StreamName)),
		}, nil
	})
}
