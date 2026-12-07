package app

import (
	"context"

	"github.com/fiandev/wago/internal/model"
)

// SearchAllMessages searches the gateway messages FTS index across all sessions (or one session filter).
func (a *App) SearchAllMessages(ctx context.Context, query string, sessionID *string, limit, offset int) (model.MessageSearchResponse, error) {
	hits, err := a.DB.SearchMessages(ctx, query, sessionID, limit, offset)
	if err != nil {
		return model.MessageSearchResponse{}, err
	}
	return model.MessageSearchResponse{
		Messages: hits,
		Count:    len(hits),
	}, nil
}

// SearchSessionMessages searches the gateway messages FTS index for a single session.
func (a *App) SearchSessionMessages(ctx context.Context, sessionID, query string, limit, offset int) (model.MessageSearchResponse, error) {
	if err := a.ensureSessionExists(ctx, sessionID); err != nil {
		return model.MessageSearchResponse{}, err
	}
	hits, err := a.DB.SearchMessages(ctx, query, &sessionID, limit, offset)
	if err != nil {
		return model.MessageSearchResponse{}, err
	}
	return model.MessageSearchResponse{
		Messages: hits,
		Count:    len(hits),
	}, nil
}

// ListSessionMessages returns cursor-paginated stored messages for a session.
func (a *App) ListSessionMessages(ctx context.Context, sessionID string, after *int64, limit int) (model.SessionMessagesResponse, error) {
	if err := a.ensureSessionExists(ctx, sessionID); err != nil {
		return model.SessionMessagesResponse{}, err
	}
	hits, nextCursor, err := a.DB.ListSessionMessages(ctx, sessionID, after, limit)
	if err != nil {
		return model.SessionMessagesResponse{}, err
	}
	return model.SessionMessagesResponse{
		Messages:   hits,
		Count:      len(hits),
		NextCursor: nextCursor,
	}, nil
}

// ListChatMessages returns messages for a specific chat in a session.
func (a *App) ListChatMessages(ctx context.Context, sessionID, rawChatJID string, limit, offset int) (model.MessageSearchResponse, error) {
	if err := a.ensureSessionExists(ctx, sessionID); err != nil {
		return model.MessageSearchResponse{}, err
	}
	parsed, err := model.ParseJID(rawChatJID)
	if err != nil {
		return model.MessageSearchResponse{}, err
	}
	hits, err := a.DB.ListChatMessages(ctx, sessionID, parsed.String(), limit, offset)
	if err != nil {
		return model.MessageSearchResponse{}, err
	}
	return model.MessageSearchResponse{
		Messages: hits,
		Count:    len(hits),
	}, nil
}
