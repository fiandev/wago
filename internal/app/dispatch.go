package app

import (
	"context"
	"fmt"

	"github.com/fiandev/wago/internal/model"
)

// SendHandler validates and executes one stored send body for a session.
// Validate decodes raw into the endpoint's request shape without sending.
type SendHandler struct {
	Validate func(raw []byte) error
	Send     func(ctx context.Context, sessionID string, raw []byte) (model.SendResponse, error)
}

// RegisterSendHandler registers the dispatch handler for a send endpoint key
// ("text", "image", ...), as used by the scheduler and blast worker.
func (a *App) RegisterSendHandler(endpoint string, h SendHandler) {
	a.sendMu.Lock()
	defer a.sendMu.Unlock()
	if a.sendHandlers == nil {
		a.sendHandlers = make(map[string]SendHandler)
	}
	a.sendHandlers[endpoint] = h
}

func (a *App) sendHandler(endpoint string) (SendHandler, bool) {
	a.sendMu.RLock()
	defer a.sendMu.RUnlock()
	h, ok := a.sendHandlers[endpoint]
	return h, ok
}

// ValidateSendBody checks that body fits the request shape of endpoint.
func (a *App) ValidateSendBody(endpoint string, raw []byte) error {
	h, ok := a.sendHandler(endpoint)
	if !ok {
		return fmt.Errorf("unknown scheduled endpoint: %s", endpoint)
	}
	if err := h.Validate(raw); err != nil {
		return fmt.Errorf("body does not fit the %s request shape: %w", endpoint, err)
	}
	return nil
}

// DispatchSend replays a stored send body through the endpoint's handler.
func (a *App) DispatchSend(ctx context.Context, sessionID, endpoint string, raw []byte) (model.SendResponse, error) {
	h, ok := a.sendHandler(endpoint)
	if !ok {
		return model.SendResponse{}, fmt.Errorf("unknown scheduled endpoint: %s", endpoint)
	}
	return h.Send(ctx, sessionID, raw)
}
