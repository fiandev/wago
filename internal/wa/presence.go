package wa

import (
	"context"
	"fmt"

	"go.mau.fi/whatsmeow/types"

	"github.com/fiandev/wago/internal/model"
)

// PresenceClient exposes WhatsApp Web account presence and subscription operations.
type PresenceClient interface {
	SetPresence(ctx context.Context, status model.PresenceStatus) error
	SubscribePresence(ctx context.Context, jid string) error
}

var _ PresenceClient = (*whatsmeowClient)(nil)

func (w *whatsmeowClient) SetPresence(ctx context.Context, status model.PresenceStatus) error {
	var state types.Presence
	switch status {
	case model.PresenceAvailable:
		state = types.PresenceAvailable
	case model.PresenceUnavailable:
		state = types.PresenceUnavailable
	default:
		return &model.BadRequestError{Message: fmt.Sprintf("invalid presence status: %s", status)}
	}
	if err := w.client.SendPresence(ctx, state); err != nil {
		return fmt.Errorf("set presence: %w", err)
	}
	return nil
}

func (w *whatsmeowClient) SubscribePresence(ctx context.Context, rawJID string) error {
	parsed, err := types.ParseJID(rawJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: rawJID}
	}
	if err := w.client.SubscribePresence(ctx, parsed); err != nil {
		return fmt.Errorf("subscribe presence: %w", err)
	}
	return nil
}
