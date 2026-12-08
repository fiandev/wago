package app

import (
	"context"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/wa"
)

// CreateLabel creates or updates a WhatsApp label on the session.
func (a *App) CreateLabel(ctx context.Context, sessionID, labelID, name string, colorID *int32) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	lc, err := featureClient[wa.LabelsClient](c, "labels")
	if err != nil {
		return err
	}
	var cid int32
	if colorID != nil {
		cid = *colorID
	}
	return lc.CreateLabel(ctx, labelID, name, cid)
}

// DeleteLabel deletes a WhatsApp label on the session.
func (a *App) DeleteLabel(ctx context.Context, sessionID, labelID string) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	lc, err := featureClient[wa.LabelsClient](c, "labels")
	if err != nil {
		return err
	}
	return lc.DeleteLabel(ctx, labelID)
}

// SetChatLabel adds or removes a label on a chat.
func (a *App) SetChatLabel(ctx context.Context, sessionID, labelID, rawChatJID string, labeled bool) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	lc, err := featureClient[wa.LabelsClient](c, "labels")
	if err != nil {
		return err
	}
	jid, err := model.ParseJID(rawChatJID)
	if err != nil {
		return err
	}
	return lc.SetChatLabel(ctx, labelID, jid.String(), labeled)
}

// SetMessageLabel adds or removes a label on a single message.
func (a *App) SetMessageLabel(ctx context.Context, sessionID, labelID, rawChatJID, messageID string, labeled bool) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	lc, err := featureClient[wa.LabelsClient](c, "labels")
	if err != nil {
		return err
	}
	jid, err := model.ParseJID(rawChatJID)
	if err != nil {
		return err
	}
	return lc.SetMessageLabel(ctx, labelID, jid.String(), messageID, labeled)
}

// SetQuickReply creates or updates a WhatsApp Business quick reply.
func (a *App) SetQuickReply(ctx context.Context, sessionID string, params model.QuickReplyParams) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	lc, err := featureClient[wa.LabelsClient](c, "labels")
	if err != nil {
		return err
	}
	return lc.SetQuickReply(ctx, params)
}

// DeleteQuickReply deletes a WhatsApp Business quick reply.
func (a *App) DeleteQuickReply(ctx context.Context, sessionID, id string) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	lc, err := featureClient[wa.LabelsClient](c, "labels")
	if err != nil {
		return err
	}
	return lc.DeleteQuickReply(ctx, id)
}

// SetLinkPreviewsDisabled toggles outgoing link preview generation for the account.
func (a *App) SetLinkPreviewsDisabled(ctx context.Context, sessionID string, disabled bool) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	lc, err := featureClient[wa.LabelsClient](c, "labels")
	if err != nil {
		return err
	}
	return lc.SetLinkPreviewsDisabled(ctx, disabled)
}
