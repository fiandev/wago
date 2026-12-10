package wa

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/fiandev/wago/internal/model"
)

func (w *whatsmeowClient) SendText(ctx context.Context, to string, params model.SendTextParams) (string, error) {
	jid, err := types.ParseJID(to)
	if err != nil {
		return "", &model.InvalidJIDError{Raw: to}
	}

	ctxInfo := buildTextContextInfo(to, params)

	msg := &waE2E.Message{
		ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text:        proto.String(params.Text),
			ContextInfo: ctxInfo,
		},
	}
	resp, err := w.client.SendMessage(ctx, jid, msg)
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

func buildTextContextInfo(to string, params model.SendTextParams) *waE2E.ContextInfo {
	ctxInfo := buildReplyContextInfo(to, params.ReplyTo, params.ReplyChat, params.ReplyParticipant, params.ReplyQuotedProto, params.ReplyBody, params.FakeReply)
	if len(params.Mentions) > 0 {
		if ctxInfo == nil {
			ctxInfo = &waE2E.ContextInfo{}
		}
		ctxInfo.MentionedJID = params.Mentions
	}
	return ctxInfo
}

func buildContextInfoFromReply(to string, replyTo *string, reply *model.ReplyContext, fakeReply *model.FakeReplyConfig) *waE2E.ContextInfo {
	if reply != nil {
		stanza := reply.StanzaID
		return buildReplyContextInfo(to, &stanza, reply.RemoteJID, reply.Participant, reply.QuotedProto, reply.Body, fakeReply)
	}
	return buildReplyContextInfo(to, replyTo, nil, nil, nil, nil, fakeReply)
}

func buildReplyContextInfo(to string, replyTo, replyChat, replyParticipant *string, quotedProto []byte, replyBody *string, fakeReply *model.FakeReplyConfig) *waE2E.ContextInfo {
	if fakeReply != nil {
		return buildFakeReplyContext(fakeReply)
	}
	if replyTo == nil || *replyTo == "" {
		return nil
	}
	ctxInfo := &waE2E.ContextInfo{
		StanzaID: proto.String(*replyTo),
	}
	if replyParticipant != nil && *replyParticipant != "" {
		ctxInfo.Participant = proto.String(*replyParticipant)
	}
	if replyChat != nil && *replyChat != "" && *replyChat != to {
		ctxInfo.RemoteJID = proto.String(*replyChat)
	}
	if qm := quotableMessage(quotedProto, replyBody); qm != nil {
		ctxInfo.QuotedMessage = qm
	}
	return ctxInfo
}

func quotableMessage(raw []byte, fallbackBody *string) *waE2E.Message {
	if len(raw) > 0 {
		var m waE2E.Message
		if err := proto.Unmarshal(raw, &m); err == nil {
			if base := baseStoreMessage(&m); base != nil {
				q := proto.Clone(base).(*waE2E.Message)
				if q.ExtendedTextMessage != nil {
					q.ExtendedTextMessage.ContextInfo = nil
				}
				if q.ImageMessage != nil {
					q.ImageMessage.ContextInfo = nil
				}
				if q.VideoMessage != nil {
					q.VideoMessage.ContextInfo = nil
				}
				if q.AudioMessage != nil {
					q.AudioMessage.ContextInfo = nil
				}
				if q.DocumentMessage != nil {
					q.DocumentMessage.ContextInfo = nil
				}
				if q.StickerMessage != nil {
					q.StickerMessage.ContextInfo = nil
				}
				if q.ContactMessage != nil {
					q.ContactMessage.ContextInfo = nil
				}
				if q.LocationMessage != nil {
					q.LocationMessage.ContextInfo = nil
				}
				return q
			}
		}
	}
	if fallbackBody != nil {
		return &waE2E.Message{Conversation: proto.String(*fallbackBody)}
	}
	return nil
}

func (w *whatsmeowClient) EditMessage(ctx context.Context, to, messageID, text string) (string, error) {
	jid, err := types.ParseJID(to)
	if err != nil {
		return "", &model.InvalidJIDError{Raw: to}
	}
	content := &waE2E.Message{
		ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text: proto.String(text),
		},
	}
	editMsg := w.client.BuildEdit(jid, messageID, content)
	resp, err := w.client.SendMessage(ctx, jid, editMsg)
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

func (w *whatsmeowClient) SendReaction(ctx context.Context, to, messageID, emoji string) (string, error) {
	jid, err := types.ParseJID(to)
	if err != nil {
		return "", &model.InvalidJIDError{Raw: to}
	}
	reactMsg := w.client.BuildReaction(jid, types.EmptyJID, messageID, emoji)
	resp, err := w.client.SendMessage(ctx, jid, reactMsg)
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

func (w *whatsmeowClient) RevokeMessage(ctx context.Context, to, messageID string, originalSender *string) error {
	jid, err := types.ParseJID(to)
	if err != nil {
		return &model.InvalidJIDError{Raw: to}
	}
	sender := types.EmptyJID
	if originalSender != nil && *originalSender != "" {
		s, err := types.ParseJID(*originalSender)
		if err != nil {
			return &model.InvalidJIDError{Raw: *originalSender}
		}
		sender = s
	}
	revMsg := w.client.BuildRevoke(jid, sender, messageID)
	_, err = w.client.SendMessage(ctx, jid, revMsg)
	return err
}

func (w *whatsmeowClient) MarkAsRead(ctx context.Context, chatJID string, sender *string, messageIDs []string) error {
	chat, err := types.ParseJID(chatJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: chatJID}
	}
	var senderJID types.JID
	if sender != nil && *sender != "" {
		s, err := types.ParseJID(*sender)
		if err != nil {
			return &model.InvalidJIDError{Raw: *sender}
		}
		senderJID = s
	}
	ids := make([]types.MessageID, len(messageIDs))
	for i, id := range messageIDs {
		ids[i] = types.MessageID(id)
	}
	return w.client.MarkRead(ctx, ids, time.Now().UTC(), chat, senderJID)
}

func (w *whatsmeowClient) SendPinMessage(ctx context.Context, chatJID, messageID string, durationSeconds int64) (string, error) {
	chat, err := types.ParseJID(chatJID)
	if err != nil {
		return "", &model.InvalidJIDError{Raw: chatJID}
	}
	pinType := waE2E.PinInChatMessage_PIN_FOR_ALL
	if durationSeconds <= 0 {
		pinType = waE2E.PinInChatMessage_UNPIN_FOR_ALL
	}
	msg := &waE2E.Message{
		PinInChatMessage: &waE2E.PinInChatMessage{
			Key: &waCommon.MessageKey{
				RemoteJID: proto.String(chat.String()),
				ID:        proto.String(messageID),
				FromMe:    proto.Bool(false),
			},
			Type:              pinType.Enum(),
			SenderTimestampMS: proto.Int64(time.Now().UTC().UnixMilli()),
		},
	}
	if durationSeconds > 0 {
		dur := uint32(durationSeconds)
		msg.MessageContextInfo = &waE2E.MessageContextInfo{
			MessageAddOnDurationInSecs: &dur,
		}
	}
	resp, err := w.client.SendMessage(ctx, chat, msg)
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

func (w *whatsmeowClient) ForwardTextMessage(ctx context.Context, to, text string) (string, error) {
	jid, err := types.ParseJID(to)
	if err != nil {
		return "", &model.InvalidJIDError{Raw: to}
	}
	msg := &waE2E.Message{
		ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text: proto.String(text),
			ContextInfo: &waE2E.ContextInfo{
				IsForwarded:     proto.Bool(true),
				ForwardingScore: proto.Uint32(1),
			},
		},
	}
	resp, err := w.client.SendMessage(ctx, jid, msg)
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

func (w *whatsmeowClient) SendLocation(ctx context.Context, to string, params model.SendLocationParams) (string, error) {
	jid, err := types.ParseJID(to)
	if err != nil {
		return "", &model.InvalidJIDError{Raw: to}
	}
	loc := &waE2E.LocationMessage{
		DegreesLatitude:  proto.Float64(params.Latitude),
		DegreesLongitude: proto.Float64(params.Longitude),
		Name:             params.Name,
		Address:          params.Address,
		ContextInfo:      buildContextInfoFromReply(to, params.ReplyTo, params.Reply, nil),
	}
	resp, err := w.client.SendMessage(ctx, jid, &waE2E.Message{LocationMessage: loc})
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

func (w *whatsmeowClient) SendContact(ctx context.Context, to string, params model.SendContactParams) (string, error) {
	jid, err := types.ParseJID(to)
	if err != nil {
		return "", &model.InvalidJIDError{Raw: to}
	}
	vcard := buildVCard(params.Contact)
	cm := &waE2E.ContactMessage{
		DisplayName: proto.String(params.Contact.DisplayName),
		Vcard:       proto.String(vcard),
		ContextInfo: buildContextInfoFromReply(to, params.ReplyTo, params.Reply, nil),
	}
	resp, err := w.client.SendMessage(ctx, jid, &waE2E.Message{ContactMessage: cm})
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

func (w *whatsmeowClient) SendPoll(ctx context.Context, to string, params model.SendPollParams) (string, error) {
	jid, err := types.ParseJID(to)
	if err != nil {
		return "", &model.InvalidJIDError{Raw: to}
	}
	pollMsg := w.client.BuildPollCreation(params.Question, params.Options, params.SelectableCount)
	resp, err := w.client.SendMessage(ctx, jid, pollMsg)
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

func (w *whatsmeowClient) SendComposing(ctx context.Context, to string) error {
	jid, err := types.ParseJID(to)
	if err != nil {
		return err
	}
	return w.client.SendChatPresence(ctx, jid, types.ChatPresenceComposing, types.ChatPresenceMediaText)
}

func (w *whatsmeowClient) GetGroupParticipants(ctx context.Context, groupJID string) ([]string, error) {
	jid, err := types.ParseJID(groupJID)
	if err != nil {
		return nil, &model.InvalidJIDError{Raw: groupJID}
	}
	info, err := w.client.GetGroupInfo(ctx, jid)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(info.Participants))
	for _, p := range info.Participants {
		out = append(out, p.JID.String())
	}
	return out, nil
}

func buildVCard(c model.ContactCard) string {
	var b strings.Builder
	b.WriteString("BEGIN:VCARD\nVERSION:3.0\n")
	fmt.Fprintf(&b, "FN:%s\n", c.DisplayName)
	fmt.Fprintf(&b, "N:;%s;;;\n", c.DisplayName)
	if c.Organization != nil && *c.Organization != "" {
		fmt.Fprintf(&b, "ORG:%s\n", *c.Organization)
	}
	for _, p := range c.Phones {
		pt := p.PhoneType
		if pt == "" {
			pt = "CELL"
		}
		fmt.Fprintf(&b, "TEL;type=%s:%s\n", pt, p.Number)
	}
	b.WriteString("END:VCARD")
	return b.String()
}

func buildFakeReplyContext(fr *model.FakeReplyConfig) *waE2E.ContextInfo {
	participant := "0@s.whatsapp.net"
	if fr.Participant != nil && *fr.Participant != "" {
		participant = *fr.Participant
	}
	stanzaID := fmt.Sprintf("FAKE%d", time.Now().UnixNano())
	if fr.StanzaID != nil && *fr.StanzaID != "" {
		stanzaID = *fr.StanzaID
	}
	body := ""
	if fr.Body != nil {
		body = *fr.Body
	}
	return &waE2E.ContextInfo{
		StanzaID:    proto.String(stanzaID),
		Participant: proto.String(participant),
		QuotedMessage: &waE2E.Message{
			Conversation: proto.String(body),
		},
	}
}

func normalizeInboundMessage(ctx context.Context, cli *whatsmeow.Client, evt *events.Message) *model.MessageEventData {
	info := evt.Info
	from := info.Sender.ToNonAD().String()
	chat := info.Chat.ToNonAD().String()

	var fromPhone, chatPhone *string
	if info.Sender.Server == types.DefaultUserServer {
		p := info.Sender.User
		fromPhone = &p
	} else if info.SenderAlt.Server == types.DefaultUserServer && info.SenderAlt.User != "" {
		p := info.SenderAlt.User
		fromPhone = &p
	} else if cli != nil && cli.Store != nil && cli.Store.LIDs != nil && info.Sender.Server == types.HiddenUserServer {
		if pn, err := cli.Store.LIDs.GetPNForLID(ctx, info.Sender.ToNonAD()); err == nil && !pn.IsEmpty() {
			p := pn.User
			fromPhone = &p
		}
	}
	if info.Chat.Server == types.DefaultUserServer {
		p := info.Chat.User
		chatPhone = &p
	} else if chatPhone == nil && !info.IsGroup && fromPhone != nil {
		chatPhone = fromPhone
	}

	var pushName, verifiedName, participant *string
	if info.PushName != "" {
		pn := info.PushName
		pushName = &pn
	}
	if info.VerifiedName != nil && info.VerifiedName.Details != nil && info.VerifiedName.Details.GetVerifiedName() != "" {
		vn := info.VerifiedName.Details.GetVerifiedName()
		verifiedName = &vn
	}
	if info.IsGroup {
		p := from
		participant = &p
	}

	data := &model.MessageEventData{
		From:         from,
		FromPhone:    fromPhone,
		Chat:         chat,
		ChatPhone:    chatPhone,
		MessageID:    info.ID,
		Timestamp:    info.Timestamp.UTC().Unix(),
		IsFromMe:     info.IsFromMe,
		PushName:     pushName,
		VerifiedName: verifiedName,
		Type:         "unknown",
		MessageType:  "unknown",
		IsGroup:      info.IsGroup,
		Participant:  participant,
	}

	m := evt.Message
	if m == nil {
		return data
	}

	extractQuoted := func(ci *waE2E.ContextInfo) {
		if ci == nil {
			return
		}
		if ci.StanzaID != nil && *ci.StanzaID != "" {
			s := *ci.StanzaID
			data.QuotedMessageID = &s
		}
		if ci.Participant != nil && *ci.Participant != "" {
			p := *ci.Participant
			data.QuotedSenderJID = &p
		}
	}

	b64 := func(b []byte) *string {
		if len(b) == 0 {
			return nil
		}
		s := base64.StdEncoding.EncodeToString(b)
		return &s
	}

	switch {
	case m.Conversation != nil:
		data.Type = "text"
		data.MessageType = "text"
		t := *m.Conversation
		data.Text = &t
	case m.ExtendedTextMessage != nil:
		data.Type = "text"
		data.MessageType = "text"
		if m.ExtendedTextMessage.Text != nil {
			t := *m.ExtendedTextMessage.Text
			data.Text = &t
		}
		extractQuoted(m.ExtendedTextMessage.ContextInfo)
	case m.ImageMessage != nil:
		im := m.ImageMessage
		mt := "image"
		data.Type = "media"
		data.MessageType = "image"
		data.MediaType = &mt
		data.MediaMimetype = im.Mimetype
		data.Caption = im.Caption
		data.Text = im.Caption
		data.Media = &model.MediaPointer{
			Kind:          "image",
			DirectPath:    im.DirectPath,
			MediaKey:      b64(im.MediaKey),
			FileSHA256:    b64(im.FileSHA256),
			FileEncSHA256: b64(im.FileEncSHA256),
			FileLength:    im.FileLength,
			MediaType:     &mt,
			Mimetype:      im.Mimetype,
			Width:         im.Width,
			Height:        im.Height,
		}
		extractQuoted(im.ContextInfo)
	case m.VideoMessage != nil:
		vm := m.VideoMessage
		mt := "video"
		data.Type = "media"
		data.MessageType = "video"
		data.MediaType = &mt
		data.MediaMimetype = vm.Mimetype
		data.Caption = vm.Caption
		data.Text = vm.Caption
		data.Media = &model.MediaPointer{
			Kind:          "video",
			DirectPath:    vm.DirectPath,
			MediaKey:      b64(vm.MediaKey),
			FileSHA256:    b64(vm.FileSHA256),
			FileEncSHA256: b64(vm.FileEncSHA256),
			FileLength:    vm.FileLength,
			MediaType:     &mt,
			Mimetype:      vm.Mimetype,
			Width:         vm.Width,
			Height:        vm.Height,
		}
		extractQuoted(vm.ContextInfo)
	case m.AudioMessage != nil:
		am := m.AudioMessage
		mt := "audio"
		data.Type = "media"
		data.MessageType = "audio"
		data.MediaType = &mt
		data.MediaMimetype = am.Mimetype
		data.Media = &model.MediaPointer{
			Kind:          "audio",
			DirectPath:    am.DirectPath,
			MediaKey:      b64(am.MediaKey),
			FileSHA256:    b64(am.FileSHA256),
			FileEncSHA256: b64(am.FileEncSHA256),
			FileLength:    am.FileLength,
			MediaType:     &mt,
			Mimetype:      am.Mimetype,
		}
		extractQuoted(am.ContextInfo)
	case m.DocumentMessage != nil:
		dm := m.DocumentMessage
		mt := "document"
		data.Type = "media"
		data.MessageType = "document"
		data.MediaType = &mt
		data.MediaMimetype = dm.Mimetype
		data.Caption = dm.Caption
		data.Text = dm.Caption
		data.Media = &model.MediaPointer{
			Kind:          "document",
			DirectPath:    dm.DirectPath,
			MediaKey:      b64(dm.MediaKey),
			FileSHA256:    b64(dm.FileSHA256),
			FileEncSHA256: b64(dm.FileEncSHA256),
			FileLength:    dm.FileLength,
			MediaType:     &mt,
			Mimetype:      dm.Mimetype,
		}
		extractQuoted(dm.ContextInfo)
	case m.StickerMessage != nil:
		sm := m.StickerMessage
		mt := "sticker"
		data.Type = "media"
		data.MessageType = "sticker"
		data.MediaType = &mt
		data.MediaMimetype = sm.Mimetype
		data.Media = &model.MediaPointer{
			Kind:          "sticker",
			DirectPath:    sm.DirectPath,
			MediaKey:      b64(sm.MediaKey),
			FileSHA256:    b64(sm.FileSHA256),
			FileEncSHA256: b64(sm.FileEncSHA256),
			FileLength:    sm.FileLength,
			MediaType:     &mt,
			Mimetype:      sm.Mimetype,
			Width:         sm.Width,
			Height:        sm.Height,
		}
		extractQuoted(sm.ContextInfo)
	case m.LocationMessage != nil:
		lm := m.LocationMessage
		data.Type = "location"
		data.MessageType = "location"
		data.Location = &model.LocationPayload{
			Latitude:  lm.GetDegreesLatitude(),
			Longitude: lm.GetDegreesLongitude(),
			Name:      lm.Name,
			Address:   lm.Address,
		}
		extractQuoted(lm.ContextInfo)
	case m.ContactMessage != nil:
		data.Type = "contact"
		data.MessageType = "contact"
		data.Text = m.ContactMessage.DisplayName
		extractQuoted(m.ContactMessage.ContextInfo)
	case m.ReactionMessage != nil:
		data.Type = "reaction"
		data.MessageType = "reaction"
		data.Text = m.ReactionMessage.Text
	case m.ButtonsResponseMessage != nil:
		br := m.ButtonsResponseMessage
		data.Type = "buttons_response"
		data.MessageType = "buttons_response"
		data.SelectedID = br.SelectedButtonID
		if txt := br.GetSelectedDisplayText(); txt != "" {
			data.SelectedText = &txt
			data.Text = &txt
		}
	case m.ListResponseMessage != nil:
		lr := m.ListResponseMessage
		data.Type = "list_response"
		data.MessageType = "list_response"
		data.SelectedText = lr.Title
		data.Text = lr.Title
		if lr.SingleSelectReply != nil {
			data.SelectedID = lr.SingleSelectReply.SelectedRowID
		}
	case m.InteractiveResponseMessage != nil:
		ir := m.InteractiveResponseMessage
		data.Type = "interactive_response"
		data.MessageType = "interactive_response"
		if nf := ir.GetNativeFlowResponseMessage(); nf != nil {
			var parsed any
			if err := json.Unmarshal([]byte(nf.GetParamsJSON()), &parsed); err == nil {
				data.NativeFlow = parsed
			} else {
				data.NativeFlow = nf.GetParamsJSON()
			}
		}
	}

	return data
}
