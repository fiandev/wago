package wa

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"go.mau.fi/whatsmeow/util/gcmutil"
	"go.mau.fi/whatsmeow/util/hkdfutil"
	"google.golang.org/protobuf/proto"

	"github.com/fiandev/wago/internal/model"
)

// PollsClient provides poll vote encryption/sending and vote decryption for a connected session.
type PollsClient interface {
	SendPollVote(ctx context.Context, params model.SendPollVoteParams) (model.SendPollVoteResult, error)
	ParsePollCreationProto(protoBytes []byte) (*model.PollCreationData, error)
	DecryptPollVotePayload(ctx context.Context, params model.DecryptPollVoteParams) ([][]byte, int64, error)
	HasPollSecret(ctx context.Context, chatJID, creatorJID, msgID string) bool
}

var _ PollsClient = (*whatsmeowClient)(nil)

func (w *whatsmeowClient) SendPollVote(ctx context.Context, params model.SendPollVoteParams) (model.SendPollVoteResult, error) {
	chatJID, err := types.ParseJID(params.ChatJID)
	if err != nil {
		return model.SendPollVoteResult{}, &model.InvalidJIDError{Raw: params.ChatJID}
	}
	creatorJID, err := types.ParseJID(params.CreatorJID)
	if err != nil {
		return model.SendPollVoteResult{}, &model.InvalidJIDError{Raw: params.CreatorJID}
	}
	if w.client.Store == nil || w.client.Store.ID == nil {
		return model.SendPollVoteResult{}, model.ErrNotConnected
	}
	if len(params.FallbackSecret) > 0 && w.client.Store.MsgSecrets != nil {
		if existing, _, err := w.client.Store.MsgSecrets.GetMessageSecret(ctx, chatJID, creatorJID, params.PollMsgID); err != nil || len(existing) == 0 {
			_ = w.client.Store.MsgSecrets.PutMessageSecret(ctx, chatJID, creatorJID, params.PollMsgID, params.FallbackSecret)
		}
	}

	pollInfo := &types.MessageInfo{
		MessageSource: types.MessageSource{
			Chat:     chatJID,
			Sender:   creatorJID,
			IsFromMe: params.CreatorIsMe,
			IsGroup:  chatJID.Server == types.GroupServer,
		},
		ID: params.PollMsgID,
	}
	voteMsg, err := w.client.BuildPollVote(ctx, pollInfo, params.Options)
	if err != nil {
		return model.SendPollVoteResult{}, fmt.Errorf("build poll vote: %w", err)
	}
	resp, err := w.client.SendMessage(ctx, chatJID, voteMsg)
	if err != nil {
		return model.SendPollVoteResult{}, fmt.Errorf("send poll vote: %w", err)
	}

	voterJID := w.client.Store.ID.ToNonAD().String()
	if creatorJID.Server == types.HiddenUserServer && !w.client.Store.LID.IsEmpty() {
		voterJID = w.client.Store.LID.ToNonAD().String()
	}
	raw, _ := proto.Marshal(voteMsg)
	tsMs := voteMsg.GetPollUpdateMessage().GetSenderTimestampMS()
	if tsMs == 0 {
		tsMs = time.Now().UTC().UnixMilli()
	}

	return model.SendPollVoteResult{
		MessageID:      resp.ID,
		VoterJID:       voterJID,
		SelectedHashes: whatsmeow.HashPollOptions(params.Options),
		ProtoBytes:     raw,
		SenderTsMs:     tsMs,
	}, nil
}

func (w *whatsmeowClient) ParsePollCreationProto(protoBytes []byte) (*model.PollCreationData, error) {
	return ParsePollCreationProtoBytes(protoBytes)
}

// ParsePollCreationProtoBytes decodes a serialized waE2E.Message and extracts poll metadata if present.
func ParsePollCreationProtoBytes(protoBytes []byte) (*model.PollCreationData, error) {
	if len(protoBytes) == 0 {
		return nil, nil
	}
	var msg waE2E.Message
	if err := proto.Unmarshal(protoBytes, &msg); err != nil {
		return nil, fmt.Errorf("unmarshal poll proto: %w", err)
	}
	base := baseStoreMessage(&msg)
	return extractPollCreation(&msg, base), nil
}

func (w *whatsmeowClient) DecryptPollVotePayload(ctx context.Context, params model.DecryptPollVoteParams) ([][]byte, int64, error) {
	var msg waE2E.Message
	if err := proto.Unmarshal(params.ProtoBytes, &msg); err != nil {
		return nil, 0, fmt.Errorf("unmarshal poll update proto: %w", err)
	}
	pum := msg.GetPollUpdateMessage()
	if pum == nil {
		return nil, 0, nil
	}
	if pum.GetPollCreationMessageKey().GetID() != params.PollMsgID {
		return nil, 0, nil
	}
	tsMs := pum.GetSenderTimestampMS()

	chatJID, err := types.ParseJID(params.ChatJID)
	if err != nil {
		return nil, 0, &model.InvalidJIDError{Raw: params.ChatJID}
	}
	voterJID, err := types.ParseJID(params.VoterJID)
	if err != nil {
		return nil, 0, &model.InvalidJIDError{Raw: params.VoterJID}
	}
	creatorJID, err := types.ParseJID(params.CreatorJID)
	if err != nil {
		return nil, 0, &model.InvalidJIDError{Raw: params.CreatorJID}
	}

	if len(params.FallbackSecret) > 0 {
		if hashes, err := DecryptPollVoteWithSecret(
			pum.GetVote().GetEncPayload(),
			pum.GetVote().GetEncIV(),
			params.PollMsgID,
			creatorJID,
			voterJID,
			params.FallbackSecret,
		); err == nil {
			return hashes, tsMs, nil
		}
	}

	evt := &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{
				Chat:   chatJID,
				Sender: voterJID,
			},
		},
		Message: &msg,
	}
	decoded, err := w.client.DecryptPollVote(ctx, evt)
	if err != nil {
		return nil, 0, err
	}
	return decoded.GetSelectedOptions(), tsMs, nil
}

func (w *whatsmeowClient) HasPollSecret(ctx context.Context, chatJID, creatorJID, msgID string) bool {
	if w.client == nil || w.client.Store == nil || w.client.Store.MsgSecrets == nil {
		return false
	}
	chat, err := types.ParseJID(chatJID)
	if err != nil {
		return false
	}
	creator, err := types.ParseJID(creatorJID)
	if err != nil {
		return false
	}
	sec, _, err := w.client.Store.MsgSecrets.GetMessageSecret(ctx, chat, creator, msgID)
	return err == nil && len(sec) > 0
}

// HashPollOption computes the SHA-256 digest WhatsApp uses to identify a poll option.
func HashPollOption(option string) []byte {
	sum := sha256.Sum256([]byte(option))
	return sum[:]
}

// DecryptPollVoteWithSecret decrypts a PollEncValue payload using the poll's 32-byte message secret.
func DecryptPollVoteWithSecret(
	encPayload, encIV []byte,
	pollMsgID string,
	creatorJID, voterJID types.JID,
	secret []byte,
) ([][]byte, error) {
	if len(secret) == 0 {
		return nil, fmt.Errorf("missing poll message secret")
	}
	creatorStr := creatorJID.ToNonAD().String()
	voterStr := voterJID.ToNonAD().String()

	useCaseSecret := make([]byte, 0, len(pollMsgID)+len(creatorStr)+len(voterStr)+len(whatsmeow.EncSecretPollVote))
	useCaseSecret = append(useCaseSecret, pollMsgID...)
	useCaseSecret = append(useCaseSecret, creatorStr...)
	useCaseSecret = append(useCaseSecret, voterStr...)
	useCaseSecret = append(useCaseSecret, whatsmeow.EncSecretPollVote...)

	secretKey := hkdfutil.SHA256(secret, nil, useCaseSecret, 32)
	additionalData := fmt.Appendf(nil, "%s\x00%s", pollMsgID, voterStr)

	plaintext, err := gcmutil.Decrypt(secretKey, encIV, encPayload, additionalData)
	if err != nil {
		return nil, err
	}
	var vote waE2E.PollVoteMessage
	if err := proto.Unmarshal(plaintext, &vote); err != nil {
		return nil, err
	}
	return vote.GetSelectedOptions(), nil
}
