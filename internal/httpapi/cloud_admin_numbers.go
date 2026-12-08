package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/cloud"
)

// Cloud API phone-number administration.
//
// Every operation here is a thin pass-through to one Meta Graph call: Meta's
// JSON response is handed back verbatim (cloudRawOutput), matching the Rust
// handlers in src/api/cloud/admin/handlers.rs. The session's phone number ID is
// the only Graph object used, and it comes from the session's stored Cloud
// credentials, never from the request body or path.
//
// A Meta 4xx becomes waxum's 400 with Meta's error body (the request almost
// always needs fixing: wrong PIN, expired code, unregistered number). A Meta
// 5xx or a transport failure is a 500. The access token never appears in an
// error or a log line.

// cloudRegisterPhoneBody is the request body for POST .../cloud/register.
// Meta wants messaging_product + pin, plus the optional local-storage region
// and On-Premises migration backup blob. Unknown fields are ignored, like the
// Rust serde struct without `deny_unknown_fields`.
type cloudRegisterPhoneBody struct {
	PIN                    string             `json:"pin"`
	DataLocalizationRegion *string            `json:"data_localization_region,omitempty"`
	Backup                 *cloudOnPremBackup `json:"backup,omitempty"`
	_                      struct{}           `json:"-" additionalProperties:"true"`
}

// cloudOnPremBackup mirrors Rust's OnPremBackup for migrating a number off the
// On-Premises API.
type cloudOnPremBackup struct {
	Data     string   `json:"data"`
	Password string   `json:"password"`
	_        struct{} `json:"-" additionalProperties:"true"`
}

// cloudRequestCodeBody is the request body for POST .../cloud/request-code.
type cloudRequestCodeBody struct {
	CodeMethod string   `json:"code_method"`
	Locale     *string  `json:"locale,omitempty"`
	_          struct{} `json:"-" additionalProperties:"true"`
}

// cloudVerifyCodeBody is the request body for POST .../cloud/verify-code.
type cloudVerifyCodeBody struct {
	Code string   `json:"code"`
	_    struct{} `json:"-" additionalProperties:"true"`
}

// cloudTwoStepPINBody is the request body for POST .../cloud/two-step-pin.
type cloudTwoStepPINBody struct {
	PIN string   `json:"pin"`
	_   struct{} `json:"-" additionalProperties:"true"`
}

type cloudRegisterPhoneInput struct {
	SessionID string `path:"session_id"`
	Body      cloudRegisterPhoneBody
}

type cloudRequestCodeInput struct {
	SessionID string `path:"session_id"`
	Body      cloudRequestCodeBody
}

type cloudVerifyCodeInput struct {
	SessionID string `path:"session_id"`
	Body      cloudVerifyCodeBody
}

type cloudTwoStepPINInput struct {
	SessionID string `path:"session_id"`
	Body      cloudTwoStepPINBody
}

// Graph field selections, copied verbatim from the Rust handlers so Meta
// receives exactly the same query parameters.
const (
	cloudListPhoneNumbersFields = "id,display_phone_number,verified_name,quality_rating,code_verification_status,name_status,platform_type,throughput,is_official_business_account"
	cloudGetPhoneNumberFields   = "id,display_phone_number,verified_name,quality_rating,code_verification_status,name_status,new_name_status,platform_type,throughput,messaging_limit_tier,account_mode"
)

// registerCloudAdminNumberRoutes wires the seven phone-number admin
// operations. get_waba/owned_wabas/client_wabas/business_portfolio live in the
// T3 profile group (cloud_admin_profile.go) and are registered there.
func registerCloudAdminNumberRoutes(api huma.API, a *app.App) {
	huma.Register(api, cloudOperation("register_phone", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/register"),
		func(ctx context.Context, input *cloudRegisterPhoneInput) (*cloudRawOutput, error) {
			// Validation runs before the session lookup, exactly like Rust's
			// `check_pin(&request.pin)?` ahead of `ctx(...)`.
			if err := cloudCheckPIN(input.Body.PIN); err != nil {
				return nil, err
			}
			body := map[string]any{
				"messaging_product": "whatsapp",
				"pin":               input.Body.PIN,
			}
			if region := input.Body.DataLocalizationRegion; region != nil {
				body["data_localization_region"] = *region
			}
			if backup := input.Body.Backup; backup != nil {
				body["backup"] = map[string]any{
					"data":     backup.Data,
					"password": backup.Password,
				}
			}
			return cloudNumberCall(ctx, a, input.SessionID, func(sc *cloud.SessionClient) (json.RawMessage, error) {
				return sc.PostJSON(ctx, sc.PhoneNumberID()+"/register", nil, body)
			})
		})

	huma.Register(api, cloudOperation("deregister_phone", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/deregister"),
		func(ctx context.Context, input *cloudInSession) (*cloudRawOutput, error) {
			return cloudNumberCall(ctx, a, input.SessionID, func(sc *cloud.SessionClient) (json.RawMessage, error) {
				return sc.Post(ctx, sc.PhoneNumberID()+"/deregister", nil, nil)
			})
		})

	huma.Register(api, cloudOperation("request_code", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/request-code"),
		func(ctx context.Context, input *cloudRequestCodeInput) (*cloudRawOutput, error) {
			// code_method is validated before the session lookup, like Rust's
			// `one_of(...)?` ahead of `ctx(...)`.
			if err := cloudOneOf(input.Body.CodeMethod, []string{"SMS", "VOICE"}, "code_method"); err != nil {
				return nil, err
			}
			locale := "en_US"
			if input.Body.Locale != nil {
				locale = *input.Body.Locale
			}
			body := map[string]any{
				"code_method": input.Body.CodeMethod,
				"locale":      locale,
			}
			return cloudNumberCall(ctx, a, input.SessionID, func(sc *cloud.SessionClient) (json.RawMessage, error) {
				return sc.PostJSON(ctx, sc.PhoneNumberID()+"/request_code", nil, body)
			})
		})

	huma.Register(api, cloudOperation("verify_code", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/verify-code"),
		func(ctx context.Context, input *cloudVerifyCodeInput) (*cloudRawOutput, error) {
			body := map[string]any{"code": input.Body.Code}
			return cloudNumberCall(ctx, a, input.SessionID, func(sc *cloud.SessionClient) (json.RawMessage, error) {
				return sc.PostJSON(ctx, sc.PhoneNumberID()+"/verify_code", nil, body)
			})
		})

	huma.Register(api, cloudOperation("set_two_step_pin", http.MethodPost, "/api/v1/sessions/{session_id}/cloud/two-step-pin"),
		func(ctx context.Context, input *cloudTwoStepPINInput) (*cloudRawOutput, error) {
			if err := cloudCheckPIN(input.Body.PIN); err != nil {
				return nil, err
			}
			body := map[string]any{"pin": input.Body.PIN}
			return cloudNumberCall(ctx, a, input.SessionID, func(sc *cloud.SessionClient) (json.RawMessage, error) {
				return sc.PostJSON(ctx, sc.PhoneNumberID(), nil, body)
			})
		})

	huma.Register(api, cloudOperation("get_phone_number", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/phone-number"),
		func(ctx context.Context, input *cloudInSession) (*cloudRawOutput, error) {
			return cloudNumberCall(ctx, a, input.SessionID, func(sc *cloud.SessionClient) (json.RawMessage, error) {
				return sc.Get(ctx, sc.PhoneNumberID(), cloudFieldsQuery(cloudGetPhoneNumberFields))
			})
		})

	huma.Register(api, cloudOperation("list_phone_numbers", http.MethodGet, "/api/v1/sessions/{session_id}/cloud/phone-numbers"),
		func(ctx context.Context, input *cloudInSession) (*cloudRawOutput, error) {
			return cloudNumberCall(ctx, a, input.SessionID, func(sc *cloud.SessionClient) (json.RawMessage, error) {
				waba := sc.Credentials().WABAID
				// Rust validates the stored WABA ID with graph_id before
				// interpolating it into the path and reports the missing field,
				// not a graph error, when it is absent or malformed.
				if err := cloud.ValidateGraphID(waba); err != nil {
					return nil, cloudMissingStoredID("waba_id")
				}
				return sc.Get(ctx, waba+"/phone_numbers", cloudFieldsQuery(cloudListPhoneNumbersFields))
			})
		})
}

// cloudNumberCall resolves the session's Cloud client and runs one Graph call,
// mapping Meta's non-4xx failures to the same errors the Rust `meta` helper
// uses. 4xx responses become a 400 that echoes Meta's body verbatim.
func cloudNumberCall(ctx context.Context, a *app.App, sessionID string, call func(*cloud.SessionClient) (json.RawMessage, error)) (*cloudRawOutput, error) {
	sc, err := a.CloudClient(ctx, sessionID)
	if err != nil {
		return nil, MapError(a.Logger, err)
	}
	raw, err := call(sc)
	if err != nil {
		return nil, cloudGraphError(err)
	}
	return &cloudRawOutput{Body: raw}, nil
}

// cloudGraphError mirrors Rust's `meta` mapping: a 4xx from Meta is a 400 with
// the response body echoed, while a 5xx or transport failure is a 500. The
// access token is never part of a cloud error, so no scrubbing is needed.
func cloudGraphError(err error) error {
	// A handler-supplied validation error (for example the missing stored WABA
	// ID) already carries its status and must not be reported as a transport
	// failure.
	var existing *APIError
	if errors.As(err, &existing) {
		return existing
	}
	var graphErr *cloud.APIError
	if errors.As(err, &graphErr) {
		if graphErr.Status >= 400 && graphErr.Status < 500 {
			return apiErr(http.StatusBadRequest, graphErr.Error())
		}
		return apiErr(http.StatusInternalServerError,
			fmt.Sprintf("Meta call failed: cloud API returned %d: %s", graphErr.Status, graphErr.Body))
	}
	return apiErr(http.StatusInternalServerError, "Meta call failed: "+err.Error())
}

// cloudCheckPIN mirrors Rust's check_pin: exactly six ASCII digits. The message
// is byte-for-byte identical.
func cloudCheckPIN(pin string) error {
	if len(pin) == 6 && isASCIIDigits(pin) {
		return nil
	}
	return apiErr(http.StatusBadRequest, "pin must be exactly 6 digits")
}

func isASCIIDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// cloudOneOf mirrors Rust's one_of: the value must be one of the allowed
// entries and the error names the field and its options.
func cloudOneOf(value string, allowed []string, field string) error {
	for _, candidate := range allowed {
		if value == candidate {
			return nil
		}
	}
	return apiErr(http.StatusBadRequest, fmt.Sprintf("%s must be one of %s", field, strings.Join(allowed, ", ")))
}

// cloudMissingStoredID is the Rust `Ctx::stored` error for a session that has
// not stored (or stored an invalid) ID for a field the call needs.
func cloudMissingStoredID(field string) error {
	return apiErr(http.StatusBadRequest,
		fmt.Sprintf("session has no %s; set it via POST /cloud/connect", field))
}

func cloudFieldsQuery(fields string) url.Values {
	q := url.Values{}
	q.Set("fields", fields)
	return q
}
