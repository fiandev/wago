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

// Cloud API message sends owned by T8: send_template and send_typing.
//
// Both build Meta's Graph payload themselves (see src/cloud/client.rs
// send_template and src/api/cloud/admin/handlers.rs send_typing), POST it to
// the session's "{phone_number_id}/messages" and reuse the Cloud API guard so a
// whatsapp_web session fails with 400 "Not a whatsapp_cloud session".
//
// The other nine /messages/* operations are not dispatched by the Cloud API
// yet; they return the shared 501 deferred envelope for a Cloud session while
// Web sessions keep their existing behaviour.

// cloudSendTemplateBody mirrors the frozen SendTemplateRequest schema.
// components is an already-shaped Cloud API component array; it is kept as raw
// JSON so callers can pass Meta's payload verbatim (an absent value becomes
// null, matching Rust's serde_json::Value default).
type cloudSendTemplateBody struct {
	To           string           `json:"to" required:"true" example:"559999999999"`
	Name         string           `json:"name" required:"true" example:"order_confirmation"`
	LanguageCode string           `json:"language_code" required:"true" example:"en_US"`
	Components   *json.RawMessage `json:"components,omitempty"`
	_            struct{}         `json:"-" additionalProperties:"true"`
}

type cloudSendTemplateInput struct {
	SessionID string `path:"session_id"`
	Body      cloudSendTemplateBody
}

// cloudTypingBody mirrors the frozen TypingIndicatorRequest schema.
type cloudTypingBody struct {
	MessageID string   `json:"message_id" required:"true" example:"wamid.HBgLMTU1NTEyMzQ1NjcVAgASGBQzQTZ"`
	_         struct{} `json:"-" additionalProperties:"true"`
}

type cloudTypingInput struct {
	SessionID string `path:"session_id"`
	Body      cloudTypingBody
}

type cloudTemplateLanguage struct {
	Code string `json:"code"`
}

type cloudTemplateObject struct {
	Name       string                `json:"name"`
	Language   cloudTemplateLanguage `json:"language"`
	Components json.RawMessage       `json:"components"`
}

type cloudTemplatePayload struct {
	MessagingProduct string              `json:"messaging_product"`
	RecipientType    string              `json:"recipient_type"`
	To               string              `json:"to"`
	Type             string              `json:"type"`
	Template         cloudTemplateObject `json:"template"`
}

type cloudTypingIndicator struct {
	Type string `json:"type"`
}

type cloudTypingPayload struct {
	MessagingProduct string               `json:"messaging_product"`
	Status           string               `json:"status"`
	MessageID        string               `json:"message_id"`
	TypingIndicator  cloudTypingIndicator `json:"typing_indicator"`
}

// cloudDeferredMessageOp returns the shared 501 envelope when sessionID is a
// whatsapp_cloud session. Web sessions pass through unchanged.
func cloudDeferredMessageOp(ctx context.Context, a *app.App, sessionID, operationID string) error {
	isCloud, err := a.IsCloudSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if !isCloud {
		return nil
	}
	return &model.DeferredError{
		Feature: "Cloud message operation " + operationID,
		Reason:  "only send_text, send_template and cloud typing are implemented for whatsapp_cloud sessions",
	}
}

func registerMessagesCloudRoutes(api huma.API, a *app.App) {
	huma.Register(api, cloudOperation("send_template", http.MethodPost,
		"/api/v1/sessions/{session_id}/messages/template"),
		func(ctx context.Context, in *cloudSendTemplateInput) (*cloudMessageSendOutput, error) {
			if strings.TrimSpace(in.Body.To) == "" ||
				strings.TrimSpace(in.Body.Name) == "" ||
				strings.TrimSpace(in.Body.LanguageCode) == "" {
				return nil, MapError(a.Logger, &model.BadRequestError{
					Message: "to, name and language_code are required",
				})
			}
			to, err := cloudGraphRecipient(in.Body.To)
			if err != nil {
				return nil, MapError(a.Logger, err)
			}
			sc, err := a.CloudClient(ctx, in.SessionID)
			if err != nil {
				return nil, MapError(a.Logger, err)
			}
			var components json.RawMessage
			if in.Body.Components != nil {
				components = *in.Body.Components
			}
			payload := cloudTemplatePayload{
				MessagingProduct: "whatsapp",
				RecipientType:    "individual",
				To:               to,
				Type:             "template",
				Template: cloudTemplateObject{
					Name:       in.Body.Name,
					Language:   cloudTemplateLanguage{Code: in.Body.LanguageCode},
					Components: components,
				},
			}
			raw, err := sc.Post(ctx, sc.MessagesPath(), nil, payload)
			if err != nil {
				return nil, MapError(a.Logger, cloudCommerceError(err))
			}
			return &cloudMessageSendOutput{Body: cloudMessageSent(raw, to)}, nil
		})

	// send_typing already exists in the frozen document (the Web chatstate
	// operation), so it is mounted through registerFrozen.
	registerFrozen(api, cloudOperation("send_typing", http.MethodPost,
		"/api/v1/sessions/{session_id}/cloud/typing"),
		func(ctx context.Context, in *cloudTypingInput) (*cloudRawOutput, error) {
			sc, err := a.CloudClient(ctx, in.SessionID)
			if err != nil {
				return nil, MapError(a.Logger, err)
			}
			payload := cloudTypingPayload{
				MessagingProduct: "whatsapp",
				Status:           "read",
				MessageID:        in.Body.MessageID,
				TypingIndicator:  cloudTypingIndicator{Type: "text"},
			}
			raw, err := sc.Post(ctx, sc.MessagesPath(), nil, payload)
			if err != nil {
				return nil, MapError(a.Logger, cloudCommerceError(err))
			}
			return &cloudRawOutput{Body: raw}, nil
		})
}
