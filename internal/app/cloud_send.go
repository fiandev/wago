package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/fiandev/wago/internal/cloud"
	"github.com/fiandev/wago/internal/model"
)

// Cloud API send dispatch for the provider-neutral /messages/* surface.
//
// The Cloud path mirrors src/api/shared/messages/handlers/text.rs::execute_text:
// when a session has cloud credentials the request never touches the WhatsApp
// Web client; the Graph payload is built here and POSTed to
// "{phone_number_id}/messages". Everything else in the Web send pipeline
// (scheduling, new-chat limit, auto-presence, history ingestion) stays where it
// already is.

// cloudSessionClient resolves a Cloud client when sessionID belongs to a
// whatsapp_cloud session. ok is false for every other provider (including an
// unknown session) so callers fall through to the existing Web path unchanged.
func (a *App) cloudSessionClient(ctx context.Context, sessionID string) (*cloud.SessionClient, bool, error) {
	sess, err := a.DB.GetSession(ctx, sessionID)
	if err != nil {
		return nil, false, err
	}
	if sess == nil || sess.Provider != model.ProviderCloud {
		return nil, false, nil
	}
	sc, err := a.CloudClient(ctx, sessionID)
	if err != nil {
		return nil, false, err
	}
	return sc, true, nil
}

// IsCloudSession reports whether sessionID is a whatsapp_cloud session. An
// unknown session is reported as false so callers keep their existing
// not-found handling; only store errors are surfaced.
func (a *App) IsCloudSession(ctx context.Context, sessionID string) (bool, error) {
	sess, err := a.DB.GetSession(ctx, sessionID)
	if err != nil {
		return false, err
	}
	return sess != nil && sess.Provider == model.ProviderCloud, nil
}

// cloudRecipient normalises a request recipient into the digit string Meta's
// Graph "to" field expects. It mirrors the Web JID parser: a full JID keeps its
// user part and every non-digit is dropped, so "+62 812-3456" and
// "628123456@s.whatsapp.net" both become "628123456". A value with no digits is
// rejected before any outbound call.
func cloudRecipient(raw string) (string, error) {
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

type cloudTextPayload struct {
	MessagingProduct string           `json:"messaging_product"`
	RecipientType    string           `json:"recipient_type"`
	To               string           `json:"to"`
	Type             string           `json:"type"`
	Text             cloudTextContent `json:"text"`
	Context          *cloudMessageRef `json:"context,omitempty"`
}

type cloudTextContent struct {
	PreviewURL bool   `json:"preview_url"`
	Body       string `json:"body"`
}

type cloudMessageRef struct {
	MessageID string `json:"message_id"`
}

// cloudSendText posts one text message through the Cloud API, ingests the
// outgoing message into history best effort exactly like the Web path and
// returns the shared SendResponse shape. Mentions and fake replies have no
// Cloud API equivalent and are ignored, matching the Rust dispatcher.
func (a *App) cloudSendText(ctx context.Context, sessionID string, sc *cloud.SessionClient, rawTo string, params model.SendTextParams) (model.SendResponse, error) {
	to, err := cloudRecipient(rawTo)
	if err != nil {
		return model.SendResponse{}, err
	}

	payload := cloudTextPayload{
		MessagingProduct: "whatsapp",
		RecipientType:    "individual",
		To:               to,
		Type:             "text",
		Text: cloudTextContent{
			PreviewURL: params.LinkPreview,
			Body:       params.Text,
		},
	}
	if params.ReplyTo != nil {
		payload.Context = &cloudMessageRef{MessageID: *params.ReplyTo}
	}

	raw, err := sc.Post(ctx, sc.MessagesPath(), nil, payload)
	if err != nil {
		return model.SendResponse{}, cloudSendError(err)
	}

	messageID := cloudMessageID(raw)
	body := params.Text
	a.recordOutgoingHistory(ctx, sessionID, messageID, to, "text", &body, params.ReplyTo, nil)

	ts := time.Now().UTC().Unix()
	return model.SendResponse{
		Status:    "sent",
		MessageID: &messageID,
		Timestamp: &ts,
		To:        &to,
	}, nil
}

// cloudMessageID extracts Meta's messages[0].id from a Graph send response.
func cloudMessageID(raw json.RawMessage) string {
	var resp struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}
	_ = json.Unmarshal(raw, &resp)
	if len(resp.Messages) == 0 {
		return ""
	}
	return resp.Messages[0].ID
}

// cloudSendError maps a Graph failure the same way the Cloud send handlers do:
// a Meta 4xx becomes waxum's 400 with Meta's message; 5xx and transport
// failures stay 500.
func cloudSendError(err error) error {
	var apiErr *cloud.APIError
	if errors.As(err, &apiErr) {
		if apiErr.Status >= 400 && apiErr.Status < 500 {
			return &model.BadRequestError{Message: apiErr.Error()}
		}
	}
	return fmt.Errorf("Meta call failed: %w", err)
}
