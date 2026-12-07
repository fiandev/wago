package wa

import (
	"context"
	"fmt"
	"time"

	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waSyncAction"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/fiandev/wago/internal/model"
)

func (w *whatsmeowClient) SendChatState(ctx context.Context, to string, state model.ChatStateType) error {
	jid, err := types.ParseJID(to)
	if err != nil {
		return &model.InvalidJIDError{Raw: to}
	}
	switch state {
	case model.ChatStateComposing:
		return w.client.SendChatPresence(ctx, jid, types.ChatPresenceComposing, types.ChatPresenceMediaText)
	case model.ChatStateRecording:
		return w.client.SendChatPresence(ctx, jid, types.ChatPresenceComposing, types.ChatPresenceMediaAudio)
	case model.ChatStatePaused:
		return w.client.SendChatPresence(ctx, jid, types.ChatPresencePaused, types.ChatPresenceMediaText)
	default:
		return &model.BadRequestError{Message: fmt.Sprintf("invalid chat state: %s", state)}
	}
}

func (w *whatsmeowClient) ArchiveChat(ctx context.Context, chatJID string, archived bool, last *model.MessageKeyRef) error {
	jid, err := types.ParseJID(chatJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: chatJID}
	}
	ts, key := toAppStateMessageRef(jid, last)
	return w.client.SendAppState(ctx, appstate.BuildArchive(jid, archived, ts, key))
}

func (w *whatsmeowClient) PinChat(ctx context.Context, chatJID string, pinned bool) error {
	jid, err := types.ParseJID(chatJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: chatJID}
	}
	return w.client.SendAppState(ctx, appstate.BuildPin(jid, pinned))
}

func (w *whatsmeowClient) MuteChat(ctx context.Context, chatJID string, muted bool, untilUnix *int64) error {
	jid, err := types.ParseJID(chatJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: chatJID}
	}
	var untilMs *int64
	if muted && untilUnix != nil {
		v := *untilUnix * 1000
		untilMs = &v
	}
	return w.client.SendAppState(ctx, appstate.BuildMuteAbs(jid, muted, untilMs))
}

func (w *whatsmeowClient) MarkChatRead(ctx context.Context, chatJID string, read bool, last *model.MessageKeyRef) error {
	jid, err := types.ParseJID(chatJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: chatJID}
	}
	ts, key := toAppStateMessageRef(jid, last)
	return w.client.SendAppState(ctx, appstate.BuildMarkChatAsRead(jid, read, ts, key))
}

func (w *whatsmeowClient) ClearChat(ctx context.Context, chatJID string, keepStarred bool, last *model.MessageKeyRef) error {
	jid, err := types.ParseJID(chatJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: chatJID}
	}
	ts, key := toAppStateMessageRef(jid, last)
	if ts.IsZero() {
		ts = time.Now()
	}
	msgRange := &waSyncAction.SyncActionMessageRange{
		LastMessageTimestamp: proto.Int64(ts.Unix()),
	}
	if key != nil {
		msgRange.Messages = []*waSyncAction.SyncActionMessage{{
			Key:       key,
			Timestamp: proto.Int64(ts.Unix()),
		}}
	}
	deleteStarred := "1"
	if keepStarred {
		deleteStarred = "0"
	}
	patch := appstate.PatchInfo{
		Type: appstate.WAPatchRegularHigh,
		Mutations: []appstate.MutationInfo{{
			Index:   []string{appstate.IndexClearChat, jid.String(), deleteStarred, "1"},
			Version: 6,
			Value: &waSyncAction.SyncActionValue{
				ClearChatAction: &waSyncAction.ClearChatAction{
					MessageRange: msgRange,
				},
			},
		}},
	}
	return w.client.SendAppState(ctx, patch)
}

func (w *whatsmeowClient) DeleteChat(ctx context.Context, chatJID string, last *model.MessageKeyRef) error {
	jid, err := types.ParseJID(chatJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: chatJID}
	}
	ts, key := toAppStateMessageRef(jid, last)
	return w.client.SendAppState(ctx, appstate.BuildDeleteChat(jid, ts, key, true))
}

func (w *whatsmeowClient) SetDisappearing(ctx context.Context, chatJID string, seconds uint32) error {
	jid, err := types.ParseJID(chatJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: chatJID}
	}
	return w.client.SetDisappearingTimer(ctx, jid, time.Duration(seconds)*time.Second, time.Now())
}

func (w *whatsmeowClient) StarMessage(ctx context.Context, chatJID, senderJID, messageID string, fromMe, starred bool) error {
	chat, err := types.ParseJID(chatJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: chatJID}
	}
	sender := chat
	if senderJID != "" {
		if s, err := types.ParseJID(senderJID); err == nil {
			sender = s.ToNonAD()
		}
	}
	return w.client.SendAppState(ctx, appstate.BuildStar(chat, sender, messageID, fromMe, starred))
}

func (w *whatsmeowClient) DeleteMessageForMe(ctx context.Context, chatJID, senderJID, messageID string, fromMe bool, ts int64) error {
	chat, err := types.ParseJID(chatJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: chatJID}
	}
	isFromMe := "0"
	if fromMe {
		isFromMe = "1"
	}
	participant := "0"
	if !fromMe && chat.Server == types.GroupServer && senderJID != "" {
		if s, err := types.ParseJID(senderJID); err == nil {
			participant = s.ToNonAD().String()
		}
	}
	if ts <= 0 {
		ts = time.Now().Unix()
	}
	patch := appstate.PatchInfo{
		Type: appstate.WAPatchRegularHigh,
		Mutations: []appstate.MutationInfo{{
			Index:   []string{appstate.IndexDeleteMessageForMe, chat.String(), messageID, isFromMe, participant},
			Version: 3,
			Value: &waSyncAction.SyncActionValue{
				DeleteMessageForMeAction: &waSyncAction.DeleteMessageForMeAction{
					DeleteMedia:      proto.Bool(true),
					MessageTimestamp: proto.Int64(ts),
				},
			},
		}},
	}
	return w.client.SendAppState(ctx, patch)
}

func toAppStateMessageRef(chat types.JID, ref *model.MessageKeyRef) (time.Time, *waCommon.MessageKey) {
	if ref == nil {
		return time.Time{}, nil
	}
	var ts time.Time
	if ref.Timestamp > 0 {
		ts = time.Unix(ref.Timestamp, 0)
	}
	key := &waCommon.MessageKey{
		RemoteJID: proto.String(chat.String()),
		FromMe:    proto.Bool(ref.FromMe),
		ID:        proto.String(ref.MessageID),
	}
	if !ref.FromMe && chat.Server == types.GroupServer && ref.SenderJID != "" {
		if s, err := types.ParseJID(ref.SenderJID); err == nil {
			key.Participant = proto.String(s.ToNonAD().String())
		}
	}
	return ts, key
}
