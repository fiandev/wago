package wa

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/fiandev/wago/internal/model"
)

const (
	EventReceipt       EventKind = "receipt"
	EventContactUpdate EventKind = "contact_update"
	EventUndecryptable EventKind = "undecryptable"
	EventHistorySync   EventKind = "history_sync"
	EventPresence      EventKind = "presence"
	EventChatPresence  EventKind = "chat_presence"
	EventPicture       EventKind = "picture"
	EventGroupUpdate   EventKind = "group_update"
)

const systemNoticeSeparator = "\x1f"

func baseStoreMessage(m *waE2E.Message) *waE2E.Message {
	if m == nil {
		return nil
	}
	cur := events.UnwrapMessage(m)
	for i := 0; i < 4 && cur != nil; i++ {
		var inner *waE2E.Message
		if cur.GetAssociatedChildMessage().GetMessage() != nil {
			inner = cur.GetAssociatedChildMessage().GetMessage()
		} else if cur.GetGroupStatusMentionMessage().GetMessage() != nil {
			inner = cur.GetGroupStatusMentionMessage().GetMessage()
		}
		if inner == nil {
			break
		}
		cur = events.UnwrapMessage(inner)
	}
	return cur
}

func classifyMessageKind(base *waE2E.Message) string {
	if base == nil {
		return "unknown"
	}
	switch {
	case base.Conversation != nil || base.ExtendedTextMessage != nil:
		return "text"
	case base.ImageMessage != nil:
		return "image"
	case base.PtvMessage != nil:
		return "ptv"
	case base.VideoMessage != nil:
		return "video"
	case base.AudioMessage != nil:
		if base.AudioMessage.GetPTT() {
			return "ptt"
		}
		return "audio"
	case base.StickerMessage != nil || base.LottieStickerMessage != nil:
		return "sticker"
	case base.DocumentMessage != nil:
		return "document"
	case base.ContactMessage != nil || base.ContactsArrayMessage != nil:
		return "contact"
	case base.LocationMessage != nil || base.LiveLocationMessage != nil:
		return "location"
	case base.PollCreationMessage != nil || base.PollCreationMessageV2 != nil || base.PollCreationMessageV3 != nil:
		return "poll"
	case base.EventMessage != nil:
		return "event"
	case base.GroupInviteMessage != nil:
		return "group_invite"
	case base.TemplateMessage != nil:
		return "template"
	case base.TemplateButtonReplyMessage != nil:
		return "template_reply"
	case base.ButtonsMessage != nil:
		return "buttons"
	case base.ButtonsResponseMessage != nil:
		return "buttons_response"
	case base.ListMessage != nil:
		return "list"
	case base.ListResponseMessage != nil:
		return "list_response"
	case base.InteractiveMessage != nil:
		return "interactive"
	case base.InteractiveResponseMessage != nil:
		return "interactive_response"
	default:
		return "unknown"
	}
}

func extractStoreText(base *waE2E.Message) *string {
	if base == nil {
		return nil
	}
	var s string
	switch {
	case base.Conversation != nil:
		s = *base.Conversation
	case base.ExtendedTextMessage != nil && base.ExtendedTextMessage.Text != nil:
		s = *base.ExtendedTextMessage.Text
	case base.ImageMessage != nil && base.ImageMessage.Caption != nil:
		s = *base.ImageMessage.Caption
	case base.VideoMessage != nil && base.VideoMessage.Caption != nil:
		s = *base.VideoMessage.Caption
	case base.PtvMessage != nil && base.PtvMessage.Caption != nil:
		s = *base.PtvMessage.Caption
	case base.DocumentMessage != nil && base.DocumentMessage.Caption != nil:
		s = *base.DocumentMessage.Caption
	case base.LiveLocationMessage != nil && base.LiveLocationMessage.Caption != nil:
		s = *base.LiveLocationMessage.Caption
	case base.PollCreationMessage != nil && base.PollCreationMessage.Name != nil:
		s = *base.PollCreationMessage.Name
	case base.PollCreationMessageV2 != nil && base.PollCreationMessageV2.Name != nil:
		s = *base.PollCreationMessageV2.Name
	case base.PollCreationMessageV3 != nil && base.PollCreationMessageV3.Name != nil:
		s = *base.PollCreationMessageV3.Name
	case base.TemplateMessage != nil:
		ht := base.TemplateMessage.GetHydratedTemplate()
		if ht == nil {
			ht = base.TemplateMessage.GetHydratedFourRowTemplate()
		}
		if ht != nil && ht.HydratedContentText != nil {
			s = *ht.HydratedContentText
		} else {
			return nil
		}
	case base.TemplateButtonReplyMessage != nil && base.TemplateButtonReplyMessage.SelectedDisplayText != nil:
		s = *base.TemplateButtonReplyMessage.SelectedDisplayText
	case base.ButtonsMessage != nil && base.ButtonsMessage.ContentText != nil:
		s = *base.ButtonsMessage.ContentText
	case base.ButtonsResponseMessage != nil && base.ButtonsResponseMessage.GetSelectedDisplayText() != "":
		s = base.ButtonsResponseMessage.GetSelectedDisplayText()
	case base.ListMessage != nil && base.ListMessage.Description != nil:
		s = *base.ListMessage.Description
	case base.ListResponseMessage != nil && base.ListResponseMessage.Title != nil:
		s = *base.ListResponseMessage.Title
	case base.InteractiveMessage != nil && base.InteractiveMessage.GetBody().GetText() != "":
		s = base.InteractiveMessage.GetBody().GetText()
	case base.InteractiveResponseMessage != nil && base.InteractiveResponseMessage.GetBody().GetText() != "":
		s = base.InteractiveResponseMessage.GetBody().GetText()
	default:
		return nil
	}
	return &s
}

func hasAnyStoreContent(base *waE2E.Message) bool {
	if base == nil {
		return false
	}
	probe := proto.Clone(base).(*waE2E.Message)
	probe.SenderKeyDistributionMessage = nil
	probe.FastRatchetKeySenderKeyDistributionMessage = nil
	probe.MessageContextInfo = nil
	return proto.Size(probe) > 0
}

func extractPollCreation(msg *waE2E.Message, base *waE2E.Message) *model.PollCreationData {
	if base == nil {
		return nil
	}
	var pc *waE2E.PollCreationMessage
	switch {
	case base.PollCreationMessage != nil:
		pc = base.PollCreationMessage
	case base.PollCreationMessageV2 != nil:
		pc = base.PollCreationMessageV2
	case base.PollCreationMessageV3 != nil:
		pc = base.PollCreationMessageV3
	default:
		return nil
	}
	opts := make([]string, 0, len(pc.GetOptions()))
	for _, o := range pc.GetOptions() {
		if o != nil && o.OptionName != nil {
			opts = append(opts, *o.OptionName)
		}
	}
	var secret []byte
	if msg != nil && len(msg.GetMessageContextInfo().GetMessageSecret()) > 0 {
		secret = append([]byte(nil), msg.GetMessageContextInfo().GetMessageSecret()...)
	} else if len(base.GetMessageContextInfo().GetMessageSecret()) > 0 {
		secret = append([]byte(nil), base.GetMessageContextInfo().GetMessageSecret()...)
	}
	return &model.PollCreationData{
		Question:        pc.GetName(),
		Options:         opts,
		SelectableCount: pc.GetSelectableOptionsCount(),
		Secret:          secret,
	}
}

func normalizeStoreMessage(ctx context.Context, cli *whatsmeow.Client, evt *events.Message) *model.StoreMessageInput {
	if evt == nil {
		return nil
	}
	info := evt.Info
	chatStr := info.Chat.ToNonAD().String()
	senderStr := info.Sender.ToNonAD().String()
	var senderAltStr string
	if !info.SenderAlt.IsEmpty() {
		senderAltStr = info.SenderAlt.ToNonAD().String()
	}

	status := model.MessageStatusDelivered
	if info.IsFromMe {
		status = model.MessageStatusServerAck
	}
	var bizName string
	if info.VerifiedName != nil && info.VerifiedName.Details != nil {
		bizName = info.VerifiedName.Details.GetVerifiedName()
	}

	out := &model.StoreMessageInput{
		Op:           model.StoreOpIgnore,
		ChatJID:      chatStr,
		MessageID:    info.ID,
		SenderJID:    senderStr,
		SenderAltJID: senderAltStr,
		FromMe:       info.IsFromMe,
		TimestampMs:  info.Timestamp.UTC().UnixMilli(),
		Status:       status,
		PushName:     info.PushName,
		BusinessName: bizName,
	}
	if out.TimestampMs <= 0 {
		out.TimestampMs = time.Now().UTC().UnixMilli()
	}

	return populateStoreMessageContent(ctx, cli, evt, out)
}

func populateStoreMessageContent(ctx context.Context, cli *whatsmeow.Client, evt *events.Message, out *model.StoreMessageInput) *model.StoreMessageInput {
	m := evt.Message
	if m == nil {
		return out
	}

	// Live edits unwrapped by whatsmeow keep ProtocolMessage in evt.Message or set IsEdit.
	if evt.IsEdit && m.GetProtocolMessage() == nil {
		base := baseStoreMessage(m)
		kind := classifyMessageKind(base)
		raw, _ := proto.Marshal(m)
		out.Op = model.StoreOpEdit
		out.TargetID = evt.Info.ID
		out.Kind = kind
		out.Text = extractStoreText(base)
		out.ProtoBytes = raw
		return out
	}

	base := baseStoreMessage(m)
	if base == nil {
		return out
	}
	if base.AlbumMessage != nil {
		out.Op = model.StoreOpIgnore
		return out
	}
	if rm := base.GetReactionMessage(); rm != nil {
		targetID := rm.GetKey().GetID()
		if targetID == "" {
			out.Op = model.StoreOpIgnore
			return out
		}
		out.Op = model.StoreOpReact
		out.TargetID = targetID
		out.ReactionEmoji = rm.GetText()
		return out
	}
	if pm := base.GetProtocolMessage(); pm != nil {
		targetID := pm.GetKey().GetID()
		switch pm.GetType() {
		case waE2E.ProtocolMessage_REVOKE:
			if targetID == "" {
				return out
			}
			out.Op = model.StoreOpRevoke
			out.TargetID = targetID
			out.TargetFromMe = pm.GetKey().GetFromMe()
			if p := pm.GetKey().GetParticipant(); p != "" {
				out.TargetParticipant = &p
			}
			return out
		case waE2E.ProtocolMessage_MESSAGE_EDIT:
			if targetID != "" && pm.GetEditedMessage() != nil {
				edited := pm.GetEditedMessage()
				editedBase := baseStoreMessage(edited)
				raw, _ := proto.Marshal(edited)
				out.Op = model.StoreOpEdit
				out.TargetID = targetID
				out.Kind = classifyMessageKind(editedBase)
				out.Text = extractStoreText(editedBase)
				out.ProtoBytes = raw
				return out
			}
		}
		out.Op = model.StoreOpIgnore
		return out
	}

	kind := classifyMessageKind(base)
	if kind == "unknown" && !hasAnyStoreContent(base) {
		out.Op = model.StoreOpIgnore
		return out
	}

	raw, _ := proto.Marshal(m)
	out.Op = model.StoreOpStore
	out.Kind = kind
	out.Text = extractStoreText(base)
	out.ProtoBytes = raw
	out.PollCreation = extractPollCreation(m, base)

	if pum := base.GetPollUpdateMessage(); pum != nil {
		pollID := pum.GetPollCreationMessageKey().GetID()
		if pollID != "" && cli != nil {
			if voteMsg, err := cli.DecryptPollVote(ctx, evt); err == nil && voteMsg != nil {
				tsMs := pum.GetSenderTimestampMS()
				if tsMs == 0 {
					tsMs = out.TimestampMs
				}
				out.PollVote = &model.StorePollVoteData{
					PollMsgID:      pollID,
					VoterJID:       out.SenderJID,
					SelectedHashes: voteMsg.GetSelectedOptions(),
					SenderTsMs:     tsMs,
				}
			}
		}
	}

	return out
}

func normalizeReceipt(evt *events.Receipt) *model.StoreReceiptEvent {
	if evt == nil {
		return nil
	}
	ids := make([]string, len(evt.MessageIDs))
	for i, id := range evt.MessageIDs {
		ids[i] = string(id)
	}
	out := &model.StoreReceiptEvent{
		ChatJID:     evt.Chat.ToNonAD().String(),
		SenderJID:   evt.Sender.ToNonAD().String(),
		MessageIDs:  ids,
		TimestampMs: evt.Timestamp.UTC().UnixMilli(),
	}
	switch evt.Type {
	case types.ReceiptTypeDelivered:
		out.Status = model.MessageStatusDelivered
	case types.ReceiptTypeRead:
		out.Status = model.MessageStatusRead
	case types.ReceiptTypePlayed:
		out.Status = model.MessageStatusPlayed
	case types.ReceiptTypeReadSelf, types.ReceiptTypePlayedSelf:
		out.ReadSelf = true
	default:
		return nil
	}
	return out
}

func normalizeContact(evt *events.Contact) *model.StoreContactEvent {
	if evt == nil || evt.Action == nil {
		return nil
	}
	full := evt.Action.FullName
	first := evt.Action.FirstName
	return &model.StoreContactEvent{
		JID:       evt.JID.ToNonAD().String(),
		FullName:  full,
		FirstName: first,
	}
}

func normalizePushName(evt *events.PushName) *model.StoreContactEvent {
	if evt == nil || evt.NewPushName == "" {
		return nil
	}
	pn := evt.NewPushName
	var alt string
	if !evt.JIDAlt.IsEmpty() {
		alt = evt.JIDAlt.ToNonAD().String()
	}
	return &model.StoreContactEvent{
		JID:      evt.JID.ToNonAD().String(),
		AltJID:   alt,
		PushName: &pn,
	}
}

func normalizeBusinessName(evt *events.BusinessName) *model.StoreContactEvent {
	if evt == nil || evt.NewBusinessName == "" {
		return nil
	}
	bn := evt.NewBusinessName
	return &model.StoreContactEvent{
		JID:          evt.JID.ToNonAD().String(),
		BusinessName: &bn,
	}
}

func normalizeUndecryptable(evt *events.UndecryptableMessage) *model.StoreUndecryptableEvent {
	if evt == nil {
		return nil
	}
	kind := "undecryptable"
	switch evt.UnavailableType {
	case events.UnavailableTypeViewOnce:
		kind = "view_once"
	case events.UnavailableTypeSenderDrop:
		kind = "undecryptable"
	}
	return &model.StoreUndecryptableEvent{
		ChatJID:     evt.Info.Chat.ToNonAD().String(),
		MessageID:   evt.Info.ID,
		SenderJID:   evt.Info.Sender.ToNonAD().String(),
		FromMe:      evt.Info.IsFromMe,
		TimestampMs: evt.Info.Timestamp.UTC().UnixMilli(),
		Kind:        kind,
	}
}

func normalizePresence(evt *events.Presence) *model.WireEvent {
	if evt == nil {
		return nil
	}
	avail := !evt.Unavailable
	var lastSeen *int64
	if !evt.LastSeen.IsZero() {
		ms := evt.LastSeen.UTC().UnixMilli()
		lastSeen = &ms
	}
	return &model.WireEvent{
		Type:       "presence",
		JID:        evt.From.ToNonAD().String(),
		Available:  &avail,
		LastSeenMs: lastSeen,
	}
}

func normalizeChatPresence(evt *events.ChatPresence) *model.WireEvent {
	if evt == nil {
		return nil
	}
	state := "paused"
	if evt.State == types.ChatPresenceComposing {
		state = "composing"
	}
	grp := evt.IsGroup
	aud := evt.Media == types.ChatPresenceMediaAudio
	return &model.WireEvent{
		Type:   "typing",
		Chat:   evt.Chat.ToNonAD().String(),
		Sender: evt.Sender.ToNonAD().String(),
		Group:  &grp,
		State:  state,
		Audio:  &aud,
	}
}

func normalizePicture(evt *events.Picture) *model.WireEvent {
	if evt == nil {
		return nil
	}
	return &model.WireEvent{
		Type: "picture",
		JID:  evt.JID.ToNonAD().String(),
	}
}

func normalizeGroupInfo(evt *events.GroupInfo) *model.StoreGroupNoticeEvent {
	if evt == nil {
		return nil
	}
	actor := ""
	if evt.Sender != nil {
		actor = evt.Sender.ToNonAD().String()
	}
	var code string
	var params []string
	switch {
	case len(evt.Join) > 0:
		code = "add"
		for _, j := range evt.Join {
			params = append(params, j.ToNonAD().String())
		}
	case len(evt.Leave) > 0:
		code = "remove"
		for _, j := range evt.Leave {
			params = append(params, j.ToNonAD().String())
		}
	case len(evt.Promote) > 0:
		code = "promote"
		for _, j := range evt.Promote {
			params = append(params, j.ToNonAD().String())
		}
	case len(evt.Demote) > 0:
		code = "demote"
		for _, j := range evt.Demote {
			params = append(params, j.ToNonAD().String())
		}
	case evt.Name != nil:
		code = "subject"
		params = []string{evt.Name.Name}
	case evt.Topic != nil:
		code = "description"
		params = []string{evt.Topic.Topic}
	case evt.Locked != nil:
		if evt.Locked.IsLocked {
			code = "locked"
		} else {
			code = "unlocked"
		}
	case evt.Announce != nil:
		if evt.Announce.IsAnnounce {
			code = "announcement"
		} else {
			code = "not_announcement"
		}
	case evt.Ephemeral != nil:
		code = "ephemeral"
		params = []string{strconv.FormatUint(uint64(evt.Ephemeral.DisappearingTimer), 10)}
	case evt.MembershipApprovalMode != nil:
		code = "membership_approval_mode"
		params = []string{strconv.FormatBool(evt.MembershipApprovalMode.IsJoinApprovalRequired)}
	case evt.NewInviteLink != nil:
		code = "revoke_invite"
	case evt.Delete != nil:
		code = "delete"
	default:
		return nil
	}
	parts := append([]string{code, actor}, params...)
	tsMs := evt.Timestamp.UTC().UnixMilli()
	if tsMs <= 0 {
		tsMs = time.Now().UTC().UnixMilli()
	}
	return &model.StoreGroupNoticeEvent{
		ChatJID:     evt.JID.ToNonAD().String(),
		MessageID:   fmt.Sprintf("system-%d-%s", tsMs, code),
		SenderJID:   actor,
		Text:        strings.Join(parts, systemNoticeSeparator),
		TimestampMs: tsMs,
	}
}

func normalizeHistorySync(ctx context.Context, cli *whatsmeow.Client, evt *events.HistorySync) *model.StoreHistorySyncEvent {
	if evt == nil || evt.Data == nil {
		return nil
	}
	out := &model.StoreHistorySyncEvent{}
	for _, p := range evt.Data.GetPushnames() {
		if p.GetID() != "" && p.GetPushname() != "" {
			name := p.GetPushname()
			jidStr := p.GetID()
			if parsed, err := types.ParseJID(jidStr); err == nil {
				jidStr = parsed.ToNonAD().String()
			}
			out.PushNames = append(out.PushNames, StoreContactEventForPush(jidStr, name))
		}
	}

	for _, conv := range evt.Data.GetConversations() {
		chatStr := conv.GetID()
		if chatStr == "" {
			continue
		}
		chatJID, err := types.ParseJID(chatStr)
		if err == nil {
			chatStr = chatJID.ToNonAD().String()
		}

		var name *string
		if n := conv.GetName(); n != "" {
			name = &n
		} else if dn := conv.GetDisplayName(); dn != "" {
			name = &dn
		}
		var pinnedAtMs *int64
		if conv.GetPinned() > 0 {
			v := int64(conv.GetPinned()) * 1000
			pinnedAtMs = &v
		}
		var mutedUntilMs *int64
		if conv.GetMuteEndTime() > 0 {
			v := int64(conv.GetMuteEndTime()) * 1000
			mutedUntilMs = &v
		}
		var eph *uint32
		if conv.EphemeralExpiration != nil {
			v := conv.GetEphemeralExpiration()
			eph = &v
		}
		hc := model.StoreHistoryConversation{
			ChatJID:             chatStr,
			Name:                name,
			LastMessageTsMs:     int64(conv.GetConversationTimestamp()) * 1000,
			UnreadCount:         int32(conv.GetUnreadCount()),
			PinnedAtMs:          pinnedAtMs,
			MutedUntilMs:        mutedUntilMs,
			Archived:            conv.GetArchived(),
			EphemeralExpiration: eph,
		}

		for _, hm := range conv.GetMessages() {
			wmi := hm.GetMessage()
			if wmi == nil || wmi.GetKey().GetID() == "" {
				continue
			}
			msgID := wmi.GetKey().GetID()
			fromMe := wmi.GetKey().GetFromMe()
			sender := wmi.GetParticipant()
			if sender == "" {
				sender = wmi.GetKey().GetParticipant()
			}
			if sender == "" && !fromMe {
				sender = chatStr
			}
			if parsed, err := types.ParseJID(sender); err == nil && sender != "" {
				sender = parsed.ToNonAD().String()
			}
			tsMs := int64(wmi.GetMessageTimestamp()) * 1000

			if wmi.GetMessage() != nil {
				var parsedEvt *events.Message
				if cli != nil && !chatJID.IsEmpty() {
					parsedEvt, _ = cli.ParseWebMessage(chatJID, wmi)
				}
				if parsedEvt == nil {
					parsedEvt = &events.Message{
						Info: types.MessageInfo{
							MessageSource: types.MessageSource{
								Chat:     chatJID,
								IsFromMe: fromMe,
								IsGroup:  chatJID.Server == types.GroupServer,
							},
							ID:        msgID,
							PushName:  wmi.GetPushName(),
							Timestamp: time.UnixMilli(tsMs).UTC(),
						},
						RawMessage: wmi.GetMessage(),
					}
					parsedEvt.UnwrapRaw()
				}
				status := mapWebStatus(wmi.GetStatus())
				in := &model.StoreMessageInput{
					Op:          model.StoreOpIgnore,
					ChatJID:     chatStr,
					MessageID:   msgID,
					SenderJID:   sender,
					FromMe:      fromMe,
					TimestampMs: tsMs,
					Status:      status,
					Starred:     wmi.GetStarred(),
					PushName:    wmi.GetPushName(),
				}
				populateStoreMessageContent(ctx, cli, parsedEvt, in)
				if in.Op != model.StoreOpIgnore {
					hc.Messages = append(hc.Messages, *in)
				}
			} else if wmi.MessageStubType != nil {
				parts := make([]string, 0, 2+len(wmi.GetMessageStubParameters()))
				parts = append(parts, fmt.Sprintf("stub%d", int32(wmi.GetMessageStubType())), sender)
				parts = append(parts, wmi.GetMessageStubParameters()...)
				txt := strings.Join(parts, systemNoticeSeparator)
				hc.Messages = append(hc.Messages, model.StoreMessageInput{
					Op:          model.StoreOpStore,
					ChatJID:     chatStr,
					MessageID:   msgID,
					SenderJID:   sender,
					FromMe:      fromMe,
					TimestampMs: tsMs,
					Kind:        "system",
					Text:        &txt,
					Status:      model.MessageStatusServerAck,
					Starred:     wmi.GetStarred(),
				})
			}

			for _, r := range wmi.GetReactions() {
				if r.Text == nil {
					continue
				}
				reactor := ""
				if rk := r.GetKey(); rk != nil && !rk.GetFromMe() {
					reactor = rk.GetParticipant()
					if reactor == "" {
						reactor = rk.GetRemoteJID()
					}
				}
				rTs := r.GetSenderTimestampMS()
				if rTs == 0 {
					rTs = tsMs
				}
				hc.ExtraReactions = append(hc.ExtraReactions, model.StoreHistoryReaction{
					MsgID:       msgID,
					SenderJID:   reactor,
					Emoji:       r.GetText(),
					TimestampMs: rTs,
				})
			}
		}
		out.Conversations = append(out.Conversations, hc)
	}
	return out
}

func StoreContactEventForPush(jidStr, pushName string) model.StoreContactEvent {
	pn := pushName
	return model.StoreContactEvent{
		JID:      jidStr,
		PushName: &pn,
	}
}

func mapWebStatus(s waWeb.WebMessageInfo_Status) model.MessageStatus {
	switch s {
	case waWeb.WebMessageInfo_ERROR:
		return model.MessageStatusError
	case waWeb.WebMessageInfo_SERVER_ACK:
		return model.MessageStatusServerAck
	case waWeb.WebMessageInfo_DELIVERY_ACK:
		return model.MessageStatusDelivered
	case waWeb.WebMessageInfo_READ:
		return model.MessageStatusRead
	case waWeb.WebMessageInfo_PLAYED:
		return model.MessageStatusPlayed
	default:
		return model.MessageStatusPending
	}
}
