package app

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/wa"
)

const scheduleGrace = 2 * time.Second

// MaybeSchedule parks a send request in scheduled_messages if sendAt (RFC3339) is more than 2 seconds in the future.
func (a *App) MaybeSchedule(ctx context.Context, sessionID, endpoint string, sendAt *string, body any) (*model.SendResponse, error) {
	if sendAt == nil || strings.TrimSpace(*sendAt) == "" {
		return nil, nil
	}
	target, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(*sendAt))
	if err != nil {
		return nil, &model.BadRequestError{Message: "Invalid send_at timestamp (expected RFC3339)"}
	}
	target = target.UTC()
	if err := a.ensureSessionExists(ctx, sessionID); err != nil {
		return nil, err
	}
	if time.Until(target) <= scheduleGrace {
		return nil, nil
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	id := uuid.NewString()
	if err := a.DB.InsertScheduledMessage(ctx, id, sessionID, endpoint, string(raw), target); err != nil {
		return nil, err
	}
	return &model.SendResponse{
		Status:     "pending",
		ScheduleID: &id,
		SendAt:     &target,
	}, nil
}

func (a *App) connectedSession(ctx context.Context, sessionID string) (*SessionRuntime, wa.SessionClient, error) {
	if err := a.ensureSessionExists(ctx, sessionID); err != nil {
		return nil, nil, err
	}
	rt := a.Sessions.Get(sessionID)
	if rt == nil {
		return nil, nil, model.ErrNotConnected
	}
	c := rt.GetClient()
	if c == nil || !rt.IsAlive() {
		return nil, nil, model.ErrNotConnected
	}
	return rt, c, nil
}

func resolveTargetJID(ctx context.Context, c wa.SessionClient, raw string) (string, error) {
	parsed, err := model.ParseJID(raw)
	if err != nil {
		return "", err
	}
	return c.ResolveLID(ctx, parsed.String()), nil
}

func (a *App) applyAutoPresence(ctx context.Context, c wa.SessionClient, to string) {
	if !a.Config.AutoPresenceOnSend {
		return
	}
	_ = c.SendComposing(ctx, to)
	if a.Config.AutoPresenceDelayMs > 0 {
		t := time.NewTimer(time.Duration(a.Config.AutoPresenceDelayMs) * time.Millisecond)
		defer t.Stop()
		select {
		case <-ctx.Done():
		case <-t.C:
		}
	}
}

func (a *App) recordOutgoingHistory(ctx context.Context, sessionID, msgID, chatJID, msgType string, body, quotedID, quotedSender *string) {
	if a.DB == nil || msgID == "" {
		return
	}
	tsMs := time.Now().UTC().UnixMilli()
	if err := a.DB.StoreRecordOutgoing(ctx, sessionID, msgID, chatJID, msgType, body, tsMs, nil, quotedID, quotedSender); err != nil {
		a.Logger.Warn("insert outgoing message history", "session_id", sessionID, "error", err)
	}
	a.PublishStoreEvent(sessionID, model.WireEvent{Type: "messages", Chat: chatJID})
	a.PublishStoreEvent(sessionID, model.WireEvent{Type: "chats"})
}

// SendText sends a text message (with optional mentions, mention_all, reply, link preview, and auto-presence).
func (a *App) SendText(ctx context.Context, sessionID, rawTo string, params model.SendTextParams, mentionAll bool) (model.SendResponse, error) {
	// Cloud sessions have no WhatsApp Web client; dispatch to the Graph API
	// before the Web path touches the runtime. Every other provider keeps the
	// existing pipeline byte-identical.
	if sc, isCloud, err := a.cloudSessionClient(ctx, sessionID); err != nil {
		return model.SendResponse{}, err
	} else if isCloud {
		return a.cloudSendText(ctx, sessionID, sc, rawTo, params)
	}

	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.SendResponse{}, err
	}
	to, err := resolveTargetJID(ctx, c, rawTo)
	if err != nil {
		return model.SendResponse{}, err
	}

	seen := make(map[string]struct{})
	mentions := make([]string, 0, len(params.Mentions))
	for _, m := range params.Mentions {
		parsed, err := model.ParseJID(m)
		if err != nil {
			return model.SendResponse{}, err
		}
		s := parsed.String()
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			mentions = append(mentions, s)
		}
	}
	if mentionAll {
		if !strings.HasSuffix(to, "@g.us") {
			return model.SendResponse{}, &model.BadRequestError{Message: "mention_all is only supported for group chats"}
		}
		participants, err := c.GetGroupParticipants(ctx, to)
		if err != nil {
			return model.SendResponse{}, err
		}
		for _, p := range participants {
			if _, ok := seen[p]; !ok {
				seen[p] = struct{}{}
				mentions = append(mentions, p)
			}
		}
	}
	params.Mentions = mentions

	recorded, err := a.admitNewChatForSend(ctx, sessionID, to, rawTo)
	if err != nil {
		return model.SendResponse{}, err
	}

	a.applyAutoPresence(ctx, c, to)
	rc, err := a.resolveReplyContext(ctx, sessionID, c, to, params.ReplyTo, params.ReplyChat, params.FakeReply)
	if err != nil {
		return model.SendResponse{}, err
	}
	if rc != nil {
		if rc.RemoteJID != nil {
			params.ReplyChat = rc.RemoteJID
		}
		params.ReplyParticipant = rc.Participant
		params.ReplyQuotedProto = rc.QuotedProto
		params.ReplyBody = rc.Body
	}
	msgID, err := c.SendText(ctx, to, params)
	if err != nil {
		if recorded {
			_ = a.DB.ForgetNewChat(ctx, sessionID, to)
		}
		return model.SendResponse{}, err
	}

	body := params.Text
	a.recordOutgoingHistory(ctx, sessionID, msgID, to, "text", &body, params.ReplyTo, params.ReplyParticipant)
	ts := time.Now().UTC().Unix()
	return model.SendResponse{MessageID: &msgID, Timestamp: &ts, To: &to, Status: "sent"}, nil
}

func quotedSender(rc *model.ReplyContext) *string {
	if rc == nil {
		return nil
	}
	return rc.Participant
}

func (a *App) resolveReplyContext(ctx context.Context, sessionID string, c wa.SessionClient, to string, replyTo, replyChat *string, fakeReply *model.FakeReplyConfig) (*model.ReplyContext, error) {
	if fakeReply != nil || replyTo == nil || strings.TrimSpace(*replyTo) == "" {
		return nil, nil
	}
	stanzaID := strings.TrimSpace(*replyTo)
	targetChat := to
	explicitChat := false
	if replyChat != nil && strings.TrimSpace(*replyChat) != "" {
		resolved, err := resolveTargetJID(ctx, c, *replyChat)
		if err != nil {
			return nil, err
		}
		targetChat = resolved
		explicitChat = true
	}
	rc := &model.ReplyContext{StanzaID: stanzaID}
	if explicitChat && targetChat != to {
		rc.RemoteJID = &targetChat
	}
	if a.DB == nil {
		if a.Logger != nil {
			a.Logger.Warn("reply_to lookup skipped: store database not configured",
				"session_id", sessionID, "reply_to", stanzaID, "chat_jid", targetChat)
		}
		return rc, nil
	}
	chatKeys := a.resolveStoreChatKeys(ctx, c, sessionID, targetChat)
	stored, protoBytes, err := a.DB.StoreGetMessage(ctx, sessionID, chatKeys, stanzaID)
	if err != nil {
		if a.Logger != nil {
			a.Logger.Warn("reply_to lookup failed",
				"session_id", sessionID, "reply_to", stanzaID, "chat_jid", targetChat, "error", err)
		}
		return rc, nil
	}
	if stored == nil && !explicitChat {
		stored, protoBytes, err = a.DB.StoreGetMessageByID(ctx, sessionID, stanzaID)
		if err != nil {
			if a.Logger != nil {
				a.Logger.Warn("reply_to fallback lookup failed",
					"session_id", sessionID, "reply_to", stanzaID, "chat_jid", targetChat, "error", err)
			}
			return rc, nil
		}
	}
	if stored == nil {
		if a.Logger != nil {
			a.Logger.Warn("reply_to message not found in store; sending without quoted_message",
				"session_id", sessionID, "reply_to", stanzaID, "chat_jid", targetChat, "chat_keys", chatKeys)
		}
		return rc, nil
	}
	if stored.FromMe {
		dev := c.DeviceInfo()
		if dev.PhoneNumber != nil && *dev.PhoneNumber != "" {
			p := stripJIDDevice(*dev.PhoneNumber)
			rc.Participant = &p
		} else if dev.LID != nil && *dev.LID != "" {
			p := stripJIDDevice(*dev.LID)
			rc.Participant = &p
		}
	} else if stored.SenderJID != "" {
		p := stripJIDDevice(stored.SenderJID)
		rc.Participant = &p
	} else if model.IsDirectChat(targetChat) {
		p := stripJIDDevice(targetChat)
		rc.Participant = &p
	}
	rc.QuotedProto = protoBytes
	rc.Body = stored.Text
	if len(protoBytes) == 0 && (stored.Text == nil || *stored.Text == "") {
		if a.Logger != nil {
			a.Logger.Warn("reply_to message found in store without proto or body",
				"session_id", sessionID, "reply_to", stanzaID, "chat_jid", targetChat, "msg_type", stored.Kind)
		}
		empty := ""
		rc.Body = &empty
	}
	return rc, nil
}

// SendLocation sends a location message.
func (a *App) SendLocation(ctx context.Context, sessionID, rawTo string, params model.SendLocationParams) (model.SendResponse, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.SendResponse{}, err
	}
	to, err := resolveTargetJID(ctx, c, rawTo)
	if err != nil {
		return model.SendResponse{}, err
	}
	recorded, err := a.admitNewChatForSend(ctx, sessionID, to, rawTo)
	if err != nil {
		return model.SendResponse{}, err
	}
	a.applyAutoPresence(ctx, c, to)
	rc, err := a.resolveReplyContext(ctx, sessionID, c, to, params.ReplyTo, nil, nil)
	if err != nil {
		return model.SendResponse{}, err
	}
	params.Reply = rc
	msgID, err := c.SendLocation(ctx, to, params)
	if err != nil {
		if recorded {
			_ = a.DB.ForgetNewChat(ctx, sessionID, to)
		}
		return model.SendResponse{}, err
	}
	a.recordOutgoingHistory(ctx, sessionID, msgID, to, "location", params.Name, params.ReplyTo, quotedSender(rc))
	ts := time.Now().UTC().Unix()
	return model.SendResponse{MessageID: &msgID, Timestamp: &ts, To: &to, Status: "sent"}, nil
}

// SendContact sends one or more vCard contacts.
func (a *App) SendContact(ctx context.Context, sessionID, rawTo string, params model.SendContactParams) (model.SendResponse, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.SendResponse{}, err
	}
	to, err := resolveTargetJID(ctx, c, rawTo)
	if err != nil {
		return model.SendResponse{}, err
	}
	if params.Contact.DisplayName == "" || len(params.Contact.Phones) == 0 {
		return model.SendResponse{}, &model.BadRequestError{Message: "contact.display_name and at least one phone are required"}
	}
	recorded, err := a.admitNewChatForSend(ctx, sessionID, to, rawTo)
	if err != nil {
		return model.SendResponse{}, err
	}
	a.applyAutoPresence(ctx, c, to)
	rc, err := a.resolveReplyContext(ctx, sessionID, c, to, params.ReplyTo, nil, nil)
	if err != nil {
		return model.SendResponse{}, err
	}
	params.Reply = rc
	msgID, err := c.SendContact(ctx, to, params)
	if err != nil {
		if recorded {
			_ = a.DB.ForgetNewChat(ctx, sessionID, to)
		}
		return model.SendResponse{}, err
	}
	label := params.Contact.DisplayName
	a.recordOutgoingHistory(ctx, sessionID, msgID, to, "contact", &label, params.ReplyTo, quotedSender(rc))
	ts := time.Now().UTC().Unix()
	return model.SendResponse{MessageID: &msgID, Timestamp: &ts, To: &to, Status: "sent"}, nil
}

// SendPoll sends a poll message.
func (a *App) SendPoll(ctx context.Context, sessionID, rawTo string, params model.SendPollParams) (model.SendResponse, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.SendResponse{}, err
	}
	to, err := resolveTargetJID(ctx, c, rawTo)
	if err != nil {
		return model.SendResponse{}, err
	}
	if len(params.Options) < 2 || len(params.Options) > 12 {
		return model.SendResponse{}, &model.BadRequestError{Message: "Poll must have between 2 and 12 options"}
	}
	recorded, err := a.admitNewChatForSend(ctx, sessionID, to, rawTo)
	if err != nil {
		return model.SendResponse{}, err
	}
	a.applyAutoPresence(ctx, c, to)
	msgID, err := c.SendPoll(ctx, to, params)
	if err != nil {
		if recorded {
			_ = a.DB.ForgetNewChat(ctx, sessionID, to)
		}
		return model.SendResponse{}, err
	}
	q := params.Question
	a.recordOutgoingHistory(ctx, sessionID, msgID, to, "poll", &q, nil, nil)
	if a.DB != nil && msgID != "" {
		var creator string
		if pn := c.DeviceInfo().PhoneNumber; pn != nil {
			creator = *pn
		}
		_ = a.DB.StoreSavePoll(ctx, sessionID, to, msgID, &model.PollCreationData{
			Question:        params.Question,
			Options:         params.Options,
			SelectableCount: uint32(params.SelectableCount),
		}, creator, true)
	}
	ts := time.Now().UTC().Unix()
	return model.SendResponse{MessageID: &msgID, Timestamp: &ts, To: &to, Status: "sent"}, nil
}

// EditMessage edits a previously sent message.
func (a *App) EditMessage(ctx context.Context, sessionID, rawTo, messageID, text string) (model.MessageResponse, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.MessageResponse{}, err
	}
	to, err := resolveTargetJID(ctx, c, rawTo)
	if err != nil {
		return model.MessageResponse{}, err
	}
	id, err := c.EditMessage(ctx, to, messageID, text)
	if err != nil {
		return model.MessageResponse{}, err
	}
	return model.MessageResponse{
		MessageID: id,
		Timestamp: time.Now().UTC().Unix(),
		To:        to,
	}, nil
}

// RevokeMessage revokes (deletes for everyone) a message.
func (a *App) RevokeMessage(ctx context.Context, sessionID, rawTo, messageID string, originalSender *string) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	to, err := resolveTargetJID(ctx, c, rawTo)
	if err != nil {
		return err
	}
	var sender *string
	if originalSender != nil && strings.TrimSpace(*originalSender) != "" {
		parsed, err := model.ParseJID(*originalSender)
		if err != nil {
			return err
		}
		s := parsed.String()
		sender = &s
	}
	return c.RevokeMessage(ctx, to, messageID, sender)
}

// SendReaction sends or clears an emoji reaction on a message.
func (a *App) SendReaction(ctx context.Context, sessionID, rawTo, messageID, emoji string) (model.SendResponse, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.SendResponse{}, err
	}
	to, err := resolveTargetJID(ctx, c, rawTo)
	if err != nil {
		return model.SendResponse{}, err
	}
	id, err := c.SendReaction(ctx, to, messageID, emoji)
	if err != nil {
		return model.SendResponse{}, err
	}
	return model.SendResponse{MessageID: &id, Status: "sent"}, nil
}

// MarkAsRead marks one or more messages as read.
func (a *App) MarkAsRead(ctx context.Context, sessionID, rawChatJID string, sender *string, messageIDs []string) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	chatJID, err := resolveTargetJID(ctx, c, rawChatJID)
	if err != nil {
		return err
	}
	var resolvedSender *string
	if sender != nil && strings.TrimSpace(*sender) != "" {
		parsed, err := model.ParseJID(*sender)
		if err != nil {
			return err
		}
		s := c.ResolveLID(ctx, parsed.String())
		resolvedSender = &s
	}
	return c.MarkAsRead(ctx, chatJID, resolvedSender, messageIDs)
}

// SendPinMessage pins or unpins a message in a chat.
func (a *App) SendPinMessage(ctx context.Context, sessionID, rawChatJID, messageID string, durationSeconds int64) (model.SendResponse, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.SendResponse{}, err
	}
	chatJID, err := resolveTargetJID(ctx, c, rawChatJID)
	if err != nil {
		return model.SendResponse{}, err
	}
	id, err := c.SendPinMessage(ctx, chatJID, messageID, durationSeconds)
	if err != nil {
		return model.SendResponse{}, err
	}
	return model.SendResponse{MessageID: &id, Status: "sent"}, nil
}

// ForwardMessage forwards a text message to a target chat.
func (a *App) ForwardMessage(ctx context.Context, sessionID, rawTo, text string) (model.SendResponse, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.SendResponse{}, err
	}
	to, err := resolveTargetJID(ctx, c, rawTo)
	if err != nil {
		return model.SendResponse{}, err
	}
	if strings.TrimSpace(text) == "" {
		return model.SendResponse{}, &model.BadRequestError{Message: "text is required to forward a message"}
	}
	recorded, err := a.admitNewChatForSend(ctx, sessionID, to, rawTo)
	if err != nil {
		return model.SendResponse{}, err
	}
	a.applyAutoPresence(ctx, c, to)
	msgID, err := c.ForwardTextMessage(ctx, to, text)
	if err != nil {
		if recorded {
			_ = a.DB.ForgetNewChat(ctx, sessionID, to)
		}
		return model.SendResponse{}, err
	}
	a.recordOutgoingHistory(ctx, sessionID, msgID, to, "text", &text, nil, nil)
	ts := time.Now().UTC().Unix()
	return model.SendResponse{MessageID: &msgID, Timestamp: &ts, To: &to, Status: "sent"}, nil
}
