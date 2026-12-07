package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
)

// cloudRawOutput is the single reusable response type for Cloud API
// pass-through operations: Meta's JSON is handed back to the caller verbatim.
// Feature agents only have to return the Graph response body.
type cloudRawOutput struct {
	Body json.RawMessage
}

// cloudPassthroughBody accepts any JSON object.
//
// The anonymous `_` field with `additionalProperties:"true"` mirrors serde's
// default behaviour of ignoring unknown fields (Rust request structs do not
// use `deny_unknown_fields`). Without the marker Huma would reject extra
// properties with a 422; the waxum contract must accept them. This is scoped
// to cloud bodies rather than flipping Huma's global default.
//
// Feature agents replace this with their real request struct and keep the
// marker so the field set can still grow without breaking callers.
type cloudPassthroughBody struct {
	_ struct{} `json:"-" additionalProperties:"true"`
}

// Path/query input shapes shared by the stub registrations. Feature agents may
// extend or replace these in their own group file, but the path fields must
// stay in sync with the frozen OpenAPI paths.

type cloudInSession struct {
	SessionID string `path:"session_id"`
}

type cloudInSessionBody struct {
	SessionID string `path:"session_id"`
	Body      cloudPassthroughBody
}

type cloudInSessionFlow struct {
	SessionID string `path:"session_id"`
	FlowID    string `path:"flow_id"`
}

type cloudInSessionFlowBody struct {
	SessionID string `path:"session_id"`
	FlowID    string `path:"flow_id"`
	Body      cloudPassthroughBody
}

type cloudInSessionCode struct {
	SessionID string `path:"session_id"`
	Code      string `path:"code"`
}

type cloudInSessionCodeBody struct {
	SessionID string `path:"session_id"`
	Code      string `path:"code"`
	Body      cloudPassthroughBody
}

type cloudInSessionTemplate struct {
	SessionID  string `path:"session_id"`
	TemplateID string `path:"template_id"`
}

type cloudInSessionTemplateBody struct {
	SessionID  string `path:"session_id"`
	TemplateID string `path:"template_id"`
	Body       cloudPassthroughBody
}

type cloudInSessionCreditLine struct {
	SessionID    string `path:"session_id"`
	CreditLineID string `path:"credit_line_id"`
}

type cloudInSessionAllocation struct {
	SessionID          string `path:"session_id"`
	AllocationConfigID string `path:"allocation_config_id"`
}

type cloudAnalyticsInput struct {
	SessionID    string `path:"session_id"`
	Start        int64  `query:"start" required:"true"`
	End          int64  `query:"end" required:"true"`
	Granularity  string `query:"granularity" required:"true"`
	PhoneNumbers string `query:"phone_numbers"`
	CountryCodes string `query:"country_codes"`
}

type cloudConversationAnalyticsInput struct {
	SessionID              string `path:"session_id"`
	Start                  int64  `query:"start" required:"true"`
	End                    int64  `query:"end" required:"true"`
	Granularity            string `query:"granularity" required:"true"`
	ConversationDirections string `query:"conversation_directions"`
	Dimensions             string `query:"dimensions"`
	ConversationCategories string `query:"conversation_categories"`
	ConversationTypes      string `query:"conversation_types"`
	PhoneNumbers           string `query:"phone_numbers"`
	CountryCodes           string `query:"country_codes"`
}

type cloudFlowMetricsInput struct {
	SessionID   string `path:"session_id"`
	FlowID      string `path:"flow_id"`
	Metric      string `query:"metric" required:"true"`
	Granularity string `query:"granularity" required:"true"`
	Since       string `query:"since"`
	Until       string `query:"until"`
}

type cloudListQRCodesInput struct {
	SessionID string `path:"session_id"`
	Format    string `query:"format"`
}

type cloudGetQRCodeInput struct {
	SessionID string `path:"session_id"`
	Code      string `path:"code"`
	Format    string `query:"format"`
}

type cloudListTemplatesInput struct {
	SessionID string `path:"session_id"`
	Name      string `query:"name"`
	Status    string `query:"status"`
	Category  string `query:"category"`
	Language  string `query:"language"`
	Limit     int64  `query:"limit"`
	After     string `query:"after"`
	Before    string `query:"before"`
}

type cloudDeleteTemplateInput struct {
	SessionID string `path:"session_id"`
	Name      string `query:"name" required:"true"`
	HSMID     string `query:"hsm_id"`
}

// frozenCloudOpIDs are operation IDs that already exist on another route in the
// live document (or share an ID inside the frozen spec). Huma panics on a
// duplicate OperationID, so these are registered through registerFrozen.
var frozenCloudOpIDs = map[string]struct{}{
	"send_typing":             {},
	"update_business_profile": {},
	"get_qr_code":             {},
}

func cloudSecurity() []map[string][]string {
	return []map[string][]string{{"bearer_auth": {}}}
}

func cloudOperation(id, method, path string) huma.Operation {
	return huma.Operation{
		OperationID: id,
		Method:      method,
		Path:        path,
		Tags:        []string{"cloud"},
		Security:    cloudSecurity(),
	}
}

func cloudDeferredError(opID string) error {
	return &model.DeferredError{
		Feature: "Cloud operation " + opID,
		Reason:  "it is implemented by a later cloud task",
	}
}

// registerCloudStub registers a 501 Not Implemented operation. Feature agents
// replace the body in their group file with a real handler that resolves
// app.CloudClient and returns a cloudRawOutput.
func registerCloudStub[I any](api huma.API, op huma.Operation) {
	handler := func(context.Context, *I) (*cloudRawOutput, error) {
		return nil, MapError(nil, cloudDeferredError(op.OperationID))
	}
	if _, frozen := frozenCloudOpIDs[op.OperationID]; frozen {
		registerFrozen(api, op, handler)
		return
	}
	huma.Register(api, op, handler)
}

// registerFrozen registers an operation whose OperationID already exists in the
// document under a unique temporary ID, then rewrites the emitted operation's
// ID back to the frozen contract value. Huma rejects duplicate IDs at
// registration time (see openapi.go AddOperation), so the rewrite is the only
// supported workaround without changing the emitted contract.
func registerFrozen[I any](api huma.API, op huma.Operation, handler func(context.Context, *I) (*cloudRawOutput, error)) {
	temp := op
	temp.OperationID = frozenTempID(op)
	huma.Register(api, temp, handler)

	item := api.OpenAPI().Paths[op.Path]
	if item == nil {
		panic("httpapi: frozen cloud operation path missing after registration: " + op.Path)
	}
	registered := cloudPathOperation(item, op.Method)
	if registered == nil {
		panic("httpapi: frozen cloud operation method missing after registration: " + op.Method + " " + op.Path)
	}
	registered.OperationID = op.OperationID
}

func cloudPathOperation(item *huma.PathItem, method string) *huma.Operation {
	switch method {
	case http.MethodGet:
		return item.Get
	case http.MethodPost:
		return item.Post
	case http.MethodPut:
		return item.Put
	case http.MethodPatch:
		return item.Patch
	case http.MethodDelete:
		return item.Delete
	case http.MethodHead:
		return item.Head
	case http.MethodOptions:
		return item.Options
	default:
		return nil
	}
}

func frozenTempID(op huma.Operation) string {
	replacer := strings.NewReplacer("/", "_", "{", "", "}", "", "-", "_")
	return op.OperationID + "__frozen_" + strings.ToLower(op.Method) + "_" + replacer.Replace(op.Path)
}

// registerCloudRoutes registers all 69 Cloud API operations. The per-task group
// files hold the stubs so eight feature agents can work in parallel without
// touching this file.
func registerCloudRoutes(api huma.API, a *app.App) {
	registerCloudConnectionRoutes(api, a)
	registerCloudAdminNumberRoutes(api, a)
	registerCloudAdminProfileRoutes(api, a)
	registerCloudAdminTemplateRoutes(api, a)
	registerCloudAdminAnalyticsRoutes(api, a)
	registerCloudCommerceRoutes(api, a)
	registerCloudSendRoutes(api, a)
	registerCloudFlowRoutes(api, a)
	registerMessagesCloudRoutes(api, a)
}
