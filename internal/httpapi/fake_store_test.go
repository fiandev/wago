package httpapi

import (
	"context"
	"strings"
	"time"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/wa"
)

var _ wa.PollsClient = (*fakeClient)(nil)

const fakePollSecretKey = "poll_secrets"

func (f *fakeClient) setPollSecret(msgID string, secret []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ext == nil {
		f.ext = make(map[string]any)
	}
	m, _ := f.ext[fakePollSecretKey].(map[string][]byte)
	if m == nil {
		m = make(map[string][]byte)
		f.ext[fakePollSecretKey] = m
	}
	m[msgID] = append([]byte(nil), secret...)
}

func (f *fakeClient) SendPollVote(_ context.Context, params model.SendPollVoteParams) (model.SendPollVoteResult, error) {
	f.record("SendPollVote|" + params.ChatJID + "|" + params.PollMsgID + "|" + strings.Join(params.Options, ","))
	f.mu.Lock()
	err := f.sendErr
	phone := f.phone
	lid := f.lid
	f.mu.Unlock()
	if err != nil {
		return model.SendPollVoteResult{}, err
	}

	voter := phone + "@s.whatsapp.net"
	if strings.HasSuffix(params.CreatorJID, "@lid") && lid != "" {
		voter = lid
	}
	hashes := make([][]byte, 0, len(params.Options))
	for _, opt := range params.Options {
		hashes = append(hashes, wa.HashPollOption(opt))
	}
	return model.SendPollVoteResult{
		MessageID:      f.nextID("vote"),
		VoterJID:       voter,
		SelectedHashes: hashes,
		SenderTsMs:     time.Now().UTC().UnixMilli(),
	}, nil
}

func (f *fakeClient) ParsePollCreationProto(protoBytes []byte) (*model.PollCreationData, error) {
	return wa.ParsePollCreationProtoBytes(protoBytes)
}

func (f *fakeClient) DecryptPollVotePayload(_ context.Context, params model.DecryptPollVoteParams) ([][]byte, int64, error) {
	if len(params.ProtoBytes) == 0 {
		return nil, 0, nil
	}
	return nil, 0, nil
}

func (f *fakeClient) HasPollSecret(_ context.Context, _, _, msgID string) bool {
	m, _ := f.getExt(fakePollSecretKey).(map[string][]byte)
	if m == nil {
		return false
	}
	return len(m[msgID]) > 0
}
