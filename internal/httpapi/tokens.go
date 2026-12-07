package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
)

// MintTokenRequest matches the OpenAPI MintTokenRequest schema.
type MintTokenRequest struct {
	Name            *string  `json:"name,omitempty"`
	SessionIDs      []string `json:"session_ids,omitempty"`
	SessionPrefixes []string `json:"session_prefixes,omitempty"`
	ExpiresInHours  *int64   `json:"expires_in_hours,omitempty"`
}

// MintTokenResponse matches the OpenAPI MintTokenResponse schema.
type MintTokenResponse struct {
	ID              string   `json:"id"`
	Token           string   `json:"token"`
	Name            *string  `json:"name"`
	SessionIDs      []string `json:"session_ids"`
	SessionPrefixes []string `json:"session_prefixes"`
	ExpiresAt       int64    `json:"expires_at"`
}

// TokenSummary matches the OpenAPI TokenSummary schema.
type TokenSummary struct {
	ID              string   `json:"id"`
	Name            *string  `json:"name"`
	SessionIDs      []string `json:"session_ids"`
	SessionPrefixes []string `json:"session_prefixes"`
	CreatedAt       string   `json:"created_at"`
	ExpiresAt       *string  `json:"expires_at"`
	Revoked         bool     `json:"revoked"`
}

// TokenListResponse matches the OpenAPI TokenListResponse schema.
type TokenListResponse struct {
	Tokens []TokenSummary `json:"tokens"`
	Count  int            `json:"count"`
}

func registerTokenRoutes(api huma.API, a *app.App) {
	sec := []map[string][]string{{"bearer_auth": {}}}

	huma.Register(api, huma.Operation{
		OperationID: "mint_token",
		Method:      http.MethodPost,
		Path:        "/api/v1/tokens",
		Tags:        []string{"tokens"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		Body MintTokenRequest
	}) (*struct {
		Body MintTokenResponse
	}, error) {
		req := input.Body
		if len(req.SessionIDs) == 0 && len(req.SessionPrefixes) == 0 {
			return nil, MapError(a.Logger, &model.BadRequestError{
				Message: "at least one of session_ids / session_prefixes is required",
			})
		}
		for _, p := range req.SessionPrefixes {
			if !validSessionPrefix(p) {
				return nil, MapError(a.Logger, &model.BadRequestError{
					Message: "invalid session prefix " + p + ": use at least 3 characters of A-Z a-z 0-9 - _",
				})
			}
		}
		for _, sid := range req.SessionIDs {
			sess, err := a.DB.GetSession(ctx, sid)
			if err != nil {
				return nil, MapError(a.Logger, err)
			}
			if sess == nil {
				return nil, MapError(a.Logger, &model.NotFoundError{Kind: "Session", ID: sid})
			}
		}

		id := uuid.NewString()
		hours := int64(24 * 30)
		if req.ExpiresInHours != nil {
			hours = *req.ExpiresInHours
			if hours < 1 {
				hours = 1
			}
		}
		expiresAt := time.Now().UTC().Add(time.Duration(hours) * time.Hour)

		if err := a.DB.CreateToken(ctx, id, req.Name, &expiresAt, req.SessionIDs, req.SessionPrefixes); err != nil {
			return nil, MapError(a.Logger, err)
		}

		jti := id
		tok, err := a.Auth.GenerateToken(id, "superadmin", time.Duration(hours)*time.Hour, &jti)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}

		sids := req.SessionIDs
		if sids == nil {
			sids = []string{}
		}
		prefixes := req.SessionPrefixes
		if prefixes == nil {
			prefixes = []string{}
		}

		return &struct {
			Body MintTokenResponse
		}{
			Body: MintTokenResponse{
				ID:              id,
				Token:           tok,
				Name:            req.Name,
				SessionIDs:      sids,
				SessionPrefixes: prefixes,
				ExpiresAt:       expiresAt.Unix(),
			},
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list_tokens",
		Method:      http.MethodGet,
		Path:        "/api/v1/tokens",
		Tags:        []string{"tokens"},
		Security:    sec,
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body TokenListResponse
	}, error) {
		records, err := a.DB.ListTokens(ctx, 1000, 0)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		tokens := make([]TokenSummary, 0, len(records))
		for _, r := range records {
			tokens = append(tokens, TokenSummary{
				ID:              r.ID,
				Name:            r.Name,
				SessionIDs:      r.SessionIDs,
				SessionPrefixes: r.SessionPrefixes,
				CreatedAt:       r.CreatedAt,
				ExpiresAt:       r.ExpiresAt,
				Revoked:         r.RevokedAt != nil,
			})
		}
		return &struct {
			Body TokenListResponse
		}{
			Body: TokenListResponse{
				Tokens: tokens,
				Count:  len(tokens),
			},
		}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "revoke_token",
		Method:      http.MethodPost,
		Path:        "/api/v1/tokens/{id}/revoke",
		Tags:        []string{"tokens"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		ID string `path:"id"`
	}) (*struct {
		Body SuccessResponse
	}, error) {
		revoked, err := a.DB.RevokeToken(ctx, input.ID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if !revoked {
			return nil, MapError(a.Logger, &model.NotFoundError{Kind: "Token", ID: input.ID})
		}
		return &struct {
			Body SuccessResponse
		}{Body: newSuccessMessage("Token revoked")}, nil
	})
}

func validSessionPrefix(prefix string) bool {
	if len(prefix) < 3 {
		return false
	}
	for i := 0; i < len(prefix); i++ {
		c := prefix[i]
		isAlphaNum := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
		if !isAlphaNum && c != '-' && c != '_' {
			return false
		}
	}
	return true
}
