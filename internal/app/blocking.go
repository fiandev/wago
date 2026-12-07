package app

import (
	"context"

	"github.com/fiandev/wago/internal/model"
)

// GetBlocklist returns the JIDs currently blocked by the session.
func (a *App) GetBlocklist(ctx context.Context, sessionID string) ([]string, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	return c.GetBlocklist(ctx)
}

// SetBlocked blocks or unblocks a contact.
func (a *App) SetBlocked(ctx context.Context, sessionID, rawJID string, block bool) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	jid, err := model.ParseJID(rawJID)
	if err != nil {
		return err
	}
	return c.UpdateBlocklist(ctx, jid.String(), block)
}

// IsBlocked reports whether the contact is on the session blocklist.
func (a *App) IsBlocked(ctx context.Context, sessionID, rawJID string) (bool, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return false, err
	}
	jid, err := model.ParseJID(rawJID)
	if err != nil {
		return false, err
	}
	list, err := c.GetBlocklist(ctx)
	if err != nil {
		return false, err
	}
	want := jid.String()
	for _, item := range list {
		if item == want {
			return true, nil
		}
	}
	return false, nil
}

// RejectCall rejects an incoming call.
func (a *App) RejectCall(ctx context.Context, sessionID, from, callID string) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	jid, err := model.ParseJID(from)
	if err != nil {
		return err
	}
	return c.RejectCall(ctx, jid.String(), callID)
}
