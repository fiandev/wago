package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/cloud"
	"github.com/fiandev/wago/internal/model"
)

// Cloud API commerce message sends (T6).
//
// The five endpoints build Meta's interactive payload themselves, POST it to
// the session's phone number id "/messages" and return the same
// MessageResponse the Web send endpoints use. Payload shapes, section/product
// limits and validation messages mirror src/api/cloud/{commerce,admin}/handlers.rs.

// --- request bodies -------------------------------------------------------

// cloudProductSectionBody is one titled group in a multi-product message.
type cloudProductSectionBody struct {
	Title              string   `json:"title" required:"true" example:"Best sellers"`
	ProductRetailerIDs []string `json:"product_retailer_ids" required:"true" example:"SKU-001,SKU-002"`
	_                  struct{} `json:"-" additionalProperties:"true"`
}

// cloudSendProductBody is POST /messages/product.
type cloudSendProductBody struct {
	To                string   `json:"to" required:"true" example:"6281234567890"`
	CatalogID         string   `json:"catalog_id" required:"true" example:"367025965434465"`
	ProductRetailerID string   `json:"product_retailer_id" required:"true" example:"SKU-001"`
	Body              *string  `json:"body,omitempty" nullable:"true"`
	Footer            *string  `json:"footer,omitempty" nullable:"true"`
	_                 struct{} `json:"-" additionalProperties:"true"`
}

// cloudSendProductListBody is POST /messages/product-list.
type cloudSendProductListBody struct {
	To        string                    `json:"to" required:"true" example:"6281234567890"`
	CatalogID string                    `json:"catalog_id" required:"true" example:"146265584024623"`
	Header    string                    `json:"header" required:"true" example:"Our picks for you"`
	Body      string                    `json:"body" required:"true" example:"Tap a product to see details"`
	Footer    *string                   `json:"footer,omitempty" nullable:"true"`
	Sections  []cloudProductSectionBody `json:"sections" required:"true"`
	_         struct{}                  `json:"-" additionalProperties:"true"`
}

// cloudSendCatalogBody is POST /messages/catalog.
type cloudSendCatalogBody struct {
	To                         string   `json:"to" required:"true" example:"6281234567890"`
	Body                       string   `json:"body" required:"true" example:"Browse our catalog and order right here in the chat."`
	Footer                     *string  `json:"footer,omitempty" nullable:"true"`
	ThumbnailProductRetailerID *string  `json:"thumbnail_product_retailer_id,omitempty" nullable:"true"`
	_                          struct{} `json:"-" additionalProperties:"true"`
}

// cloudSendOrderDetailsBody is POST /messages/order-details.
type cloudSendOrderDetailsBody struct {
	To         string   `json:"to" required:"true"`
	Region     *string  `json:"region,omitempty" nullable:"true" doc:"IN (default) or SG; the two regions nest the message differently."`
	Header     anyJSON  `json:"header,omitempty"`
	Body       string   `json:"body" required:"true"`
	Footer     *string  `json:"footer,omitempty" nullable:"true"`
	Parameters anyJSON  `json:"parameters" required:"true"`
	_          struct{} `json:"-" additionalProperties:"true"`
}

// cloudSendOrderStatusBody is POST /messages/order-status.
type cloudSendOrderStatusBody struct {
	To          string   `json:"to" required:"true"`
	Body        string   `json:"body" required:"true"`
	ReferenceID string   `json:"reference_id" required:"true"`
	Status      string   `json:"status" required:"true"`
	Description *string  `json:"description,omitempty" nullable:"true"`
	_           struct{} `json:"-" additionalProperties:"true"`
}

// --- huma inputs/outputs --------------------------------------------------

type cloudSendProductInput struct {
	SessionID string `path:"session_id"`
	Body      cloudSendProductBody
}

type cloudSendProductListInput struct {
	SessionID string `path:"session_id"`
	Body      cloudSendProductListBody
}

type cloudSendCatalogInput struct {
	SessionID string `path:"session_id"`
	Body      cloudSendCatalogBody
}

type cloudSendOrderDetailsInput struct {
	SessionID string `path:"session_id"`
	Body      cloudSendOrderDetailsBody
}

type cloudSendOrderStatusInput struct {
	SessionID string `path:"session_id"`
	Body      cloudSendOrderStatusBody
}

// cloudMessageSendOutput carries the same MessageResponse shape as the Web
// sends.
type cloudMessageSendOutput struct {
	Body model.MessageResponse
}

// --- Meta payload shapes --------------------------------------------------

type cloudTextObject struct {
	Text string `json:"text"`
}

type cloudProductItem struct {
	ProductRetailerID string `json:"product_retailer_id"`
}

type cloudProductSection struct {
	Title        string             `json:"title"`
	ProductItems []cloudProductItem `json:"product_items"`
}

type cloudInteractiveAction struct {
	Name              string                `json:"name,omitempty"`
	CatalogID         string                `json:"catalog_id,omitempty"`
	ProductRetailerID string                `json:"product_retailer_id,omitempty"`
	Sections          []cloudProductSection `json:"sections,omitempty"`
	Parameters        any                   `json:"parameters,omitempty"`
}

type cloudInteractive struct {
	Type         string                    `json:"type"`
	Header       any                       `json:"header,omitempty"`
	Body         *cloudTextObject          `json:"body,omitempty"`
	Footer       *cloudTextObject          `json:"footer,omitempty"`
	Action       *cloudInteractiveAction   `json:"action,omitempty"`
	OrderDetails *cloudOrderDetailsContent `json:"order_details,omitempty"`
}

type cloudOrderDetailsContent struct {
	Header any              `json:"header,omitempty"`
	Body   cloudTextObject  `json:"body"`
	Footer *cloudTextObject `json:"footer,omitempty"`
	Action any              `json:"action"`
}

type cloudInteractiveEnvelope struct {
	MessagingProduct string           `json:"messaging_product"`
	RecipientType    string           `json:"recipient_type"`
	To               string           `json:"to"`
	Type             string           `json:"type"`
	Interactive      cloudInteractive `json:"interactive"`
}

type cloudCatalogThumbnailParameters struct {
	ThumbnailProductRetailerID string `json:"thumbnail_product_retailer_id"`
}

type cloudOrderStatusOrder struct {
	Status      string  `json:"status"`
	Description *string `json:"description,omitempty"`
}

type cloudOrderStatusParameters struct {
	ReferenceID string                `json:"reference_id"`
	Order       cloudOrderStatusOrder `json:"order"`
}

// --- helpers --------------------------------------------------------------

// cloudGraphRecipient normalises a request recipient into the digits Meta's
// Graph "to" field expects. It mirrors Rust's JID parsing: a full JID keeps its
// user part, and every non-digit is dropped (so "+62..." and
// "62...@s.whatsapp.net" both become "62..."). A value with no digits at all
// is rejected before any outbound call.
func cloudGraphRecipient(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if at := strings.IndexByte(trimmed, '@'); at >= 0 {
		trimmed = trimmed[:at]
	}
	var digits strings.Builder
	for _, r := range trimmed {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	if digits.Len() == 0 {
		return "", &model.InvalidJIDError{Raw: raw}
	}
	return digits.String(), nil
}

// cloudHeaderValue keeps an optional header object verbatim; absent, empty and
// explicit JSON null all mean "no header", matching serde's Option<Value>.
func cloudHeaderValue(raw anyJSON) any {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	return json.RawMessage(trimmed)
}

// cloudJSONObject returns raw when it is a JSON object. Rust checks
// Value::is_object for order-details parameters.
func cloudJSONObject(raw anyJSON) (json.RawMessage, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, false
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &object); err != nil {
		return nil, false
	}
	return json.RawMessage(trimmed), true
}

func cloudMessageEnvelope(to string, interactive cloudInteractive) cloudInteractiveEnvelope {
	return cloudInteractiveEnvelope{
		MessagingProduct: "whatsapp",
		RecipientType:    "individual",
		To:               to,
		Type:             "interactive",
		Interactive:      interactive,
	}
}

func cloudMessageSent(raw json.RawMessage, to string) model.MessageResponse {
	var resp struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}
	_ = json.Unmarshal(raw, &resp)
	id := ""
	if len(resp.Messages) > 0 {
		id = resp.Messages[0].ID
	}
	return model.MessageResponse{
		MessageID: id,
		Timestamp: time.Now().UTC().Unix(),
		To:        to,
	}
}

// cloudPostInteractive sends an already-shaped payload to the session's
// "/messages" endpoint.
func cloudPostInteractive(ctx context.Context, sc *cloud.SessionClient, payload any) (json.RawMessage, error) {
	return sc.Post(ctx, sc.MessagesPath(), nil, payload)
}

// --- payload builders -----------------------------------------------------

func cloudProductPayload(r cloudSendProductBody, to string) cloudInteractiveEnvelope {
	interactive := cloudInteractive{
		Type: "product",
		Action: &cloudInteractiveAction{
			CatalogID:         r.CatalogID,
			ProductRetailerID: r.ProductRetailerID,
		},
	}
	if r.Body != nil {
		interactive.Body = &cloudTextObject{Text: *r.Body}
	}
	if r.Footer != nil {
		interactive.Footer = &cloudTextObject{Text: *r.Footer}
	}
	return cloudMessageEnvelope(to, interactive)
}

func validateCloudProductList(sections []cloudProductSectionBody) error {
	if len(sections) == 0 || len(sections) > cloudCommerceMaxSections {
		return &model.BadRequestError{Message: fmt.Sprintf(
			"sections must contain between 1 and %d entries", cloudCommerceMaxSections)}
	}
	total := 0
	for _, section := range sections {
		total += len(section.ProductRetailerIDs)
	}
	if total > cloudCommerceMaxProducts {
		return &model.BadRequestError{Message: fmt.Sprintf(
			"at most %d products per message, got %d", cloudCommerceMaxProducts, total)}
	}
	for _, section := range sections {
		if strings.TrimSpace(section.Title) == "" || len(section.ProductRetailerIDs) == 0 {
			return &model.BadRequestError{Message: "every section needs a title and at least one product"}
		}
	}
	return nil
}

func cloudProductListPayload(r cloudSendProductListBody, to string) cloudInteractiveEnvelope {
	sections := make([]cloudProductSection, 0, len(r.Sections))
	for _, section := range r.Sections {
		items := make([]cloudProductItem, 0, len(section.ProductRetailerIDs))
		for _, id := range section.ProductRetailerIDs {
			items = append(items, cloudProductItem{ProductRetailerID: id})
		}
		sections = append(sections, cloudProductSection{Title: section.Title, ProductItems: items})
	}
	interactive := cloudInteractive{
		Type: "product_list",
		Header: &struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}{Type: "text", Text: r.Header},
		Body: &cloudTextObject{Text: r.Body},
		Action: &cloudInteractiveAction{
			CatalogID: r.CatalogID,
			Sections:  sections,
		},
	}
	if r.Footer != nil {
		interactive.Footer = &cloudTextObject{Text: *r.Footer}
	}
	return cloudMessageEnvelope(to, interactive)
}

func cloudCatalogPayload(r cloudSendCatalogBody, to string) cloudInteractiveEnvelope {
	action := &cloudInteractiveAction{Name: "catalog_message"}
	if r.ThumbnailProductRetailerID != nil {
		action.Parameters = cloudCatalogThumbnailParameters{
			ThumbnailProductRetailerID: *r.ThumbnailProductRetailerID,
		}
	}
	interactive := cloudInteractive{
		Type:   "catalog_message",
		Body:   &cloudTextObject{Text: r.Body},
		Action: action,
	}
	if r.Footer != nil {
		interactive.Footer = &cloudTextObject{Text: *r.Footer}
	}
	return cloudMessageEnvelope(to, interactive)
}

func cloudOrderDetailsPayload(r cloudSendOrderDetailsBody, to string) (cloudInteractiveEnvelope, error) {
	region := "IN"
	if r.Region != nil {
		region = *r.Region
	}
	if region != "IN" && region != "SG" {
		return cloudInteractiveEnvelope{}, &model.BadRequestError{Message: "region must be one of IN, SG"}
	}
	parameters, ok := cloudJSONObject(r.Parameters)
	if !ok {
		return cloudInteractiveEnvelope{}, &model.BadRequestError{Message: "parameters must be an object"}
	}

	header := cloudHeaderValue(r.Header)
	body := cloudTextObject{Text: r.Body}
	var footer *cloudTextObject
	if r.Footer != nil {
		footer = &cloudTextObject{Text: *r.Footer}
	}

	if region == "SG" {
		interactive := cloudInteractive{
			Type: "order_details",
			OrderDetails: &cloudOrderDetailsContent{
				Header: header,
				Body:   body,
				Footer: footer,
				Action: parameters,
			},
		}
		return cloudMessageEnvelope(to, interactive), nil
	}

	interactive := cloudInteractive{
		Type:   "order_details",
		Header: header,
		Body:   &body,
		Footer: footer,
		Action: &cloudInteractiveAction{
			Name:       "review_and_pay",
			Parameters: parameters,
		},
	}
	return cloudMessageEnvelope(to, interactive), nil
}

func cloudOrderStatusPayload(r cloudSendOrderStatusBody, to string) cloudInteractiveEnvelope {
	interactive := cloudInteractive{
		Type: "order_status",
		Body: &cloudTextObject{Text: r.Body},
		Action: &cloudInteractiveAction{
			Name: "review_order",
			Parameters: cloudOrderStatusParameters{
				ReferenceID: r.ReferenceID,
				Order: cloudOrderStatusOrder{
					Status:      r.Status,
					Description: r.Description,
				},
			},
		},
	}
	return cloudMessageEnvelope(to, interactive)
}

// --- routes ---------------------------------------------------------------

func registerCloudSendRoutes(api huma.API, a *app.App) {
	huma.Register(api, cloudOperation("send_product", http.MethodPost,
		"/api/v1/sessions/{session_id}/messages/product"),
		func(ctx context.Context, in *cloudSendProductInput) (*cloudMessageSendOutput, error) {
			to, err := cloudGraphRecipient(in.Body.To)
			if err != nil {
				return nil, MapError(a.Logger, err)
			}
			sc, err := a.CloudClient(ctx, in.SessionID)
			if err != nil {
				return nil, MapError(a.Logger, err)
			}
			raw, err := cloudPostInteractive(ctx, sc, cloudProductPayload(in.Body, to))
			if err != nil {
				return nil, MapError(a.Logger, cloudCommerceError(err))
			}
			return &cloudMessageSendOutput{Body: cloudMessageSent(raw, to)}, nil
		})

	huma.Register(api, cloudOperation("send_product_list", http.MethodPost,
		"/api/v1/sessions/{session_id}/messages/product-list"),
		func(ctx context.Context, in *cloudSendProductListInput) (*cloudMessageSendOutput, error) {
			if err := validateCloudProductList(in.Body.Sections); err != nil {
				return nil, MapError(a.Logger, err)
			}
			to, err := cloudGraphRecipient(in.Body.To)
			if err != nil {
				return nil, MapError(a.Logger, err)
			}
			sc, err := a.CloudClient(ctx, in.SessionID)
			if err != nil {
				return nil, MapError(a.Logger, err)
			}
			raw, err := cloudPostInteractive(ctx, sc, cloudProductListPayload(in.Body, to))
			if err != nil {
				return nil, MapError(a.Logger, cloudCommerceError(err))
			}
			return &cloudMessageSendOutput{Body: cloudMessageSent(raw, to)}, nil
		})

	huma.Register(api, cloudOperation("send_catalog", http.MethodPost,
		"/api/v1/sessions/{session_id}/messages/catalog"),
		func(ctx context.Context, in *cloudSendCatalogInput) (*cloudMessageSendOutput, error) {
			to, err := cloudGraphRecipient(in.Body.To)
			if err != nil {
				return nil, MapError(a.Logger, err)
			}
			sc, err := a.CloudClient(ctx, in.SessionID)
			if err != nil {
				return nil, MapError(a.Logger, err)
			}
			raw, err := cloudPostInteractive(ctx, sc, cloudCatalogPayload(in.Body, to))
			if err != nil {
				return nil, MapError(a.Logger, cloudCommerceError(err))
			}
			return &cloudMessageSendOutput{Body: cloudMessageSent(raw, to)}, nil
		})

	huma.Register(api, cloudOperation("send_order_details", http.MethodPost,
		"/api/v1/sessions/{session_id}/messages/order-details"),
		func(ctx context.Context, in *cloudSendOrderDetailsInput) (*cloudMessageSendOutput, error) {
			to, err := cloudGraphRecipient(in.Body.To)
			if err != nil {
				return nil, MapError(a.Logger, err)
			}
			payload, err := cloudOrderDetailsPayload(in.Body, to)
			if err != nil {
				return nil, MapError(a.Logger, err)
			}
			sc, err := a.CloudClient(ctx, in.SessionID)
			if err != nil {
				return nil, MapError(a.Logger, err)
			}
			raw, err := cloudPostInteractive(ctx, sc, payload)
			if err != nil {
				return nil, MapError(a.Logger, cloudCommerceError(err))
			}
			return &cloudMessageSendOutput{Body: cloudMessageSent(raw, to)}, nil
		})

	huma.Register(api, cloudOperation("send_order_status", http.MethodPost,
		"/api/v1/sessions/{session_id}/messages/order-status"),
		func(ctx context.Context, in *cloudSendOrderStatusInput) (*cloudMessageSendOutput, error) {
			to, err := cloudGraphRecipient(in.Body.To)
			if err != nil {
				return nil, MapError(a.Logger, err)
			}
			sc, err := a.CloudClient(ctx, in.SessionID)
			if err != nil {
				return nil, MapError(a.Logger, err)
			}
			raw, err := cloudPostInteractive(ctx, sc, cloudOrderStatusPayload(in.Body, to))
			if err != nil {
				return nil, MapError(a.Logger, cloudCommerceError(err))
			}
			return &cloudMessageSendOutput{Body: cloudMessageSent(raw, to)}, nil
		})
}
