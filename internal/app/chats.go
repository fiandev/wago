package app

import (
	"context"
	"time"

	"github.com/fiandev/wago/internal/model"
)

// SendChatState sends typing, recording, or paused presence to a chat.
func (a *App) SendChatState(ctx context.Context, sessionID, rawTo string, state model.ChatStateType) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	to, err := model.ParseJID(rawTo)
	if err != nil {
		return err
	}
	return c.SendChatState(ctx, to.String(), state)
}

// ListChats returns chats for the session, optionally filtered to archived chats.
func (a *App) ListChats(ctx context.Context, sessionID string, archived bool, limit int) ([]model.ChatSummary, error) {
	if _, _, err := a.connectedSession(ctx, sessionID); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 200
	}
	if limit > 2000 {
		limit = 2000
	}
	rows, err := a.DB.ListChats(ctx, sessionID, archived, limit)
	if err != nil {
		return nil, err
	}
	out := make([]model.ChatSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.ChatSummary{
			JID:                 r.JID,
			Name:                r.Name,
			LastMessageAt:       r.LastMessageAt,
			LastMessagePreview:  r.LastMessagePreview,
			LastMessageKind:     r.LastMessageKind,
			UnreadCount:         r.UnreadCount,
			Pinned:              r.Pinned,
			MutedUntil:          r.MutedUntil,
			Archived:            r.Archived,
			EphemeralExpiration: r.EphemeralExpiration,
		})
	}
	return out, nil
}

// ArchiveChat archives or unarchives a chat on all devices.
func (a *App) ArchiveChat(ctx context.Context, sessionID, rawJID string, archived bool) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	chat, err := model.ParseJID(rawJID)
	if err != nil {
		return err
	}
	chatStr := chat.String()
	last := a.lastMessageKeyRef(ctx, sessionID, chatStr)
	if err := c.ArchiveChat(ctx, chatStr, archived, last); err != nil {
		return err
	}
	return a.DB.SetChatArchived(ctx, sessionID, chatStr, archived)
}

// PinChat pins or unpins a chat on all devices.
func (a *App) PinChat(ctx context.Context, sessionID, rawJID string, pinned bool) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	chat, err := model.ParseJID(rawJID)
	if err != nil {
		return err
	}
	chatStr := chat.String()
	if err := c.PinChat(ctx, chatStr, pinned); err != nil {
		return err
	}
	return a.DB.SetChatPinned(ctx, sessionID, chatStr, pinned, time.Now().Unix())
}

// MuteChat mutes or unmutes a chat on all devices.
func (a *App) MuteChat(ctx context.Context, sessionID, rawJID string, muted bool, until *int64) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	chat, err := model.ParseJID(rawJID)
	if err != nil {
		return err
	}
	chatStr := chat.String()
	if err := c.MuteChat(ctx, chatStr, muted, until); err != nil {
		return err
	}
	var dbUntil *int64
	if muted {
		if until != nil {
			v := *until
			dbUntil = &v
		} else {
			neg := int64(-1)
			dbUntil = &neg
		}
	}
	return a.DB.SetChatMuted(ctx, sessionID, chatStr, dbUntil)
}

// MarkChatRead marks a chat as read or unread on all devices.
func (a *App) MarkChatRead(ctx context.Context, sessionID, rawJID string, read bool) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	chat, err := model.ParseJID(rawJID)
	if err != nil {
		return err
	}
	chatStr := chat.String()
	last := a.lastMessageKeyRef(ctx, sessionID, chatStr)
	if err := c.MarkChatRead(ctx, chatStr, read, last); err != nil {
		return err
	}
	var n int32
	if !read {
		n = -1
	}
	return a.DB.SetChatUnread(ctx, sessionID, chatStr, n)
}

// ClearChat clears messages in a chat on all devices.
func (a *App) ClearChat(ctx context.Context, sessionID, rawJID string, keepStarred bool) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	chat, err := model.ParseJID(rawJID)
	if err != nil {
		return err
	}
	chatStr := chat.String()
	last := a.lastMessageKeyRef(ctx, sessionID, chatStr)
	if err := c.ClearChat(ctx, chatStr, keepStarred, last); err != nil {
		return err
	}
	return a.DB.ClearChatMessages(ctx, sessionID, chatStr, keepStarred)
}

// DeleteChat deletes a chat on all devices.
func (a *App) DeleteChat(ctx context.Context, sessionID, rawJID string) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	chat, err := model.ParseJID(rawJID)
	if err != nil {
		return err
	}
	chatStr := chat.String()
	last := a.lastMessageKeyRef(ctx, sessionID, chatStr)
	if err := c.DeleteChat(ctx, chatStr, last); err != nil {
		return err
	}
	return a.DB.DeleteChatData(ctx, sessionID, chatStr)
}

// SetDisappearing sets the disappearing-message timer for a chat.
func (a *App) SetDisappearing(ctx context.Context, sessionID, rawJID string, seconds int32) error {
	if seconds < 0 {
		return &model.BadRequestError{Message: "seconds must be non-negative"}
	}
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	chat, err := model.ParseJID(rawJID)
	if err != nil {
		return err
	}
	chatStr := chat.String()
	if err := c.SetDisappearing(ctx, chatStr, uint32(seconds)); err != nil {
		return err
	}
	return a.DB.SetChatEphemeral(ctx, sessionID, chatStr, seconds)
}

// StarMessage stars or unstars a message on all devices.
func (a *App) StarMessage(ctx context.Context, sessionID, rawChat, messageID string, starred bool) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	chat, err := model.ParseJID(rawChat)
	if err != nil {
		return err
	}
	chatStr := chat.String()
	var senderJID string
	var fromMe bool
	if stored, err := a.DB.GetStoredMessage(ctx, sessionID, chatStr, messageID); err == nil && stored != nil {
		fromMe = stored.FromMe
		senderJID = stored.SenderJID
	}
	if err := c.StarMessage(ctx, chatStr, senderJID, messageID, fromMe, starred); err != nil {
		return err
	}
	return a.DB.SetMessageStar(ctx, sessionID, chatStr, messageID, starred)
}

// DeleteForMe deletes a message for the current account only.
func (a *App) DeleteForMe(ctx context.Context, sessionID, rawChat, messageID string) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	chat, err := model.ParseJID(rawChat)
	if err != nil {
		return err
	}
	chatStr := chat.String()
	var senderJID string
	var fromMe bool
	var ts int64
	if stored, err := a.DB.GetStoredMessage(ctx, sessionID, chatStr, messageID); err == nil && stored != nil {
		fromMe = stored.FromMe
		senderJID = stored.SenderJID
		ts = stored.Timestamp
	}
	if err := c.DeleteMessageForMe(ctx, chatStr, senderJID, messageID, fromMe, ts); err != nil {
		return err
	}
	return a.DB.DeleteMessageRow(ctx, sessionID, chatStr, messageID)
}

// ListStarred returns starred messages for the session.
func (a *App) ListStarred(ctx context.Context, sessionID string) ([]model.StarredMessage, error) {
	if _, _, err := a.connectedSession(ctx, sessionID); err != nil {
		return nil, err
	}
	rows, err := a.DB.ListStarred(ctx, sessionID, 500)
	if err != nil {
		return nil, err
	}
	out := make([]model.StarredMessage, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.StarredMessage{
			ChatJID:   r.ChatJID,
			MessageID: r.MessageID,
			SenderJID: r.SenderJID,
			FromMe:    r.FromMe,
			Timestamp: r.Timestamp,
			Kind:      r.Kind,
			Text:      r.Text,
		})
	}
	return out, nil
}

func (a *App) lastMessageKeyRef(ctx context.Context, sessionID, chatJID string) *model.MessageKeyRef {
	if a.DB == nil {
		return nil
	}
	m, err := a.DB.LastStoredMessage(ctx, sessionID, chatJID)
	if err != nil || m == nil {
		return nil
	}
	return &model.MessageKeyRef{
		ChatJID:   chatJID,
		SenderJID: m.SenderJID,
		MessageID: m.MessageID,
		FromMe:    m.FromMe,
		Timestamp: m.Timestamp,
	}
}
