package wa

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/fiandev/wago/internal/model"
)

// SendRichPayload wraps a rich message payload with hydrated reply context.
type SendRichPayload struct {
	Payload any
	Reply   *model.ReplyContext
}

// SendCTAURLPayload bundles SendCTAURLParams with optional pre-fetched header image bytes.
type SendCTAURLPayload struct {
	Params      model.SendCTAURLParams
	HeaderImage []byte
	HeaderMime  string
}

func (w *whatsmeowClient) SendRichMessage(ctx context.Context, to string, payload any) (string, error) {
	jid, err := types.ParseJID(to)
	if err != nil {
		return "", &model.InvalidJIDError{Raw: to}
	}
	msg, err := w.buildRichMessage(ctx, to, payload)
	if err != nil {
		return "", err
	}
	resp, err := w.client.SendMessage(ctx, jid, msg)
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

func (w *whatsmeowClient) buildRichMessage(ctx context.Context, to string, payload any) (*waE2E.Message, error) {
	var reply *model.ReplyContext
	if env, ok := payload.(SendRichPayload); ok {
		reply = env.Reply
		payload = env.Payload
	}
	switch p := payload.(type) {
	case model.SendButtonsParams:
		btns := make([]*waE2E.ButtonsMessage_Button, 0, len(p.Buttons))
		for _, b := range p.Buttons {
			btns = append(btns, &waE2E.ButtonsMessage_Button{
				ButtonID: proto.String(b.ButtonID),
				ButtonText: &waE2E.ButtonsMessage_Button_ButtonText{
					DisplayText: proto.String(b.DisplayText),
				},
				Type: waE2E.ButtonsMessage_Button_RESPONSE.Enum(),
			})
		}
		bm := &waE2E.ButtonsMessage{
			ContentText: proto.String(p.ContentText),
			FooterText:  p.Footer,
			Buttons:     btns,
			HeaderType:  waE2E.ButtonsMessage_TEXT.Enum(),
			ContextInfo: buildMediaContextInfo(to, p.ReplyTo, reply, nil),
		}
		if p.HeaderText != nil && *p.HeaderText != "" {
			bm.Header = &waE2E.ButtonsMessage_Text{Text: *p.HeaderText}
		}
		return &waE2E.Message{ButtonsMessage: bm}, nil

	case model.SendListParams:
		secs := make([]*waE2E.ListMessage_Section, 0, len(p.Sections))
		for _, s := range p.Sections {
			rows := make([]*waE2E.ListMessage_Row, 0, len(s.Rows))
			for _, r := range s.Rows {
				rows = append(rows, &waE2E.ListMessage_Row{
					RowID:       proto.String(r.RowID),
					Title:       proto.String(r.Title),
					Description: r.Description,
				})
			}
			secs = append(secs, &waE2E.ListMessage_Section{
				Title: proto.String(s.Title),
				Rows:  rows,
			})
		}
		return &waE2E.Message{
			ListMessage: &waE2E.ListMessage{
				Title:       proto.String(p.Title),
				Description: proto.String(p.Description),
				ButtonText:  proto.String(p.ButtonText),
				FooterText:  p.Footer,
				ListType:    waE2E.ListMessage_SINGLE_SELECT.Enum(),
				Sections:    secs,
				ContextInfo: buildMediaContextInfo(to, p.ReplyTo, reply, nil),
			},
		}, nil

	case model.SendInteractiveParams:
		btns := make([]*waE2E.InteractiveMessage_NativeFlowMessage_NativeFlowButton, 0, len(p.Buttons))
		for _, b := range p.Buttons {
			btns = append(btns, &waE2E.InteractiveMessage_NativeFlowMessage_NativeFlowButton{
				Name:             proto.String(b.Name),
				ButtonParamsJSON: proto.String(b.ButtonParamsJSON),
			})
		}
		im := &waE2E.InteractiveMessage{
			Body: &waE2E.InteractiveMessage_Body{Text: proto.String(p.BodyText)},
			InteractiveMessage: &waE2E.InteractiveMessage_NativeFlowMessage_{
				NativeFlowMessage: &waE2E.InteractiveMessage_NativeFlowMessage{
					Buttons: btns,
				},
			},
			ContextInfo: buildMediaContextInfo(to, p.ReplyTo, reply, p.FakeReply),
		}
		if p.FooterText != nil {
			im.Footer = &waE2E.InteractiveMessage_Footer{Text: p.FooterText}
		}
		inner := &waE2E.Message{InteractiveMessage: im}
		if p.ViewOnce {
			return &waE2E.Message{
				ViewOnceMessageV2: &waE2E.FutureProofMessage{Message: inner},
			}, nil
		}
		return inner, nil

	case SendCTAURLPayload:
		merchant := p.Params.URL
		if p.Params.MerchantURL != nil && *p.Params.MerchantURL != "" {
			merchant = *p.Params.MerchantURL
		}
		btnParams, _ := json.Marshal(map[string]string{
			"display_text": p.Params.DisplayText,
			"url":          p.Params.URL,
			"merchant_url": merchant,
		})
		headerTitle := p.Params.DisplayText
		if p.Params.HeaderText != nil && *p.Params.HeaderText != "" {
			headerTitle = *p.Params.HeaderText
		}
		hdr := &waE2E.InteractiveMessage_Header{
			Title:              proto.String(headerTitle),
			HasMediaAttachment: proto.Bool(len(p.HeaderImage) > 0),
		}
		if len(p.HeaderImage) > 0 {
			up, err := w.client.Upload(ctx, p.HeaderImage, whatsmeow.MediaImage)
			if err != nil {
				return nil, err
			}
			hdr.Media = &waE2E.InteractiveMessage_Header_ImageMessage{
				ImageMessage: &waE2E.ImageMessage{
					URL:           &up.URL,
					DirectPath:    &up.DirectPath,
					MediaKey:      up.MediaKey,
					FileSHA256:    up.FileSHA256,
					FileEncSHA256: up.FileEncSHA256,
					FileLength:    proto.Uint64(uint64(len(p.HeaderImage))),
					Mimetype:      proto.String(p.HeaderMime),
				},
			}
		}
		im := &waE2E.InteractiveMessage{
			Header: hdr,
			Body:   &waE2E.InteractiveMessage_Body{Text: proto.String(p.Params.BodyText)},
			InteractiveMessage: &waE2E.InteractiveMessage_NativeFlowMessage_{
				NativeFlowMessage: &waE2E.InteractiveMessage_NativeFlowMessage{
					Buttons: []*waE2E.InteractiveMessage_NativeFlowMessage_NativeFlowButton{
						{
							Name:             proto.String("cta_url"),
							ButtonParamsJSON: proto.String(string(btnParams)),
						},
					},
					MessageParamsJSON: proto.String(`{"tag":"cta_url"}`),
				},
			},
			ContextInfo: buildMediaContextInfo(to, p.Params.ReplyTo, reply, nil),
		}
		if p.Params.FooterText != nil {
			im.Footer = &waE2E.InteractiveMessage_Footer{Text: p.Params.FooterText}
		}
		return &waE2E.Message{InteractiveMessage: im}, nil

	case model.SendQuickReplyParams:
		if len(p.Buttons) == 0 {
			return nil, &model.BadRequestError{Message: "buttons must contain 1 to 3 items"}
		}
		btns := make([]*waE2E.InteractiveMessage_NativeFlowMessage_NativeFlowButton, 0, len(p.Buttons))
		for _, b := range p.Buttons {
			bp, _ := json.Marshal(map[string]string{
				"display_text": b.DisplayText,
				"id":           b.ID,
			})
			btns = append(btns, &waE2E.InteractiveMessage_NativeFlowMessage_NativeFlowButton{
				Name:             proto.String("quick_reply"),
				ButtonParamsJSON: proto.String(string(bp)),
			})
		}
		im := &waE2E.InteractiveMessage{
			Body: &waE2E.InteractiveMessage_Body{Text: proto.String(p.BodyText)},
			InteractiveMessage: &waE2E.InteractiveMessage_NativeFlowMessage_{
				NativeFlowMessage: &waE2E.InteractiveMessage_NativeFlowMessage{Buttons: btns},
			},
			ContextInfo: buildMediaContextInfo(to, p.ReplyTo, reply, nil),
		}
		if p.FooterText != nil {
			im.Footer = &waE2E.InteractiveMessage_Footer{Text: p.FooterText}
		}
		return &waE2E.Message{InteractiveMessage: im}, nil

	case model.SendButtonsResponseParams:
		return &waE2E.Message{
			ButtonsResponseMessage: &waE2E.ButtonsResponseMessage{
				SelectedButtonID: proto.String(p.SelectedButtonID),
				Response: &waE2E.ButtonsResponseMessage_SelectedDisplayText{
					SelectedDisplayText: p.SelectedDisplayText,
				},
				Type:        waE2E.ButtonsResponseMessage_DISPLAY_TEXT.Enum(),
				ContextInfo: buildMediaContextInfo(to, p.ReplyTo, reply, nil),
			},
		}, nil

	case model.SendListResponseParams:
		return &waE2E.Message{
			ListResponseMessage: &waE2E.ListResponseMessage{
				Title:       proto.String(p.Title),
				Description: p.Description,
				ListType:    waE2E.ListResponseMessage_SINGLE_SELECT.Enum(),
				SingleSelectReply: &waE2E.ListResponseMessage_SingleSelectReply{
					SelectedRowID: proto.String(p.SelectedRowID),
				},
				ContextInfo: buildMediaContextInfo(to, p.ReplyTo, reply, nil),
			},
		}, nil

	case model.SendInteractiveResponseParams:
		ver := p.Version
		if ver == 0 {
			ver = 3
		}
		ir := &waE2E.InteractiveResponseMessage{
			InteractiveResponseMessage: &waE2E.InteractiveResponseMessage_NativeFlowResponseMessage_{
				NativeFlowResponseMessage: &waE2E.InteractiveResponseMessage_NativeFlowResponseMessage{
					Name:       proto.String(p.Name),
					ParamsJSON: proto.String(p.ParamsJSON),
					Version:    proto.Int32(ver),
				},
			},
			ContextInfo: buildMediaContextInfo(to, p.ReplyTo, reply, nil),
		}
		if p.BodyText != nil {
			ir.Body = &waE2E.InteractiveResponseMessage_Body{Text: p.BodyText}
		}
		return &waE2E.Message{InteractiveResponseMessage: ir}, nil

	case model.SendTemplateButtonReplyParams:
		return &waE2E.Message{
			TemplateButtonReplyMessage: &waE2E.TemplateButtonReplyMessage{
				SelectedID:          proto.String(p.SelectedID),
				SelectedDisplayText: proto.String(p.SelectedDisplayText),
				SelectedIndex:       p.SelectedIndex,
				ContextInfo:         buildMediaContextInfo(to, p.ReplyTo, reply, nil),
			},
		}, nil

	case model.SendCommentParams:
		targetChat := to
		if p.TargetChatJID != nil && *p.TargetChatJID != "" {
			targetChat = *p.TargetChatJID
		}
		return &waE2E.Message{
			CommentMessage: &waE2E.CommentMessage{
				Message: &waE2E.Message{
					ExtendedTextMessage: &waE2E.ExtendedTextMessage{
						Text: proto.String(p.Text),
					},
				},
				TargetMessageKey: &waCommon.MessageKey{
					RemoteJID:   proto.String(targetChat),
					ID:          proto.String(p.TargetMessageID),
					FromMe:      proto.Bool(false),
					Participant: p.TargetParticipant,
				},
			},
		}, nil

	case model.SendPollUpdateParams:
		var encPayload, encIV []byte
		if p.EncPayload != nil {
			encPayload, _ = base64.StdEncoding.DecodeString(*p.EncPayload)
		}
		if p.EncIV != nil {
			encIV, _ = base64.StdEncoding.DecodeString(*p.EncIV)
		}
		return &waE2E.Message{
			PollUpdateMessage: &waE2E.PollUpdateMessage{
				PollCreationMessageKey: &waCommon.MessageKey{
					RemoteJID: proto.String(to),
					ID:        proto.String(p.PollMessageID),
					FromMe:    proto.Bool(false),
				},
				Vote: &waE2E.PollEncValue{
					EncPayload: encPayload,
					EncIV:      encIV,
				},
				SenderTimestampMS: proto.Int64(time.Now().UTC().UnixMilli()),
			},
		}, nil

	case model.SendHighlyStructuredParams:
		return &waE2E.Message{
			HighlyStructuredMessage: &waE2E.HighlyStructuredMessage{
				Namespace:   proto.String(p.Namespace),
				ElementName: proto.String(p.ElementName),
				Params:      p.Params,
				FallbackLg:  p.FallbackLG,
				FallbackLc:  p.FallbackLC,
			},
		}, nil

	case model.SendOrderParams:
		var st *waE2E.OrderMessage_OrderStatus
		if p.Status != nil {
			switch strings.ToLower(*p.Status) {
			case "inquiry":
				st = waE2E.OrderMessage_INQUIRY.Enum()
			case "accepted":
				st = waE2E.OrderMessage_ACCEPTED.Enum()
			case "declined":
				st = waE2E.OrderMessage_DECLINED.Enum()
			}
		}
		return &waE2E.Message{
			OrderMessage: &waE2E.OrderMessage{
				OrderID:           proto.String(p.OrderID),
				ItemCount:         p.ItemCount,
				Status:            st,
				Message:           p.Message,
				OrderTitle:        p.OrderTitle,
				SellerJID:         p.SellerJID,
				Token:             p.Token,
				TotalAmount1000:   p.TotalAmount1000,
				TotalCurrencyCode: p.TotalCurrencyCode,
				ContextInfo:       buildMediaContextInfo(to, p.ReplyTo, reply, nil),
			},
		}, nil

	case model.SendInvoiceParams:
		var attType *waE2E.InvoiceMessage_AttachmentType
		if p.AttachmentType != nil {
			switch strings.ToLower(*p.AttachmentType) {
			case "image":
				attType = waE2E.InvoiceMessage_IMAGE.Enum()
			case "pdf":
				attType = waE2E.InvoiceMessage_PDF.Enum()
			}
		}
		return &waE2E.Message{
			InvoiceMessage: &waE2E.InvoiceMessage{
				Note:               p.Note,
				Token:              p.Token,
				AttachmentType:     attType,
				AttachmentMimetype: p.AttachmentMimetype,
			},
		}, nil

	case model.SendPaymentInviteParams:
		st := waE2E.PaymentInviteMessage_UNKNOWN
		if p.ServiceType != nil {
			st = waE2E.PaymentInviteMessage_ServiceType(*p.ServiceType)
		}
		return &waE2E.Message{
			PaymentInviteMessage: &waE2E.PaymentInviteMessage{
				ServiceType: st.Enum(),
			},
		}, nil

	case model.RequestPaymentParams:
		var noteMsg *waE2E.Message
		if p.Note != nil {
			noteMsg = &waE2E.Message{Conversation: p.Note}
		}
		return &waE2E.Message{
			RequestPaymentMessage: &waE2E.RequestPaymentMessage{
				CurrencyCodeIso4217: proto.String(p.CurrencyCode),
				Amount1000:          proto.Uint64(p.Amount1000),
				NoteMessage:         noteMsg,
				ExpiryTimestamp:     p.ExpiryTimestamp,
			},
		}, nil

	case model.SendPaymentParams:
		var noteMsg *waE2E.Message
		if p.Note != nil {
			noteMsg = &waE2E.Message{Conversation: p.Note}
		}
		var reqKey *waCommon.MessageKey
		if p.RequestMessageID != nil && *p.RequestMessageID != "" {
			reqKey = &waCommon.MessageKey{
				RemoteJID: proto.String(to),
				ID:        p.RequestMessageID,
				FromMe:    proto.Bool(false),
			}
		}
		return &waE2E.Message{
			SendPaymentMessage: &waE2E.SendPaymentMessage{
				NoteMessage:       noteMsg,
				RequestMessageKey: reqKey,
				TransactionData:   p.TransactionData,
			},
		}, nil

	case model.CancelPaymentRequestParams:
		return &waE2E.Message{
			CancelPaymentRequestMessage: &waE2E.CancelPaymentRequestMessage{
				Key: &waCommon.MessageKey{
					RemoteJID: proto.String(to),
					ID:        proto.String(p.RequestMessageID),
					FromMe:    proto.Bool(true),
				},
			},
		}, nil

	case model.DeclinePaymentRequestParams:
		return &waE2E.Message{
			DeclinePaymentRequestMessage: &waE2E.DeclinePaymentRequestMessage{
				Key: &waCommon.MessageKey{
					RemoteJID: proto.String(to),
					ID:        proto.String(p.RequestMessageID),
					FromMe:    proto.Bool(false),
				},
			},
		}, nil

	case model.SendScheduledCallParams:
		ct := waE2E.ScheduledCallCreationMessage_VOICE
		if strings.EqualFold(p.CallType, "video") {
			ct = waE2E.ScheduledCallCreationMessage_VIDEO
		}
		return &waE2E.Message{
			ScheduledCallCreationMessage: &waE2E.ScheduledCallCreationMessage{
				ScheduledTimestampMS: proto.Int64(p.ScheduledTimestampMs),
				CallType:             ct.Enum(),
				Title:                p.Title,
			},
		}, nil

	case model.SendScheduledCallEditParams:
		et := waE2E.ScheduledCallEditMessage_UNKNOWN
		if strings.EqualFold(p.EditType, "cancel") {
			et = waE2E.ScheduledCallEditMessage_CANCEL
		}
		return &waE2E.Message{
			ScheduledCallEditMessage: &waE2E.ScheduledCallEditMessage{
				Key: &waCommon.MessageKey{
					RemoteJID: proto.String(to),
					ID:        proto.String(p.ScheduledCallMessageID),
					FromMe:    proto.Bool(true),
				},
				EditType: et.Enum(),
			},
		}, nil

	default:
		return nil, fmt.Errorf("unsupported rich message payload %T", payload)
	}
}
