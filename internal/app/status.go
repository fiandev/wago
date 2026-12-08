package app

import (
	"context"
	"strings"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/wa"
)

const (
	defaultStatusBackgroundARGB uint32 = 0xFF007C6C
	statusBroadcastJID          string = "status@broadcast"
)

// PostTextStatus posts a text status/story update to contacts.
func (a *App) PostTextStatus(ctx context.Context, sessionID, text string, backgroundARGB *uint32, font *int32) (model.StatusPostResult, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.StatusPostResult{}, err
	}
	sc, err := featureClient[wa.StatusClient](c, "status")
	if err != nil {
		return model.StatusPostResult{}, err
	}
	argb := defaultStatusBackgroundARGB
	if backgroundARGB != nil {
		argb = *backgroundARGB
	}
	var fontIdx int32
	if font != nil {
		fontIdx = *font
	}
	res, err := sc.PostTextStatus(ctx, text, argb, fontIdx)
	if err != nil {
		return model.StatusPostResult{}, err
	}
	body := text
	a.recordOutgoingHistory(ctx, sessionID, res.MessageID, statusBroadcastJID, "text", &body, nil, nil)
	return res, nil
}

// PostImageStatus resolves and uploads an image and posts it as a status update.
func (a *App) PostImageStatus(ctx context.Context, sessionID string, image model.MediaData, caption *string) (model.StatusPostResult, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.StatusPostResult{}, err
	}
	sc, err := featureClient[wa.StatusClient](c, "status")
	if err != nil {
		return model.StatusPostResult{}, err
	}
	data, mimetype, err := a.resolveMediaData(ctx, image, defaultMimetype(model.MediaTypeImage))
	if err != nil {
		return model.StatusPostResult{}, err
	}
	res, err := sc.PostImageStatus(ctx, model.ImageStatusPayload{
		Data:     data,
		Mimetype: mimetype,
		Caption:  caption,
	})
	if err != nil {
		return model.StatusPostResult{}, err
	}
	a.recordOutgoingHistory(ctx, sessionID, res.MessageID, statusBroadcastJID, "image", caption, nil, nil)
	return res, nil
}

// SendStatusReaction reacts to another user's status update.
func (a *App) SendStatusReaction(ctx context.Context, sessionID, statusOwner, messageID, reaction string) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	sc, err := featureClient[wa.StatusClient](c, "status")
	if err != nil {
		return err
	}
	owner, err := model.ParseJID(statusOwner)
	if err != nil {
		return err
	}
	if strings.TrimSpace(messageID) == "" {
		return &model.BadRequestError{Message: "message_id must not be empty"}
	}
	return sc.SendStatusReaction(ctx, owner.String(), messageID, reaction)
}

// RevokeStatus revokes one of the session's own status updates for everyone.
func (a *App) RevokeStatus(ctx context.Context, sessionID, messageID string) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	sc, err := featureClient[wa.StatusClient](c, "status")
	if err != nil {
		return err
	}
	if strings.TrimSpace(messageID) == "" {
		return &model.BadRequestError{Message: "message_id must not be empty"}
	}
	if err := sc.RevokeStatus(ctx, messageID); err != nil {
		return err
	}
	if a.DB != nil {
		_ = a.DB.DeleteMessageRow(ctx, sessionID, statusBroadcastJID, messageID)
	}
	return nil
}
