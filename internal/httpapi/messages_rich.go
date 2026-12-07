package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
)

func registerRichSend[T any](
	api huma.API,
	a *app.App,
	sec []map[string][]string,
	opID, path, schedKind, msgType string,
	extract func(T) (to string, sendAt, body, replyTo *string, admitNewChat bool),
) {
	registerSendDispatch(api, a, schedKind, func(ctx context.Context, sid string, body T) (model.SendResponse, error) {
		to, _, text, replyTo, admit := extract(body)
		return a.SendRich(ctx, sid, to, msgType, body, text, replyTo, admit)
	})
	huma.Register(api, huma.Operation{
		OperationID: opID,
		Method:      http.MethodPost,
		Path:        path,
		Tags:        []string{"messages"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Body      T
	}) (*struct {
		Body model.SendResponse
	}, error) {
		to, sendAt, body, replyTo, admit := extract(input.Body)
		if sched, err := a.MaybeSchedule(ctx, input.SessionID, schedKind, sendAt, input.Body); err != nil {
			return nil, MapError(a.Logger, err)
		} else if sched != nil {
			return &struct {
				Body model.SendResponse
			}{Body: *sched}, nil
		}
		resp, err := a.SendRich(ctx, input.SessionID, to, msgType, input.Body, body, replyTo, admit)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body model.SendResponse
		}{Body: resp}, nil
	})
}

func registerRichMessageRoutes(api huma.API, a *app.App) {
	sec := []map[string][]string{{"bearer_auth": {}}}

	registerRichSend(api, a, sec, "send_buttons", "/api/v1/sessions/{session_id}/messages/buttons", "buttons", "buttons",
		func(r model.SendButtonsParams) (string, *string, *string, *string, bool) {
			return r.To, r.SendAt, &r.ContentText, r.ReplyTo, true
		})

	registerRichSend(api, a, sec, "send_buttons_response", "/api/v1/sessions/{session_id}/messages/buttons-response", "buttons-response", "buttons_response",
		func(r model.SendButtonsResponseParams) (string, *string, *string, *string, bool) {
			return r.To, r.SendAt, &r.SelectedDisplayText, r.ReplyTo, true
		})

	registerRichSend(api, a, sec, "send_list", "/api/v1/sessions/{session_id}/messages/list", "list", "list",
		func(r model.SendListParams) (string, *string, *string, *string, bool) {
			return r.To, r.SendAt, &r.Title, r.ReplyTo, true
		})

	registerRichSend(api, a, sec, "send_list_response", "/api/v1/sessions/{session_id}/messages/list-response", "list-response", "list_response",
		func(r model.SendListResponseParams) (string, *string, *string, *string, bool) {
			return r.To, r.SendAt, &r.Title, r.ReplyTo, true
		})

	registerRichSend(api, a, sec, "send_interactive", "/api/v1/sessions/{session_id}/messages/interactive", "interactive", "interactive",
		func(r model.SendInteractiveParams) (string, *string, *string, *string, bool) {
			return r.To, r.SendAt, &r.BodyText, r.ReplyTo, true
		})

	registerRichSend(api, a, sec, "send_interactive_response", "/api/v1/sessions/{session_id}/messages/interactive-response", "interactive-response", "interactive_response",
		func(r model.SendInteractiveResponseParams) (string, *string, *string, *string, bool) {
			return r.To, r.SendAt, r.BodyText, r.ReplyTo, true
		})

	registerRichSend(api, a, sec, "send_cta_url", "/api/v1/sessions/{session_id}/messages/cta-url", "cta-url", "cta_url",
		func(r model.SendCTAURLParams) (string, *string, *string, *string, bool) {
			return r.To, r.SendAt, &r.DisplayText, r.ReplyTo, true
		})

	registerRichSend(api, a, sec, "send_quick_reply", "/api/v1/sessions/{session_id}/messages/quick-reply", "quick-reply", "quick_reply",
		func(r model.SendQuickReplyParams) (string, *string, *string, *string, bool) {
			return r.To, r.SendAt, &r.BodyText, r.ReplyTo, true
		})

	registerRichSend(api, a, sec, "send_template_button_reply", "/api/v1/sessions/{session_id}/messages/template-button-reply", "template-button-reply", "template_button_reply",
		func(r model.SendTemplateButtonReplyParams) (string, *string, *string, *string, bool) {
			return r.To, r.SendAt, &r.SelectedDisplayText, r.ReplyTo, true
		})

	registerRichSend(api, a, sec, "send_comment", "/api/v1/sessions/{session_id}/messages/comment", "comment", "comment",
		func(r model.SendCommentParams) (string, *string, *string, *string, bool) {
			return r.To, r.SendAt, &r.Text, &r.TargetMessageID, true
		})

	registerRichSend(api, a, sec, "send_poll_update", "/api/v1/sessions/{session_id}/messages/poll-update", "poll-update", "poll_update",
		func(r model.SendPollUpdateParams) (string, *string, *string, *string, bool) {
			return r.To, r.SendAt, nil, &r.PollMessageID, false
		})

	registerRichSend(api, a, sec, "send_highly_structured", "/api/v1/sessions/{session_id}/messages/highly-structured", "highly-structured", "highly_structured",
		func(r model.SendHighlyStructuredParams) (string, *string, *string, *string, bool) {
			return r.To, r.SendAt, &r.ElementName, r.ReplyTo, true
		})

	registerRichSend(api, a, sec, "send_order", "/api/v1/sessions/{session_id}/messages/order", "order", "order",
		func(r model.SendOrderParams) (string, *string, *string, *string, bool) {
			return r.To, r.SendAt, r.Message, r.ReplyTo, true
		})

	registerRichSend(api, a, sec, "send_invoice", "/api/v1/sessions/{session_id}/messages/invoice", "invoice", "invoice",
		func(r model.SendInvoiceParams) (string, *string, *string, *string, bool) {
			return r.To, r.SendAt, r.Note, r.ReplyTo, true
		})

	registerRichSend(api, a, sec, "send_payment_invite", "/api/v1/sessions/{session_id}/messages/payment-invite", "payment-invite", "payment_invite",
		func(r model.SendPaymentInviteParams) (string, *string, *string, *string, bool) {
			return r.To, r.SendAt, nil, r.ReplyTo, true
		})

	registerRichSend(api, a, sec, "request_payment", "/api/v1/sessions/{session_id}/messages/request-payment", "request-payment", "request_payment",
		func(r model.RequestPaymentParams) (string, *string, *string, *string, bool) {
			return r.To, r.SendAt, r.Note, nil, true
		})

	registerRichSend(api, a, sec, "send_payment", "/api/v1/sessions/{session_id}/messages/send-payment", "send-payment", "send_payment",
		func(r model.SendPaymentParams) (string, *string, *string, *string, bool) {
			return r.To, r.SendAt, r.Note, r.RequestMessageID, true
		})

	registerRichSend(api, a, sec, "cancel_payment_request", "/api/v1/sessions/{session_id}/messages/cancel-payment", "cancel-payment", "cancel_payment",
		func(r model.CancelPaymentRequestParams) (string, *string, *string, *string, bool) {
			return r.To, r.SendAt, nil, &r.RequestMessageID, false
		})

	registerRichSend(api, a, sec, "decline_payment_request", "/api/v1/sessions/{session_id}/messages/decline-payment", "decline-payment", "decline_payment",
		func(r model.DeclinePaymentRequestParams) (string, *string, *string, *string, bool) {
			return r.To, r.SendAt, nil, &r.RequestMessageID, false
		})

	registerRichSend(api, a, sec, "send_scheduled_call", "/api/v1/sessions/{session_id}/messages/scheduled-call", "scheduled-call", "scheduled_call",
		func(r model.SendScheduledCallParams) (string, *string, *string, *string, bool) {
			return r.To, r.SendAt, r.Title, nil, true
		})

	registerRichSend(api, a, sec, "send_scheduled_call_edit", "/api/v1/sessions/{session_id}/messages/scheduled-call-edit", "scheduled-call-edit", "scheduled_call_edit",
		func(r model.SendScheduledCallEditParams) (string, *string, *string, *string, bool) {
			return r.To, r.SendAt, nil, &r.ScheduledCallMessageID, false
		})
}
