package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/cloud"
)

// Cloud API message templates (T4).
//
// Six thin pass-throughs over the WABA's message_templates edge, mirroring
// src/api/cloud/admin/handlers.rs: filters and bodies are validated exactly
// like the Rust handlers, then one session-bound Graph call is made and Meta's
// JSON is returned unchanged (cloudRawOutput).
//
// Validation happens before the session lookup, so malformed input never
// produces an outbound request. A meta 4xx becomes a 400 carrying Meta's own
// body (matching cloudGraphError); a 5xx or transport failure becomes a 500.
// The access token never appears in a log line or an error.

// cloudListTemplatesParams mirrors Rust ListTemplatesQuery. Empty strings mean
// "not supplied" (Huma cannot express optional query scalars). Limit is the
// optional u32 cap; zero means absent, negative values are rejected by Huma's
// `minimum` check.
type cloudListTemplatesParams struct {
	SessionID string `path:"session_id"`
	Name      string `query:"name"`
	Status    string `query:"status"`
	Category  string `query:"category"`
	Language  string `query:"language"`
	Limit     int64  `query:"limit" minimum:"0"`
	After     string `query:"after"`
	Before    string `query:"before"`
}

// cloudCreateTemplateBody mirrors Rust CreateTemplateRequest. Components is
// Meta's component array as-is; unknown fields are ignored like serde's
// default (missing `deny_unknown_fields`).
type cloudCreateTemplateBody struct {
	_ struct{} `json:"-" additionalProperties:"true"`

	Name                  string  `json:"name" required:"true" example:"seasonal_promotion"`
	Language              string  `json:"language" required:"true" example:"en_US"`
	Category              string  `json:"category" required:"true" example:"MARKETING" doc:"MARKETING, UTILITY or AUTHENTICATION."`
	Components            anyJSON `json:"components" required:"true" doc:"Meta component array (HEADER, BODY, FOOTER, BUTTONS) as-is."`
	AllowCategoryChange   *bool   `json:"allow_category_change,omitempty" nullable:"true"`
	ParameterFormat       *string `json:"parameter_format,omitempty" nullable:"true"`
	MessageSendTTLSeconds *int64  `json:"message_send_ttl_seconds,omitempty" nullable:"true"`
}

// cloudEditTemplateBody mirrors Rust EditTemplateRequest: every field is
// optional, but at least one must be supplied.
type cloudEditTemplateBody struct {
	_ struct{} `json:"-" additionalProperties:"true"`

	Category              *string `json:"category,omitempty" nullable:"true"`
	Components            anyJSON `json:"components,omitempty"`
	MessageSendTTLSeconds *int64  `json:"message_send_ttl_seconds,omitempty" nullable:"true"`
}

type cloudCreateTemplateInput struct {
	SessionID string `path:"session_id"`
	Body      cloudCreateTemplateBody
}

type cloudEditTemplateInput struct {
	SessionID  string `path:"session_id"`
	TemplateID string `path:"template_id"`
	Body       cloudEditTemplateBody
}

// cloudTemplateName mirrors Rust's field_list character check, applied to
// template names: only letters, digits, '_' and '+' are allowed. Names reach
// Meta as query values next to an expansion-capable endpoint, so `)`, `.`,
// quotes and other breakout characters are rejected before any call with the
// same message Rust uses.
func cloudTemplateName(raw, field string) error {
	for i := 0; i < len(raw); i++ {
		b := raw[i]
		if b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_' || b == '+' {
			continue
		}
		return apiErr(http.StatusBadRequest, field+" may only contain letters, digits, '_' and '+'")
	}
	return nil
}

// cloudTemplateID is Rust's path_id: a Graph ID (letters, digits, '_', '-',
// '.') and nothing else, with Rust's "invalid <field>" message.
func cloudTemplateID(raw, what string) (string, error) {
	if cloud.ValidateGraphID(raw) != nil {
		return "", apiErr(http.StatusBadRequest, "invalid "+what)
	}
	return raw, nil
}

// cloudTemplateWABA returns the session's stored WABA ID after validating it
// as a Graph ID. A missing or malformed value is the same error T2/T5 use and
// never reaches a Graph path.
func cloudTemplateWABA(sc *cloud.SessionClient) (string, error) {
	waba := sc.Credentials().WABAID
	if cloud.ValidateGraphID(waba) != nil {
		return "", apiErr(http.StatusBadRequest, "session has no waba_id; set it via POST /cloud/connect")
	}
	return waba, nil
}

// cloudTemplateComponents returns components verbatim when it is a JSON
// array. Rust only checks Value::is_array (the body is already valid JSON at
// this point); anything else, including null, is the same 400.
func cloudTemplateComponents(raw anyJSON) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, apiErr(http.StatusBadRequest, "components must be an array")
	}
	var items []json.RawMessage
	if err := json.Unmarshal(trimmed, &items); err != nil {
		return nil, apiErr(http.StatusBadRequest, "components must be an array")
	}
	return json.RawMessage(trimmed), nil
}

// cloudTemplateEditComponents keeps an optional components value verbatim.
// Absent, empty and explicit JSON null all mean "not supplied", matching
// serde's Option<Value>.
func cloudTemplateEditComponents(raw anyJSON) (json.RawMessage, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil, false
	}
	return json.RawMessage(trimmed), true
}

// cloudTemplateListQuery forwards the filters in the order Rust builds them,
// with the same limit clamp (limit.min(1000)).
func cloudTemplateListQuery(in *cloudListTemplatesParams) (url.Values, error) {
	if in.Name != "" {
		if err := cloudTemplateName(in.Name, "name"); err != nil {
			return nil, err
		}
	}
	query := url.Values{}
	for _, filter := range []struct {
		key   string
		value string
	}{
		{"name", in.Name},
		{"status", in.Status},
		{"category", in.Category},
		{"language", in.Language},
		{"after", in.After},
		{"before", in.Before},
	} {
		if filter.value != "" {
			query.Set(filter.key, filter.value)
		}
	}
	if in.Limit > 0 {
		limit := in.Limit
		if limit > 1000 {
			limit = 1000
		}
		query.Set("limit", strconv.FormatInt(limit, 10))
	}
	return query, nil
}

func registerCloudAdminTemplateRoutes(api huma.API, a *app.App) {
	const base = "/api/v1/sessions/{session_id}/cloud/templates"

	// GET /cloud/templates
	huma.Register(api, cloudOperation("list_templates", http.MethodGet, base),
		func(ctx context.Context, in *cloudListTemplatesParams) (*cloudRawOutput, error) {
			query, err := cloudTemplateListQuery(in)
			if err != nil {
				return nil, err
			}
			sc, err := a.CloudClient(ctx, in.SessionID)
			if err != nil {
				return nil, MapError(a.Logger, err)
			}
			waba, err := cloudTemplateWABA(sc)
			if err != nil {
				return nil, err
			}
			raw, err := sc.Get(ctx, waba+"/message_templates", query)
			if err != nil {
				return nil, cloudGraphError(err)
			}
			return &cloudRawOutput{Body: raw}, nil
		})

	// POST /cloud/templates
	huma.Register(api, cloudOperation("create_template", http.MethodPost, base),
		func(ctx context.Context, in *cloudCreateTemplateInput) (*cloudRawOutput, error) {
			// Same order as Rust: category, components, then the session.
			if err := cloudOneOf(in.Body.Category, []string{"MARKETING", "UTILITY", "AUTHENTICATION"}, "category"); err != nil {
				return nil, err
			}
			components, err := cloudTemplateComponents(in.Body.Components)
			if err != nil {
				return nil, err
			}
			if err := cloudTemplateName(in.Body.Name, "name"); err != nil {
				return nil, err
			}
			body := map[string]any{
				"name":       in.Body.Name,
				"language":   in.Body.Language,
				"category":   in.Body.Category,
				"components": components,
			}
			if in.Body.AllowCategoryChange != nil {
				body["allow_category_change"] = *in.Body.AllowCategoryChange
			}
			if in.Body.ParameterFormat != nil {
				body["parameter_format"] = *in.Body.ParameterFormat
			}
			if in.Body.MessageSendTTLSeconds != nil {
				body["message_send_ttl_seconds"] = *in.Body.MessageSendTTLSeconds
			}
			sc, err := a.CloudClient(ctx, in.SessionID)
			if err != nil {
				return nil, MapError(a.Logger, err)
			}
			waba, err := cloudTemplateWABA(sc)
			if err != nil {
				return nil, err
			}
			raw, err := sc.Post(ctx, waba+"/message_templates", nil, body)
			if err != nil {
				return nil, cloudGraphError(err)
			}
			return &cloudRawOutput{Body: raw}, nil
		})

	// DELETE /cloud/templates?name=...&hsm_id=...
	huma.Register(api, cloudOperation("delete_template", http.MethodDelete, base),
		func(ctx context.Context, in *cloudDeleteTemplateInput) (*cloudRawOutput, error) {
			if err := cloudTemplateName(in.Name, "name"); err != nil {
				return nil, err
			}
			query := url.Values{"name": []string{in.Name}}
			if in.HSMID != "" {
				query.Set("hsm_id", in.HSMID)
			}
			sc, err := a.CloudClient(ctx, in.SessionID)
			if err != nil {
				return nil, MapError(a.Logger, err)
			}
			waba, err := cloudTemplateWABA(sc)
			if err != nil {
				return nil, err
			}
			raw, err := sc.Delete(ctx, waba+"/message_templates", query, nil)
			if err != nil {
				return nil, cloudGraphError(err)
			}
			return &cloudRawOutput{Body: raw}, nil
		})

	// GET /cloud/templates/namespace
	huma.Register(api, cloudOperation("template_namespace", http.MethodGet, base+"/namespace"),
		func(ctx context.Context, in *cloudInSession) (*cloudRawOutput, error) {
			sc, err := a.CloudClient(ctx, in.SessionID)
			if err != nil {
				return nil, MapError(a.Logger, err)
			}
			waba, err := cloudTemplateWABA(sc)
			if err != nil {
				return nil, err
			}
			raw, err := sc.Get(ctx, waba, url.Values{"fields": []string{"message_template_namespace"}})
			if err != nil {
				return nil, cloudGraphError(err)
			}
			return &cloudRawOutput{Body: raw}, nil
		})

	// GET /cloud/templates/{template_id}
	huma.Register(api, cloudOperation("get_template", http.MethodGet, base+"/{template_id}"),
		func(ctx context.Context, in *cloudInSessionTemplate) (*cloudRawOutput, error) {
			id, err := cloudTemplateID(in.TemplateID, "template_id")
			if err != nil {
				return nil, err
			}
			sc, err := a.CloudClient(ctx, in.SessionID)
			if err != nil {
				return nil, MapError(a.Logger, err)
			}
			raw, err := sc.Get(ctx, id, nil)
			if err != nil {
				return nil, cloudGraphError(err)
			}
			return &cloudRawOutput{Body: raw}, nil
		})

	// POST /cloud/templates/{template_id}
	huma.Register(api, cloudOperation("edit_template", http.MethodPost, base+"/{template_id}"),
		func(ctx context.Context, in *cloudEditTemplateInput) (*cloudRawOutput, error) {
			id, err := cloudTemplateID(in.TemplateID, "template_id")
			if err != nil {
				return nil, err
			}
			body := map[string]any{}
			if in.Body.Category != nil {
				body["category"] = *in.Body.Category
			}
			if components, ok := cloudTemplateEditComponents(in.Body.Components); ok {
				body["components"] = components
			}
			if in.Body.MessageSendTTLSeconds != nil {
				body["message_send_ttl_seconds"] = *in.Body.MessageSendTTLSeconds
			}
			if len(body) == 0 {
				return nil, apiErr(http.StatusBadRequest,
					"at least one of category, components, message_send_ttl_seconds is required")
			}
			sc, err := a.CloudClient(ctx, in.SessionID)
			if err != nil {
				return nil, MapError(a.Logger, err)
			}
			raw, err := sc.Post(ctx, id, nil, body)
			if err != nil {
				return nil, cloudGraphError(err)
			}
			return &cloudRawOutput{Body: raw}, nil
		})
}
