package app

import (
	"context"
	"time"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/wa"
)

// SendRich sends any rich/interactive/payment/scheduled-call message through the standard
// outbound pipeline (session check, JID/LID resolve, new-chat limit, auto-presence, history).
func (a *App) SendRich(ctx context.Context, sessionID, rawTo, msgType string, payload any, historyBody, replyTo *string, admitNewChat bool) (model.SendResponse, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.SendResponse{}, err
	}
	to, err := resolveTargetJID(ctx, c, rawTo)
	if err != nil {
		return model.SendResponse{}, err
	}

	if cta, ok := payload.(model.SendCTAURLParams); ok {
		var imgBytes []byte
		var imgMime string
		if cta.Image != nil {
			imgBytes, imgMime, err = a.resolveMediaData(ctx, *cta.Image, defaultMimetype(model.MediaTypeImage))
			if err != nil {
				return model.SendResponse{}, err
			}
		}
		payload = wa.SendCTAURLPayload{
			Params:      cta,
			HeaderImage: imgBytes,
			HeaderMime:  imgMime,
		}
	}

	var recorded bool
	if admitNewChat {
		recorded, err = a.admitNewChatForSend(ctx, sessionID, to, rawTo)
		if err != nil {
			return model.SendResponse{}, err
		}
	}

	a.applyAutoPresence(ctx, c, to)
	rc, err := a.resolveReplyContext(ctx, sessionID, c, to, replyTo, nil, nil)
	if err != nil {
		if recorded {
			_ = a.DB.ForgetNewChat(ctx, sessionID, to)
		}
		return model.SendResponse{}, err
	}
	if rc != nil {
		payload = wa.SendRichPayload{
			Payload: payload,
			Reply:   rc,
		}
	}
	msgID, err := c.SendRichMessage(ctx, to, payload)
	if err != nil {
		if recorded {
			_ = a.DB.ForgetNewChat(ctx, sessionID, to)
		}
		return model.SendResponse{}, err
	}

	a.recordOutgoingHistory(ctx, sessionID, msgID, to, msgType, historyBody, replyTo, quotedSender(rc))
	now := time.Now().UTC().Unix()
	return model.SendResponse{
		Status:    "sent",
		MessageID: &msgID,
		Timestamp: &now,
		To:        &to,
	}, nil
}
