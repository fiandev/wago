package httpapi

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
)

// MexQueryRequest is the body for POST /mex/query.
type MexQueryRequest struct {
	DocID     string  `json:"doc_id" example:"1234567890"`
	DocName   *string `json:"doc_name,omitempty"`
	Variables any     `json:"variables"`
}

// MexMutateRequest is the body for POST /mex/mutate.
type MexMutateRequest struct {
	DocID     string  `json:"doc_id" example:"1234567890"`
	DocName   *string `json:"doc_name,omitempty"`
	Variables any     `json:"variables"`
}

// MexGraphQLErrorItem represents one GraphQL error returned by WhatsApp's MEX endpoint.
type MexGraphQLErrorItem struct {
	ErrorCode   *int32  `json:"error_code,omitempty"`
	IsRetryable *bool   `json:"is_retryable,omitempty"`
	Message     string  `json:"message"`
	Severity    *string `json:"severity,omitempty"`
}

// MexApiResponse is the response shape for MEX query and mutate endpoints.
type MexApiResponse struct {
	Data   any                   `json:"data,omitempty"`
	Errors []MexGraphQLErrorItem `json:"errors,omitempty"`
}

// registerMexRoutes registers the deferred MEX GraphQL routes.
func registerMexRoutes(api huma.API, a *app.App) {
	const base = "/api/v1/sessions/{session_id}"
	const mexWhy = "deferred in Go v1; whatsmeow has no public generic MEX GraphQL API (PLAN.md section 16)"

	type mexQueryIn struct {
		SessionID string `path:"session_id"`
		Body      MexQueryRequest
	}
	type mexMutateIn struct {
		SessionID string `path:"session_id"`
		Body      MexMutateRequest
	}

	registerDeferred[mexQueryIn, struct{ Body MexApiResponse }](api, a, http.MethodPost, base+"/mex/query", "mex_query", "mex", "MEX query", mexWhy, func(i *mexQueryIn) string { return i.SessionID })
	registerDeferred[mexMutateIn, struct{ Body MexApiResponse }](api, a, http.MethodPost, base+"/mex/mutate", "mex_mutate", "mex", "MEX mutate", mexWhy, func(i *mexMutateIn) string { return i.SessionID })
}
