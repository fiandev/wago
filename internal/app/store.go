package app

import (
	"context"
	"strings"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/wa"
)

func (a *App) resolveStoreChatKeys(ctx context.Context, c wa.SessionClient, sessionID, parsedJID string) []string {
	var aliases []string
	if c != nil {
		if resolved := c.ResolveLID(ctx, parsedJID); resolved != "" && resolved != parsedJID {
			aliases = append(aliases, resolved)
		}
		if cc, ok := c.(wa.ContactsClient); ok {
			if entry, err := cc.ResolveLIDEntry(ctx, parsedJID); err == nil && entry != nil {
				if entry.PhoneNumber != "" {
					aliases = append(aliases, entry.PhoneNumber+"@s.whatsapp.net")
				}
				if entry.LID != "" {
					aliases = append(aliases, entry.LID+"@lid")
				}
			}
		}
	}
	keys, err := a.DB.StoreChatKeyCandidates(ctx, sessionID, parsedJID, aliases...)
	if err != nil || len(keys) == 0 {
		return []string{parsedJID}
	}
	return keys
}

func splitCSVKinds(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if k := strings.TrimSpace(p); k != "" {
			out = append(out, k)
		}
	}
	return out
}

// StoreChats lists chats from the session's chat store.
func (a *App) StoreChats(ctx context.Context, sessionID string, includeArchived bool, limit int64) ([]model.WireChat, error) {
	if _, _, err := a.connectedSession(ctx, sessionID); err != nil {
		return nil, err
	}
	return a.DB.StoreListChats(ctx, sessionID, includeArchived, limit)
}

// StoreChat returns one chat by JID (or nil when unknown).
func (a *App) StoreChat(ctx context.Context, sessionID, rawJID string) (*model.WireChat, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	parsed, err := model.ParseJID(rawJID)
	if err != nil {
		return nil, err
	}
	keys := a.resolveStoreChatKeys(ctx, c, sessionID, parsed.String())
	return a.DB.StoreGetChat(ctx, sessionID, keys)
}

// StoreMessages returns a keyset-paginated page of messages for one chat, newest first.
func (a *App) StoreMessages(ctx context.Context, sessionID, rawJID string, beforeMs, beforeSeq *int64, limit int64) ([]model.WireMessage, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	parsed, err := model.ParseJID(rawJID)
	if err != nil {
		return nil, err
	}
	if beforeMs == nil || beforeSeq == nil {
		beforeMs = nil
		beforeSeq = nil
	}
	if limit < 1 {
		limit = 1
	} else if limit > 5000 {
		limit = 5000
	}
	keys := a.resolveStoreChatKeys(ctx, c, sessionID, parsed.String())
	return a.DB.StoreListMessages(ctx, sessionID, keys, beforeMs, beforeSeq, limit)
}

// StoreMessage returns one stored message by chat JID and message ID (or nil when unknown).
func (a *App) StoreMessage(ctx context.Context, sessionID, rawJID, msgID string) (*model.WireMessage, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	parsed, err := model.ParseJID(rawJID)
	if err != nil {
		return nil, err
	}
	keys := a.resolveStoreChatKeys(ctx, c, sessionID, parsed.String())
	m, _, err := a.DB.StoreGetMessage(ctx, sessionID, keys, msgID)
	return m, err
}

// StoreReactions returns reactions on one stored message.
func (a *App) StoreReactions(ctx context.Context, sessionID, rawJID, msgID string) ([]model.WireReaction, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	parsed, err := model.ParseJID(rawJID)
	if err != nil {
		return nil, err
	}
	keys := a.resolveStoreChatKeys(ctx, c, sessionID, parsed.String())
	return a.DB.StoreListReactions(ctx, sessionID, keys, msgID)
}

// StoreReceipts returns per-user delivery/read receipts for one stored message.
func (a *App) StoreReceipts(ctx context.Context, sessionID, rawJID, msgID string) ([]model.WireReceipt, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	parsed, err := model.ParseJID(rawJID)
	if err != nil {
		return nil, err
	}
	keys := a.resolveStoreChatKeys(ctx, c, sessionID, parsed.String())
	return a.DB.StoreListReceipts(ctx, sessionID, keys, msgID)
}

// StoreKinds returns non-revoked messages of the given kinds in one chat.
func (a *App) StoreKinds(ctx context.Context, sessionID, rawJID, kindsCSV string, limit int64) ([]model.WireMessage, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	parsed, err := model.ParseJID(rawJID)
	if err != nil {
		return nil, err
	}
	keys := a.resolveStoreChatKeys(ctx, c, sessionID, parsed.String())
	return a.DB.StoreMessagesOfKinds(ctx, sessionID, keys, splitCSVKinds(kindsCSV), limit)
}

// StoreLinks returns non-revoked messages containing URLs in one chat.
func (a *App) StoreLinks(ctx context.Context, sessionID, rawJID string, limit int64) ([]model.WireMessage, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	parsed, err := model.ParseJID(rawJID)
	if err != nil {
		return nil, err
	}
	keys := a.resolveStoreChatKeys(ctx, c, sessionID, parsed.String())
	return a.DB.StoreMessagesWithLinks(ctx, sessionID, keys, limit)
}

// StoreRecent returns the newest non-revoked messages of the given kinds across all chats.
func (a *App) StoreRecent(ctx context.Context, sessionID, kindsCSV string, limit int64) ([]model.WireMessage, error) {
	if _, _, err := a.connectedSession(ctx, sessionID); err != nil {
		return nil, err
	}
	return a.DB.StoreRecentOfKinds(ctx, sessionID, splitCSVKinds(kindsCSV), limit)
}

// StoreStarred returns starred messages across all chats.
func (a *App) StoreStarred(ctx context.Context, sessionID string, limit int64) ([]model.WireMessage, error) {
	if _, _, err := a.connectedSession(ctx, sessionID); err != nil {
		return nil, err
	}
	return a.DB.StoreStarred(ctx, sessionID, limit)
}

// StoreSearch performs full-text prefix search over stored messages, optionally scoped to one chat.
func (a *App) StoreSearch(ctx context.Context, sessionID, query string, rawChat *string, limit int64) ([]model.WireMessage, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	var keys []string
	if rawChat != nil && strings.TrimSpace(*rawChat) != "" {
		parsed, err := model.ParseJID(*rawChat)
		if err != nil {
			return nil, err
		}
		keys = a.resolveStoreChatKeys(ctx, c, sessionID, parsed.String())
	}
	return a.DB.StoreSearchMessages(ctx, sessionID, query, keys, limit)
}

// StoreContacts returns all stored contacts for the session.
func (a *App) StoreContacts(ctx context.Context, sessionID string) ([]model.WireContact, error) {
	if _, _, err := a.connectedSession(ctx, sessionID); err != nil {
		return nil, err
	}
	return a.DB.StoreListContacts(ctx, sessionID)
}

// StoreContact returns one stored contact by JID (or nil when unknown).
func (a *App) StoreContact(ctx context.Context, sessionID, rawJID string) (*model.WireContact, error) {
	if _, _, err := a.connectedSession(ctx, sessionID); err != nil {
		return nil, err
	}
	parsed, err := model.ParseJID(rawJID)
	if err != nil {
		return nil, err
	}
	return a.DB.StoreGetContact(ctx, sessionID, parsed.String())
}
