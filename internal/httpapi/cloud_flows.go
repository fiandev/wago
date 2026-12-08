package httpapi

// Cloud API Flows (T7): Flow management (ordinary Graph CRUD under
// /cloud/flows), Flow sending, endpoint metrics, Flow JSON upload, migration,
// endpoint configuration and the Flows public key.
//
// Every management route is a thin pass-through to one Graph API call,
// mirroring src/api/cloud/flows/handlers.rs and src/api/cloud/admin/handlers.rs:
// path IDs go through cloud.ValidateGraphID, request bodies are validated like
// Rust does, and Meta's JSON is returned unchanged except where Rust re-shapes
// it (send_flow returns MessageResponse, configure_flow_endpoint returns its
// own response object).
//
// The unauthenticated Data Exchange handler lives in cloud_raw_flow.go and the
// RSA-OAEP / AES-GCM envelope in internal/cloud/flows_crypto.go.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/cloud"
	"github.com/fiandev/wago/internal/netguard"
)

const cloudFlowsBasePath = "/api/v1/sessions/{session_id}/cloud"

// --- request bodies -------------------------------------------------------

// cloudCreateFlowBody is POST /cloud/flows.
type cloudCreateFlowBody struct {
	_ struct{} `json:"-" additionalProperties:"true"`

	Name        string   `json:"name" required:"true"`
	Categories  []string `json:"categories" required:"true"`
	CloneFlowID *string  `json:"clone_flow_id,omitempty" nullable:"true"`
}

// cloudUpdateFlowMetadataBody is POST /cloud/flows/{flow_id}. Every field is
// optional; Rust forwards only the ones present.
type cloudUpdateFlowMetadataBody struct {
	_ struct{} `json:"-" additionalProperties:"true"`

	Name        *string   `json:"name,omitempty" nullable:"true"`
	Categories  *[]string `json:"categories,omitempty" nullable:"true"`
	EndpointURI *string   `json:"endpoint_uri,omitempty" nullable:"true"`
}

// cloudSendFlowBody is POST /cloud/flows/{flow_id}/send.
type cloudSendFlowBody struct {
	_ struct{} `json:"-" additionalProperties:"true"`

	To         string  `json:"to" required:"true" example:"6281234567890"`
	FlowCTA    string  `json:"flow_cta" required:"true" example:"Book now"`
	Body       string  `json:"body" required:"true" example:"Pick a time slot for your appointment"`
	Header     *string `json:"header,omitempty" nullable:"true"`
	Footer     *string `json:"footer,omitempty" nullable:"true"`
	FlowToken  *string `json:"flow_token,omitempty" nullable:"true"`
	Mode       *string `json:"mode,omitempty" nullable:"true"`
	FlowAction *string `json:"flow_action,omitempty" nullable:"true"`
	Screen     *string `json:"screen,omitempty" nullable:"true"`
	Data       anyJSON `json:"data,omitempty"`
}

// cloudMigrateFlowsBody is POST /cloud/flows-migrate.
type cloudMigrateFlowsBody struct {
	_ struct{} `json:"-" additionalProperties:"true"`

	SourceWABAID    string    `json:"source_waba_id" required:"true"`
	SourceFlowNames *[]string `json:"source_flow_names,omitempty" nullable:"true"`
}

// cloudConfigureFlowEndpointBody is POST /cloud/flow-endpoint.
type cloudConfigureFlowEndpointBody struct {
	_ struct{} `json:"-" additionalProperties:"true"`

	PrivateKey *string `json:"private_key,omitempty" nullable:"true"`
	ForwardURL *string `json:"forward_url,omitempty" nullable:"true"`
}

// --- huma inputs/outputs --------------------------------------------------

type cloudInSessionCreateFlow struct {
	SessionID string `path:"session_id"`
	Body      cloudCreateFlowBody
}

type cloudInSessionUpdateFlowMetadata struct {
	SessionID string `path:"session_id"`
	FlowID    string `path:"flow_id"`
	Body      cloudUpdateFlowMetadataBody
}

type cloudInSessionUpdateFlowJSON struct {
	SessionID string `path:"session_id"`
	FlowID    string `path:"flow_id"`
	Body      anyJSON
}

type cloudInSessionSendFlow struct {
	SessionID string `path:"session_id"`
	FlowID    string `path:"flow_id"`
	Body      cloudSendFlowBody
}

type cloudInSessionMigrateFlows struct {
	SessionID string `path:"session_id"`
	Body      cloudMigrateFlowsBody
}

type cloudInSessionConfigureFlowEndpoint struct {
	SessionID string `path:"session_id"`
	Body      cloudConfigureFlowEndpointBody
}

// cloudConfigureFlowEndpointResponse is the Rust ConfigureFlowEndpointResponse
// shape: the SPKI public key registered with Meta, the URL to set as the Flow's
// endpoint_uri, and Meta's raw key-registration response.
type cloudConfigureFlowEndpointResponse struct {
	PublicKey    string          `json:"public_key"`
	EndpointPath string          `json:"endpoint_path"`
	MetaResponse json.RawMessage `json:"meta_response"`
}

type cloudConfigureFlowEndpointOutput struct {
	Body cloudConfigureFlowEndpointResponse
}

// --- helpers --------------------------------------------------------------

// cloudFlowPathID validates one Flow path parameter as a Graph ID.
func cloudFlowPathID(raw, what string) (string, error) {
	if cloud.ValidateGraphID(raw) != nil {
		return "", apiErr(http.StatusBadRequest, "invalid "+what)
	}
	return raw, nil
}

// cloudFlowWABA returns the session's stored WABA ID after validating it as a
// Graph ID. A malformed or missing value must never reach a Graph path.
func cloudFlowWABA(sc *cloud.SessionClient) (string, error) {
	return cloudAnalyticsWABA(sc)
}

// cloudFlowOneOf mirrors Rust's one_of.
func cloudFlowOneOf(value string, allowed []string, field string) error {
	for _, candidate := range allowed {
		if value == candidate {
			return nil
		}
	}
	return apiErr(http.StatusBadRequest, fmt.Sprintf("%s must be one of %s", field, joinStrings(allowed)))
}

func joinStrings(values []string) string {
	out := ""
	for i, v := range values {
		if i > 0 {
			out += ", "
		}
		out += v
	}
	return out
}

// cloudFlowJSONMultipart builds the FLOW_JSON upload body. It is assembled by
// hand rather than through cloud.Multipart because Meta expects the file part to
// carry Content-Type: application/json (cloud.Multipart hard-codes
// application/octet-stream for parts).
func cloudFlowJSONMultipart(flowJSON []byte) (body []byte, contentType string, err error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if err := mw.WriteField("name", "flow.json"); err != nil {
		return nil, "", err
	}
	if err := mw.WriteField("asset_type", "FLOW_JSON"); err != nil {
		return nil, "", err
	}
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", `form-data; name="file"; filename="flow.json"`)
	header.Set("Content-Type", "application/json")
	part, err := mw.CreatePart(header)
	if err != nil {
		return nil, "", err
	}
	if _, err := part.Write(flowJSON); err != nil {
		return nil, "", err
	}
	if err := mw.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), mw.FormDataContentType(), nil
}

// cloudFlowMessagePayload builds the interactive.type="flow" message body per
// Meta's "Send Flow", mirroring Rust's flow_message_payload.
func cloudFlowMessagePayload(flowID string, in *cloudSendFlowBody) (any, error) {
	flowAction := "navigate"
	if in.FlowAction != nil {
		flowAction = *in.FlowAction
	}
	mode := "published"
	if in.Mode != nil {
		mode = *in.Mode
	}
	if flowAction != "navigate" && flowAction != "data_exchange" {
		return nil, apiErr(http.StatusBadRequest, "flow_action must be navigate or data_exchange")
	}
	if mode != "published" && mode != "draft" {
		return nil, apiErr(http.StatusBadRequest, "mode must be published or draft")
	}

	parameters := map[string]any{
		"flow_message_version": "3",
		"flow_id":              flowID,
		"flow_cta":             in.FlowCTA,
		"flow_action":          flowAction,
		"mode":                 mode,
	}
	if in.FlowToken != nil {
		parameters["flow_token"] = *in.FlowToken
	}
	if flowAction == "navigate" {
		if in.Screen == nil {
			return nil, apiErr(http.StatusBadRequest, "screen is required when flow_action is navigate")
		}
		actionPayload := map[string]any{"screen": *in.Screen}
		if len(in.Data) > 0 {
			var data any
			if err := json.Unmarshal(in.Data, &data); err != nil {
				return nil, apiErr(http.StatusBadRequest, "data is invalid")
			}
			actionPayload["data"] = data
		}
		parameters["flow_action_payload"] = actionPayload
	}

	interactive := map[string]any{
		"type": "flow",
		"body": map[string]any{"text": in.Body},
		"action": map[string]any{
			"name":       "flow",
			"parameters": parameters,
		},
	}
	if in.Header != nil {
		interactive["header"] = map[string]any{"type": "text", "text": *in.Header}
	}
	if in.Footer != nil {
		interactive["footer"] = map[string]any{"text": *in.Footer}
	}

	return map[string]any{
		"messaging_product": "whatsapp",
		"recipient_type":    "individual",
		"to":                in.To,
		"type":              "interactive",
		"interactive":       interactive,
	}, nil
}

// cloudFlowMetricsFields validates metric/granularity/since/until and builds the
// Graph `fields` expansion.
func cloudFlowMetricsFields(in *cloudFlowMetricsInput) (string, error) {
	if err := cloudFlowOneOf(in.Metric, []string{
		"ENDPOINT_REQUEST_COUNT",
		"ENDPOINT_REQUEST_ERROR",
		"ENDPOINT_REQUEST_ERROR_RATE",
		"ENDPOINT_REQUEST_LATENCY_SECONDS_CEIL",
		"ENDPOINT_AVAILABILITY",
	}, "metric"); err != nil {
		return "", err
	}
	if err := cloudFlowOneOf(in.Granularity, []string{"DAY", "HOUR", "LIFETIME"}, "granularity"); err != nil {
		return "", err
	}
	field := "metric.name(" + in.Metric + ").granularity(" + in.Granularity + ")"
	for _, pair := range []struct{ name, value string }{{"since", in.Since}, {"until", in.Until}} {
		if pair.value == "" {
			// Huma cannot express an optional-empty-string query parameter, so
			// an explicitly empty value is treated as absent. Rust would see
			// Some("") and reject it as not YYYY-MM-DD.
			continue
		}
		if _, err := time.Parse("2006-01-02", pair.value); err != nil {
			return "", apiErr(http.StatusBadRequest, pair.name+" must be YYYY-MM-DD")
		}
		field += "." + pair.name + "(" + pair.value + ")"
	}
	return field, nil
}

// --- routes ---------------------------------------------------------------

func registerCloudFlowRoutes(api huma.API, a *app.App) {
	// 1. GET /cloud/flows
	huma.Register(api, cloudOperation("list_flows", http.MethodGet, cloudFlowsBasePath+"/flows"), func(ctx context.Context, in *cloudInSession) (*cloudRawOutput, error) {
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		waba, err := cloudFlowWABA(sc)
		if err != nil {
			return nil, err
		}
		raw, err := sc.Get(ctx, waba+"/flows", nil)
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 2. POST /cloud/flows
	huma.Register(api, cloudOperation("create_flow", http.MethodPost, cloudFlowsBasePath+"/flows"), func(ctx context.Context, in *cloudInSessionCreateFlow) (*cloudRawOutput, error) {
		if len(in.Body.Categories) == 0 {
			return nil, apiErr(http.StatusBadRequest, "categories must contain at least one category")
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		waba, err := cloudFlowWABA(sc)
		if err != nil {
			return nil, err
		}
		categories, err := json.Marshal(in.Body.Categories)
		if err != nil {
			return nil, apiErr(http.StatusBadRequest, "invalid categories")
		}
		fields := map[string]string{
			"name":       in.Body.Name,
			"categories": string(categories),
		}
		if in.Body.CloneFlowID != nil {
			fields["clone_flow_id"] = *in.Body.CloneFlowID
		}
		raw, err := sc.PostMultipart(ctx, waba+"/flows", nil, &cloud.Multipart{Fields: fields})
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 3. POST /cloud/flows-migrate
	huma.Register(api, cloudOperation("migrate_flows", http.MethodPost, cloudFlowsBasePath+"/flows-migrate"), func(ctx context.Context, in *cloudInSessionMigrateFlows) (*cloudRawOutput, error) {
		source, err := cloudFlowPathID(in.Body.SourceWABAID, "source_waba_id")
		if err != nil {
			return nil, err
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		waba, err := cloudFlowWABA(sc)
		if err != nil {
			return nil, err
		}
		fields := map[string]string{"source_waba_id": source}
		if in.Body.SourceFlowNames != nil {
			names, err := json.Marshal(*in.Body.SourceFlowNames)
			if err != nil {
				return nil, apiErr(http.StatusBadRequest, "invalid source_flow_names")
			}
			fields["source_flow_names"] = string(names)
		}
		raw, err := sc.PostMultipart(ctx, waba+"/migrate_flows", nil, &cloud.Multipart{Fields: fields})
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 4. GET /cloud/flows/{flow_id}
	huma.Register(api, cloudOperation("get_flow", http.MethodGet, cloudFlowsBasePath+"/flows/{flow_id}"), func(ctx context.Context, in *cloudInSessionFlow) (*cloudRawOutput, error) {
		flowID, err := cloudFlowPathID(in.FlowID, "flow_id")
		if err != nil {
			return nil, err
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		const fields = "id,name,categories,preview,status,validation_errors,json_version,data_api_version,data_channel_uri,health_status,whatsapp_business_account,application"
		raw, err := sc.Get(ctx, flowID, url.Values{"fields": []string{fields}})
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 5. POST /cloud/flows/{flow_id}
	huma.Register(api, cloudOperation("update_flow_metadata", http.MethodPost, cloudFlowsBasePath+"/flows/{flow_id}"), func(ctx context.Context, in *cloudInSessionUpdateFlowMetadata) (*cloudRawOutput, error) {
		flowID, err := cloudFlowPathID(in.FlowID, "flow_id")
		if err != nil {
			return nil, err
		}
		if in.Body.Name == nil && in.Body.Categories == nil && in.Body.EndpointURI == nil {
			return nil, apiErr(http.StatusBadRequest, "at least one of name, categories, endpoint_uri is required")
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		fields := make(map[string]string, 3)
		if in.Body.Name != nil {
			fields["name"] = *in.Body.Name
		}
		if in.Body.Categories != nil {
			categories, err := json.Marshal(*in.Body.Categories)
			if err != nil {
				return nil, apiErr(http.StatusBadRequest, "invalid categories")
			}
			fields["categories"] = string(categories)
		}
		if in.Body.EndpointURI != nil {
			fields["endpoint_uri"] = *in.Body.EndpointURI
		}
		raw, err := sc.PostMultipart(ctx, flowID, nil, &cloud.Multipart{Fields: fields})
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 6. DELETE /cloud/flows/{flow_id}
	huma.Register(api, cloudOperation("delete_flow", http.MethodDelete, cloudFlowsBasePath+"/flows/{flow_id}"), func(ctx context.Context, in *cloudInSessionFlow) (*cloudRawOutput, error) {
		flowID, err := cloudFlowPathID(in.FlowID, "flow_id")
		if err != nil {
			return nil, err
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		raw, err := sc.Delete(ctx, flowID, nil, nil)
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 7. GET /cloud/flows/{flow_id}/assets
	huma.Register(api, cloudOperation("get_flow_assets", http.MethodGet, cloudFlowsBasePath+"/flows/{flow_id}/assets"), func(ctx context.Context, in *cloudInSessionFlow) (*cloudRawOutput, error) {
		flowID, err := cloudFlowPathID(in.FlowID, "flow_id")
		if err != nil {
			return nil, err
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		raw, err := sc.Get(ctx, flowID+"/assets", nil)
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 8. POST /cloud/flows/{flow_id}/deprecate
	huma.Register(api, cloudOperation("deprecate_flow", http.MethodPost, cloudFlowsBasePath+"/flows/{flow_id}/deprecate"), func(ctx context.Context, in *cloudInSessionFlow) (*cloudRawOutput, error) {
		flowID, err := cloudFlowPathID(in.FlowID, "flow_id")
		if err != nil {
			return nil, err
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		raw, err := sc.Post(ctx, flowID+"/deprecate", nil, json.RawMessage("{}"))
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 9. PUT /cloud/flows/{flow_id}/json
	huma.Register(api, cloudOperation("update_flow_json", http.MethodPut, cloudFlowsBasePath+"/flows/{flow_id}/json"), func(ctx context.Context, in *cloudInSessionUpdateFlowJSON) (*cloudRawOutput, error) {
		flowID, err := cloudFlowPathID(in.FlowID, "flow_id")
		if err != nil {
			return nil, err
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, in.Body); err != nil {
			return nil, apiErr(http.StatusBadRequest, "invalid flow JSON: "+err.Error())
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		body, contentType, err := cloudFlowJSONMultipart(compact.Bytes())
		if err != nil {
			return nil, apiErr(http.StatusInternalServerError, "build flow JSON multipart: "+err.Error())
		}
		raw, err := sc.Do(ctx, cloud.Request{
			Method:      http.MethodPost,
			Path:        flowID + "/assets",
			RawBody:     body,
			ContentType: contentType,
		})
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 10. GET /cloud/flows/{flow_id}/metrics
	huma.Register(api, cloudOperation("flow_metrics", http.MethodGet, cloudFlowsBasePath+"/flows/{flow_id}/metrics"), func(ctx context.Context, in *cloudFlowMetricsInput) (*cloudRawOutput, error) {
		flowID, err := cloudFlowPathID(in.FlowID, "flow_id")
		if err != nil {
			return nil, err
		}
		fields, err := cloudFlowMetricsFields(in)
		if err != nil {
			return nil, err
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		raw, err := sc.Get(ctx, flowID, url.Values{"fields": []string{fields}})
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 11. POST /cloud/flows/{flow_id}/publish
	huma.Register(api, cloudOperation("publish_flow", http.MethodPost, cloudFlowsBasePath+"/flows/{flow_id}/publish"), func(ctx context.Context, in *cloudInSessionFlow) (*cloudRawOutput, error) {
		flowID, err := cloudFlowPathID(in.FlowID, "flow_id")
		if err != nil {
			return nil, err
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		raw, err := sc.Post(ctx, flowID+"/publish", nil, json.RawMessage("{}"))
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudRawOutput{Body: raw}, nil
	})

	// 12. POST /cloud/flows/{flow_id}/send
	huma.Register(api, cloudOperation("send_flow", http.MethodPost, cloudFlowsBasePath+"/flows/{flow_id}/send"), func(ctx context.Context, in *cloudInSessionSendFlow) (*cloudMessageSendOutput, error) {
		flowID, err := cloudFlowPathID(in.FlowID, "flow_id")
		if err != nil {
			return nil, err
		}
		payload, err := cloudFlowMessagePayload(flowID, &in.Body)
		if err != nil {
			return nil, err
		}
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		raw, err := sc.Post(ctx, sc.MessagesPath(), nil, payload)
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		return &cloudMessageSendOutput{Body: cloudMessageSent(raw, in.Body.To)}, nil
	})

	// 13. POST /cloud/flow-endpoint
	huma.Register(api, cloudOperation("configure_flow_endpoint", http.MethodPost, cloudFlowsBasePath+"/flow-endpoint"), func(ctx context.Context, in *cloudInSessionConfigureFlowEndpoint) (*cloudConfigureFlowEndpointOutput, error) {
		sc, err := cloudAnalyticsSession(ctx, a, in.SessionID)
		if err != nil {
			return nil, err
		}
		if in.Body.ForwardURL != nil {
			if _, err := netguard.ValidatePublicURL(ctx, *in.Body.ForwardURL); err != nil {
				return nil, apiErr(http.StatusBadRequest, err.Error())
			}
		}
		phone, err := cloudAnalyticsPhone(sc)
		if err != nil {
			return nil, err
		}

		var privatePEM, publicPEM string
		if in.Body.PrivateKey != nil {
			normalized, pub, bits, err := cloud.ParseFlowKeyPair(*in.Body.PrivateKey)
			if err != nil {
				return nil, apiErr(http.StatusBadRequest, "private_key is not a valid RSA PEM")
			}
			if bits < 2048 {
				return nil, apiErr(http.StatusBadRequest, "private_key must be at least 2048 bits")
			}
			privatePEM, publicPEM = normalized, pub
		} else {
			priv, _, err := cloud.GenerateFlowKeyPair()
			if err != nil {
				return nil, apiErr(http.StatusInternalServerError, "RSA key generation failed: "+err.Error())
			}
			pub, err := cloud.FlowPublicKey(priv)
			if err != nil {
				return nil, apiErr(http.StatusInternalServerError, err.Error())
			}
			privatePEM, publicPEM = priv, pub
		}

		raw, err := sc.PostMultipart(ctx, phone+"/whatsapp_business_encryption", nil, &cloud.Multipart{
			Fields: map[string]string{"business_public_key": publicPEM},
		})
		if err != nil {
			return nil, cloudAnalyticsGraphError(err)
		}
		if err := a.DB.SetFlowEndpoint(ctx, in.SessionID, privatePEM, in.Body.ForwardURL); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &cloudConfigureFlowEndpointOutput{Body: cloudConfigureFlowEndpointResponse{
			PublicKey:    publicPEM,
			EndpointPath: "/api/v1/sessions/" + in.SessionID + "/cloud/flow-endpoint/exchange",
			MetaResponse: raw,
		}}, nil
	})

	// 14. GET /cloud/flow-endpoint/public-key
	//
	// Unlike the Rust handler (which reads Meta's whatsapp_business_encryption
	// object), this returns the public half of the keypair stored on the
	// session, generating and persisting a fresh 2048-bit keypair on first use.
	// Repeated reads are byte-identical.
	huma.Register(api, cloudOperation("flow_public_key", http.MethodGet, cloudFlowsBasePath+"/flow-endpoint/public-key"), func(ctx context.Context, in *cloudInSession) (*cloudRawOutput, error) {
		if _, err := cloudAnalyticsSession(ctx, a, in.SessionID); err != nil {
			return nil, err
		}
		privatePEM, forwardURL, err := a.DB.GetFlowEndpoint(ctx, in.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if privatePEM == "" {
			privatePEM, _, err = cloud.GenerateFlowKeyPair()
			if err != nil {
				return nil, apiErr(http.StatusInternalServerError, "RSA key generation failed: "+err.Error())
			}
			if err := a.DB.SetFlowEndpoint(ctx, in.SessionID, privatePEM, forwardURL); err != nil {
				return nil, MapError(a.Logger, err)
			}
		}
		publicPEM, err := cloud.FlowPublicKey(privatePEM)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		body, err := json.Marshal(map[string]string{"public_key": publicPEM})
		if err != nil {
			return nil, apiErr(http.StatusInternalServerError, err.Error())
		}
		return &cloudRawOutput{Body: body}, nil
	})
}
