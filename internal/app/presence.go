package app

import (
	"context"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/wa"
)

// SetPresence updates the session's online presence status.
func (a *App) SetPresence(ctx context.Context, sessionID string, status model.PresenceStatus) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	pc, err := featureClient[wa.PresenceClient](c, "presence")
	if err != nil {
		return err
	}
	return pc.SetPresence(ctx, status)
}

// SubscribePresence subscribes to presence updates for the target JID.
func (a *App) SubscribePresence(ctx context.Context, sessionID, rawJID string) (string, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return "", err
	}
	pc, err := featureClient[wa.PresenceClient](c, "presence")
	if err != nil {
		return "", err
	}
	jid, err := model.ParseJID(rawJID)
	if err != nil {
		return "", err
	}
	resolved := jid.String()
	if err := pc.SubscribePresence(ctx, resolved); err != nil {
		return "", err
	}
	return resolved, nil
}
