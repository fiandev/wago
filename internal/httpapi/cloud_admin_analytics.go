package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/cloud"
	"github.com/fiandev/wago/internal/netguard"
)

// Cloud API analytics, credit sharing, blocking, subscriptions and QR codes
// (T5).
//
// Every route is a thin pass-through to one Graph API call, mirroring
// src/api/cloud/admin/handlers.rs: the request is validated first (path IDs go
// through cloud.ValidateGraphID, list/one-of query values are checked), then a
// session-bound Graph call is made and Meta's JSON is returned unchanged.
//
// Error mapping matches Rust: a Meta 4xx becomes 400 with Meta's error body, a
// Meta 5xx or a transport failure becomes 500. Access tokens are never logged
// or returned.

// Request bodies. Each keeps the anonymous marker so unknown fields are
// ignored like serde's default (see cloudPassthroughBody in cloud.go).

// cloudShareCreditLineBody is POST /cloud/credit-sharing.
type cloudShareCreditLineBody struct {
	_ struct{} `json:"-" additionalProperties:"true"`

	CreditLineID string `json:"credit_line_id" required:"true"`
	WabaCurrency string `json:"waba_currency" required:"true"`
}

// cloudBlockUsersBody is POST/DELETE /cloud/blocked-users.
type cloudBlockUsersBody struct {
	_ struct{} `json:"-" additionalProperties:"true"`

	Users []string `json:"users" required:"true"`
}

// cloudSubscribeAppBody is POST /cloud/subscribed-apps. With both fields set
// this is "Override Callback URL"; with neither it is a plain subscribe.
type cloudSubscribeAppBody struct {
	_ struct{} `json:"-" additionalProperties:"true"`

	OverrideCallbackURI *string `json:"override_callback_uri" required:"false"`
	VerifyToken         *string `json:"verify_token" required:"false"`
}

// cloudCreateQRCodeBody is POST /cloud/qr-codes.
type cloudCreateQRCodeBody struct {
	_ struct{} `json:"-" additionalProperties:"true"`

	PrefilledMessage string  `json:"prefilled_message" required:"true"`
	GenerateQRImage  *string `json:"generate_qr_image" required:"false"`
}

// cloudUpdateQRCodeBody is POST /cloud/qr-codes/{code}.
type cloudUpdateQRCodeBody struct {
	_ struct{} `json:"-" additionalProperties:"true"`

	PrefilledMessage string `json:"prefilled_message" required:"true"`
}

// Input shapes. The path/query-only shapes shared with the stub registrations
// (cloudInSession, cloudInSessionCreditLine, cloudInSessionAllocation,
// cloudInSessionCode) live in cloud.go. Huma rejects pointer query
// parameters, so optional query values are plain strings and an empty value
// means "not supplied".

type cloudShareCreditLineInput struct {
	SessionID string `path:"session_id"`
	Body      cloudShareCreditLineBody
}

type cloudBlockUsersInput struct {
	SessionID string `path:"session_id"`
	Body      cloudBlockUsersBody
}

type cloudSubscribeAppInput struct {
	SessionID string `path:"session_id"`
	Body      cloudSubscribeAppBody
}

type cloudCreateQRCodeInput struct {
	SessionID string `path:"session_id"`
	Body      cloudCreateQRCodeBody
}

type cloudUpdateQRCodeInput struct {
	SessionID string `path:"session_id"`
	Code      string `path:"code"`
	Body      cloudUpdateQRCodeBody
}

const cloudAnalyticsBasePath = "/api/v1/sessions/{session_id}/cloud"

// cloudAnalyticsGraphError maps a Graph client error to the Rust API error
// shape: Meta 4xx -> 400 with Meta's body, everything else (Meta 5xx,
// transport) -> 500. The token is never part of either message.
func cloudAnalyticsGraphError(err error) error {
	var graphErr *cloud.APIError
	if errors.As(err, &graphErr) {
		if graphErr.Status >= 400 && graphErr.Status < 500 {
			return apiErr(http.StatusBadRequest, fmt.Sprintf("Meta rejected the request (%d): %s", graphErr.Status, graphErr.Body))
		}
		return apiErr(http.StatusInternalServerError, fmt.Sprintf("Meta call failed: cloud API returned %d: %s", graphErr.Status, graphErr.Body))
	}
	return apiErr(http.StatusInternalServerError, "Meta call failed: "+err.Error())
}

// cloudAnalyticsSession resolves the session's Cloud client, mapping the shared
// guard's errors (unknown session -> 404, non-cloud session -> 400) once.
func cloudAnalyticsSession(ctx context.Context, a *app.App, sessionID string) (*cloud.SessionClient, error) {
	sc, err := a.CloudClient(ctx, sessionID)
	if err != nil {
		return nil, MapError(a.Logger, err)
	}
	return sc, nil
}

// cloudAnalyticsWABA returns the session's stored WABA ID after validating it
// as a Graph ID. Missing or unsafe values produce the Rust message rather than
// an outbound call.
func cloudAnalyticsWABA(sc *cloud.SessionClient) (string, error) {
	waba := sc.Credentials().WABAID
	if cloud.ValidateGraphID(waba) != nil {
		return "", apiErr(http.StatusBadRequest, "session has no waba_id; set it via POST /cloud/connect")
	}
	return waba, nil
}

// cloudAnalyticsPhone returns the session's phone number ID after validating
// it as a Graph ID. A malformed stored value must never reach a Graph path.
func cloudAnalyticsPhone(sc *cloud.SessionClient) (string, error) {
	phone := sc.PhoneNumberID()
	if cloud.ValidateGraphID(phone) != nil {
		return "", apiErr(http.StatusBadRequest, "session has no valid phone_number_id; set it via POST /cloud/connect")
	}
	return phone, nil
}

// cloudAnalyticsBusiness returns the session's stored business ID after
// validating it as a Graph ID. Business-scoped routes (credit lines) need it.
func cloudAnalyticsBusiness(ctx context.Context, a *app.App, sessionID string) (string, error) {
	creds, err := a.DB.GetCloudCredentials(ctx, sessionID)
	if err != nil {
		return "", MapError(a.Logger, err)
	}
	if creds.BusinessID == nil || cloud.ValidateGraphID(*creds.BusinessID) != nil {
		return "", apiErr(http.StatusBadRequest, "session has no business_id; set it via POST /cloud/connect")
	}
	return *creds.BusinessID, nil
}

// cloudAnalyticsPathID validates one path parameter used as a Graph ID.
func cloudAnalyticsPathID(raw, what string) (string, error) {
	if cloud.ValidateGraphID(raw) != nil {
		return "", apiErr(http.StatusBadRequest, "invalid "+what)
	}
	return raw, nil
}

// cloudAnalyticsOneOf mirrors Rust's one_of: the value must be exactly one of
// the allowed strings.
func cloudAnalyticsOneOf(value string, allowed []string, field string) error {
	for _, candidate := range allowed {
		if value == candidate {
			return nil
		}
	}
	return apiErr(http.StatusBadRequest, fmt.Sprintf("%s must be one of %s", field, strings.Join(allowed, ", ")))
}

// cloudAnalyticsFieldList turns a comma-separated query value into the
// ["a","b"] array literal Graph field expansion expects, refusing characters
// that could break out of the expansion. Mirrors Rust's field_list.
func cloudAnalyticsFieldList(raw, field string) (string, error) {
	items := make([]string, 0, 4)
	for _, part := range strings.Split(raw, ",") {
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}
		items = append(items, item)
	}
	for _, item := range items {
		for i := 0; i < len(item); i++ {
			b := item[i]
			if b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_' || b == '+' {
				continue
			}
			return "", apiErr(http.StatusBadRequest, field+" may only contain letters, digits, '_' and '+'")
		}
	}
	data, err := json.Marshal(items)
	if err != nil {
		return "", apiErr(http.StatusBadRequest, field+" is invalid")
	}
	return string(data), nil
}

// cloudAnalyticsFields builds the `fields` expansion for GET /cloud/analytics.
func cloudAnalyticsFields(in *cloudAnalyticsInput) (string, error) {
	if err := cloudAnalyticsOneOf(in.Granularity, []string{"HALF_HOUR", "DAY", "MONTH"}, "granularity"); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("analytics.start(")
	b.WriteString(strconv.FormatInt(in.Start, 10))
	b.WriteString(").end(")
	b.WriteString(strconv.FormatInt(in.End, 10))
	b.WriteString(").granularity(")
	b.WriteString(in.Granularity)
	b.WriteString(")")
	if in.PhoneNumbers != "" {
		list, err := cloudAnalyticsFieldList(in.PhoneNumbers, "phone_numbers")
		if err != nil {
			return "", err
		}
		b.WriteString(".phone_numbers(")
		b.WriteString(list)
		b.WriteString(")")
	}
	if in.CountryCodes != "" {
		list, err := cloudAnalyticsFieldList(in.CountryCodes, "country_codes")
		if err != nil {
			return "", err
		}
		b.WriteString(".country_codes(")
		b.WriteString(list)
		b.WriteString(")")
	}
	return b.String(), nil
}

// cloudConversationAnalyticsFields builds the `fields` expansion for
// GET /cloud/conversation-analytics.
func cloudConversationAnalyticsFields(in *cloudConversationAnalyticsInput) (string, error) {
	if err := cloudAnalyticsOneOf(in.Granularity, []string{"HALF_HOUR", "DAILY", "MONTHLY"}, "granularity"); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("conversation_analytics.start(")
	b.WriteString(strconv.FormatInt(in.Start, 10))
	b.WriteString(").end(")
	b.WriteString(strconv.FormatInt(in.End, 10))
	b.WriteString(").granularity(")
	b.WriteString(in.Granularity)
	b.WriteString(")")
	lists := []struct {
		name  string
		value string
	}{
		{"conversation_directions", in.ConversationDirections},
		{"dimensions", in.Dimensions},
		{"conversation_categories", in.ConversationCategories},
		{"conversation_types", in.ConversationTypes},
		{"phone_numbers", in.PhoneNumbers},
		{"country_codes", in.CountryCodes},
	}
	for _, list := range lists {
		if list.value == "" {
			continue
		}
		encoded, err := cloudAnalyticsFieldList(list.value, list.name)
		if err != nil {
			return "", err
		}
		b.WriteString(".")
		b.WriteString(list.name)
		b.WriteString("(")
		b.WriteString(encoded)
		b.WriteString(")")
	}
	return b.String(), nil
}

// cloudAnalyticsQRFields is Rust's qr_fields: the default field set, or the
// same set plus qr_image_url in the requested format.
func cloudAnalyticsQRFields(format string) (string, error) {
	const base = "code,prefilled_message,deep_link_url"
	if format == "" {
		return base, nil
	}
	if err := cloudAnalyticsOneOf(format, []string{"SVG", "PNG"}, "format"); err != nil {
		return "", err
	}
	return base + ",qr_image_url.format(" + format + ")", nil
}

// cloudAnalyticsBlockBody builds Meta's block/unblock payload.
func cloudAnalyticsBlockBody(users []string) (any, error) {
	if len(users) == 0 {
		return nil, apiErr(http.StatusBadRequest, "users must not be empty")
	}
	entries := make([]map[string]string, 0, len(users))
	for _, user := range users {
		entries = append(entries, map[string]string{"user": user})
	}
	return map[string]any{
		"messaging_product": "whatsapp",
		"block_users":       entries,
	}, nil
}

func registerCloudAdminAnalyticsRoutes(api huma.API, a *app.App) {
	// 1. GET /cloud/analytics
	huma.Register(api, cloudOperation("analytics", http.MethodGet, cloudAnalyticsBasePath+"/analytics"), func(ctx context.Context, in *cloudAnalyticsInput) (*cloudRawOutput, error) {
		fields, err := cloudAnalyticsFields(in)
		if err != nil {
			return nil, err
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		waba, err := cloudAnalyticsWABA(sc)
		if err != nil {
			return nil, err
		}
		raw, err := sc.Get(ctx, waba, url.Values{"fields": []string{fields}})
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 2. GET /cloud/conversation-analytics
	huma.Register(api, cloudOperation("conversation_analytics", http.MethodGet, cloudAnalyticsBasePath+"/conversation-analytics"), func(ctx context.Context, in *cloudConversationAnalyticsInput) (*cloudRawOutput, error) {
		fields, err := cloudConversationAnalyticsFields(in)
		if err != nil {
			return nil, err
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		waba, err := cloudAnalyticsWABA(sc)
		if err != nil {
			return nil, err
		}
		raw, err := sc.Get(ctx, waba, url.Values{"fields": []string{fields}})
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 3. GET /cloud/credit-lines
	huma.Register(api, cloudOperation("credit_lines", http.MethodGet, cloudAnalyticsBasePath+"/credit-lines"), func(ctx context.Context, in *cloudInSession) (*cloudRawOutput, error) {
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		business, err := cloudAnalyticsBusiness(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		query := url.Values{"fields": []string{"id,legal_entity_name"}}
		raw, err := sc.Get(ctx, business+"/extendedcredits", query)
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 4. GET /cloud/credit-lines/{credit_line_id}/allocations
	huma.Register(api, cloudOperation("credit_line_allocations", http.MethodGet, cloudAnalyticsBasePath+"/credit-lines/{credit_line_id}/allocations"), func(ctx context.Context, in *cloudInSessionCreditLine) (*cloudRawOutput, error) {
		id, err := cloudAnalyticsPathID(in.CreditLineID, "credit_line_id")
		if err != nil {
			return nil, err
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		raw, err := sc.Get(ctx, id+"/owning_credit_allocation_configs", nil)
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 5. POST /cloud/credit-sharing
	huma.Register(api, cloudOperation("share_credit_line", http.MethodPost, cloudAnalyticsBasePath+"/credit-sharing"), func(ctx context.Context, in *cloudShareCreditLineInput) (*cloudRawOutput, error) {
		id, err := cloudAnalyticsPathID(in.Body.CreditLineID, "credit_line_id")
		if err != nil {
			return nil, err
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		waba, err := cloudAnalyticsWABA(sc)
		if err != nil {
			return nil, err
		}
		query := url.Values{
			"waba_id":       []string{waba},
			"waba_currency": []string{in.Body.WabaCurrency},
		}
		raw, err := sc.Post(ctx, id+"/whatsapp_credit_sharing_and_attach", query, nil)
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 6. GET /cloud/credit-sharing/{allocation_config_id}
	huma.Register(api, cloudOperation("get_credit_sharing", http.MethodGet, cloudAnalyticsBasePath+"/credit-sharing/{allocation_config_id}"), func(ctx context.Context, in *cloudInSessionAllocation) (*cloudRawOutput, error) {
		id, err := cloudAnalyticsPathID(in.AllocationConfigID, "allocation_config_id")
		if err != nil {
			return nil, err
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		query := url.Values{"fields": []string{"id,receiving_credential{id},request_status,credential_type"}}
		raw, err := sc.Get(ctx, id, query)
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 7. DELETE /cloud/credit-sharing/{allocation_config_id}
	huma.Register(api, cloudOperation("revoke_credit_sharing", http.MethodDelete, cloudAnalyticsBasePath+"/credit-sharing/{allocation_config_id}"), func(ctx context.Context, in *cloudInSessionAllocation) (*cloudRawOutput, error) {
		id, err := cloudAnalyticsPathID(in.AllocationConfigID, "allocation_config_id")
		if err != nil {
			return nil, err
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		raw, err := sc.Delete(ctx, id, nil, nil)
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 8. GET /cloud/blocked-users
	huma.Register(api, cloudOperation("list_blocked_users", http.MethodGet, cloudAnalyticsBasePath+"/blocked-users"), func(ctx context.Context, in *cloudInSession) (*cloudRawOutput, error) {
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		phone, err := cloudAnalyticsPhone(sc)
		if err != nil {
			return nil, err
		}
		raw, err := sc.Get(ctx, phone+"/block_users", nil)
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 9. POST /cloud/blocked-users
	huma.Register(api, cloudOperation("block_users", http.MethodPost, cloudAnalyticsBasePath+"/blocked-users"), func(ctx context.Context, in *cloudBlockUsersInput) (*cloudRawOutput, error) {
		body, err := cloudAnalyticsBlockBody(in.Body.Users)
		if err != nil {
			return nil, err
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		phone, err := cloudAnalyticsPhone(sc)
		if err != nil {
			return nil, err
		}
		raw, err := sc.Post(ctx, phone+"/block_users", nil, body)
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 10. DELETE /cloud/blocked-users
	huma.Register(api, cloudOperation("unblock_users", http.MethodDelete, cloudAnalyticsBasePath+"/blocked-users"), func(ctx context.Context, in *cloudBlockUsersInput) (*cloudRawOutput, error) {
		body, err := cloudAnalyticsBlockBody(in.Body.Users)
		if err != nil {
			return nil, err
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		phone, err := cloudAnalyticsPhone(sc)
		if err != nil {
			return nil, err
		}
		raw, err := sc.Delete(ctx, phone+"/block_users", nil, body)
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 11. GET /cloud/subscribed-apps
	huma.Register(api, cloudOperation("list_subscribed_apps", http.MethodGet, cloudAnalyticsBasePath+"/subscribed-apps"), func(ctx context.Context, in *cloudInSession) (*cloudRawOutput, error) {
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		waba, err := cloudAnalyticsWABA(sc)
		if err != nil {
			return nil, err
		}
		raw, err := sc.Get(ctx, waba+"/subscribed_apps", nil)
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 12. POST /cloud/subscribed-apps
	huma.Register(api, cloudOperation("subscribe_app", http.MethodPost, cloudAnalyticsBasePath+"/subscribed-apps"), func(ctx context.Context, in *cloudSubscribeAppInput) (*cloudRawOutput, error) {
		var body any
		uri, token := in.Body.OverrideCallbackURI, in.Body.VerifyToken
		switch {
		case uri == nil && token == nil:
			// Plain subscribe: Meta takes no body.
		case uri != nil && token != nil:
			if _, err := netguard.ValidatePublicURL(ctx, *uri); err != nil {
				return nil, apiErr(http.StatusBadRequest, err.Error())
			}
			body = map[string]any{"override_callback_uri": *uri, "verify_token": *token}
		default:
			return nil, apiErr(http.StatusBadRequest, "override_callback_uri and verify_token must be given together")
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		waba, err := cloudAnalyticsWABA(sc)
		if err != nil {
			return nil, err
		}
		raw, err := sc.Post(ctx, waba+"/subscribed_apps", nil, body)
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 13. DELETE /cloud/subscribed-apps
	huma.Register(api, cloudOperation("unsubscribe_app", http.MethodDelete, cloudAnalyticsBasePath+"/subscribed-apps"), func(ctx context.Context, in *cloudInSession) (*cloudRawOutput, error) {
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		waba, err := cloudAnalyticsWABA(sc)
		if err != nil {
			return nil, err
		}
		raw, err := sc.Delete(ctx, waba+"/subscribed_apps", nil, nil)
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 14. GET /cloud/qr-codes
	huma.Register(api, cloudOperation("list_qr_codes", http.MethodGet, cloudAnalyticsBasePath+"/qr-codes"), func(ctx context.Context, in *cloudListQRCodesInput) (*cloudRawOutput, error) {
		fields, err := cloudAnalyticsQRFields(in.Format)
		if err != nil {
			return nil, err
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		phone, err := cloudAnalyticsPhone(sc)
		if err != nil {
			return nil, err
		}
		raw, err := sc.Get(ctx, phone+"/message_qrdls", url.Values{"fields": []string{fields}})
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 15. POST /cloud/qr-codes
	huma.Register(api, cloudOperation("create_qr_code", http.MethodPost, cloudAnalyticsBasePath+"/qr-codes"), func(ctx context.Context, in *cloudCreateQRCodeInput) (*cloudRawOutput, error) {
		image := "SVG"
		if in.Body.GenerateQRImage != nil {
			image = *in.Body.GenerateQRImage
		}
		if err := cloudAnalyticsOneOf(image, []string{"SVG", "PNG"}, "generate_qr_image"); err != nil {
			return nil, err
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		phone, err := cloudAnalyticsPhone(sc)
		if err != nil {
			return nil, err
		}
		body := map[string]any{
			"prefilled_message": in.Body.PrefilledMessage,
			"generate_qr_image": image,
		}
		raw, err := sc.Post(ctx, phone+"/message_qrdls", nil, body)
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 16. GET /cloud/qr-codes/{code}
	//
	// get_qr_code is a frozen operation ID that also names the session
	// GET /qr operation, so it is registered through registerFrozen to avoid
	// Huma's duplicate-ID panic.
	registerFrozen(api, cloudOperation("get_qr_code", http.MethodGet, cloudAnalyticsBasePath+"/qr-codes/{code}"), func(ctx context.Context, in *cloudGetQRCodeInput) (*cloudRawOutput, error) {
		code, err := cloudAnalyticsPathID(in.Code, "code")
		if err != nil {
			return nil, err
		}
		fields, err := cloudAnalyticsQRFields(in.Format)
		if err != nil {
			return nil, err
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		phone, err := cloudAnalyticsPhone(sc)
		if err != nil {
			return nil, err
		}
		query := url.Values{"fields": []string{fields}, "code": []string{code}}
		raw, err := sc.Get(ctx, phone+"/message_qrdls", query)
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 17. POST /cloud/qr-codes/{code}
	huma.Register(api, cloudOperation("update_qr_code", http.MethodPost, cloudAnalyticsBasePath+"/qr-codes/{code}"), func(ctx context.Context, in *cloudUpdateQRCodeInput) (*cloudRawOutput, error) {
		code, err := cloudAnalyticsPathID(in.Code, "code")
		if err != nil {
			return nil, err
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		phone, err := cloudAnalyticsPhone(sc)
		if err != nil {
			return nil, err
		}
		body := map[string]any{
			"prefilled_message": in.Body.PrefilledMessage,
			"code":              code,
		}
		raw, err := sc.Post(ctx, phone+"/message_qrdls", nil, body)
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 18. DELETE /cloud/qr-codes/{code}
	huma.Register(api, cloudOperation("delete_qr_code", http.MethodDelete, cloudAnalyticsBasePath+"/qr-codes/{code}"), func(ctx context.Context, in *cloudInSessionCode) (*cloudRawOutput, error) {
		code, err := cloudAnalyticsPathID(in.Code, "code")
		if err != nil {
			return nil, err
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		phone, err := cloudAnalyticsPhone(sc)
		if err != nil {
			return nil, err
		}
		raw, err := sc.Delete(ctx, phone+"/message_qrdls/"+code, nil, nil)
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})
}
