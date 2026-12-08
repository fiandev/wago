package app

import (
	"context"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/store"
	"github.com/fiandev/wago/internal/wa"
)

const pollVoteScanLimit = 5000

type resolvedPollInfo struct {
	Question        string
	Options         []string
	SelectableCount uint32
	Secret          []byte
	CreatorJID      string
	FromMe          bool
}

func (a *App) resolvePollInfo(
	ctx context.Context,
	sessionID string,
	c wa.SessionClient,
	pc wa.PollsClient,
	chatKeys []string,
	chatJID, messageID string,
) (*resolvedPollInfo, error) {
	msg, protoBytes, err := a.DB.StoreGetMessage(ctx, sessionID, chatKeys, messageID)
	if err != nil {
		return nil, err
	}
	if msg == nil {
		return nil, &model.NotFoundError{Kind: "Message", ID: messageID}
	}

	pollRow, err := a.DB.StoreGetPoll(ctx, sessionID, chatKeys, messageID)
	if err != nil {
		return nil, err
	}

	var question string
	var options []string
	var selectable uint32
	var secret []byte
	var creator string
	fromMe := msg.FromMe

	if pollRow != nil {
		question = pollRow.Question
		options = pollRow.Options
		selectable = pollRow.SelectableCount
		secret = pollRow.Secret
		creator = pollRow.CreatorJID
		fromMe = pollRow.FromMe
	} else {
		parsed, parseErr := pc.ParsePollCreationProto(protoBytes)
		if parseErr != nil || parsed == nil {
			return nil, &model.BadRequestError{Message: fmt.Sprintf("%s is not a poll", messageID)}
		}
		question = parsed.Question
		options = parsed.Options
		selectable = parsed.SelectableCount
		secret = parsed.Secret
		creator = msg.SenderJID
	}

	if fromMe || creator == "" {
		info := c.DeviceInfo()
		if info.PhoneNumber != nil && *info.PhoneNumber != "" {
			creator = stripJIDDevice(*info.PhoneNumber)
		}
	} else {
		creator = stripJIDDevice(creator)
	}
	if creator == "" {
		return nil, model.ErrNotConnected
	}

	if len(secret) == 0 && !pc.HasPollSecret(ctx, chatJID, creator, messageID) {
		return nil, &model.BadRequestError{Message: "the poll carries no message secret, so votes cannot be read"}
	}

	return &resolvedPollInfo{
		Question:        question,
		Options:         options,
		SelectableCount: selectable,
		Secret:          secret,
		CreatorJID:      creator,
		FromMe:          fromMe,
	}, nil
}

func stripJIDDevice(raw string) string {
	parsed, err := model.ParseJID(raw)
	if err != nil {
		return raw
	}
	user := parsed.User
	if idx := strings.IndexByte(user, ':'); idx >= 0 {
		user = user[:idx]
	}
	return model.JID{User: user, Server: parsed.Server}.String()
}

func jidUserPart(raw string) string {
	user, _, _ := strings.Cut(raw, "@")
	if idx := strings.IndexByte(user, ':'); idx >= 0 {
		user = user[:idx]
	}
	return user
}

func ownVoterJID(c wa.SessionClient, creatorJID string) string {
	info := c.DeviceInfo()
	var pn, lid string
	if info.PhoneNumber != nil {
		pn = stripJIDDevice(*info.PhoneNumber)
	}
	if info.LID != nil {
		lid = stripJIDDevice(*info.LID)
	}
	if strings.HasSuffix(creatorJID, "@lid") && lid != "" {
		return lid
	}
	return pn
}

// GetPollResults returns the current option tallies and the session account's votes for a poll.
func (a *App) GetPollResults(ctx context.Context, sessionID, rawChat, messageID string) (model.PollResultsResponse, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.PollResultsResponse{}, err
	}
	pc, err := featureClient[wa.PollsClient](c, "polls")
	if err != nil {
		return model.PollResultsResponse{}, err
	}
	chat, err := model.ParseJID(rawChat)
	if err != nil {
		return model.PollResultsResponse{}, err
	}
	chatStr := chat.String()
	chatKeys := a.resolveStoreChatKeys(ctx, c, sessionID, chatStr)
	info, err := a.resolvePollInfo(ctx, sessionID, c, pc, chatKeys, chatStr, messageID)
	if err != nil {
		return model.PollResultsResponse{}, err
	}

	me := ownVoterJID(c, info.CreatorJID)
	latestByVoter := make(map[string]store.StorePollVoteRow)

	storedVotes, err := a.DB.StoreListPollVotes(ctx, sessionID, chatKeys, messageID)
	if err != nil {
		return model.PollResultsResponse{}, err
	}
	for _, v := range storedVotes {
		latestByVoter[v.VoterJID] = v
	}

	rawMsgs, err := a.DB.StoreListChatRawMessages(ctx, sessionID, chatKeys, pollVoteScanLimit)
	if err != nil {
		return model.PollResultsResponse{}, err
	}
	for i := len(rawMsgs) - 1; i >= 0; i-- {
		rm := rawMsgs[i]
		if len(rm.ProtoBytes) == 0 {
			continue
		}
		voter := stripJIDDevice(rm.Wire.SenderJID)
		if rm.Wire.FromMe || voter == "" {
			if me == "" {
				continue
			}
			voter = me
		}
		hashes, tsMs, decErr := pc.DecryptPollVotePayload(ctx, model.DecryptPollVoteParams{
			ChatJID:        chatStr,
			CreatorJID:     info.CreatorJID,
			PollMsgID:      messageID,
			VoterJID:       voter,
			CreatorIsMe:    info.FromMe,
			FallbackSecret: info.Secret,
			ProtoBytes:     rm.ProtoBytes,
		})
		if decErr != nil || (hashes == nil && tsMs == 0) {
			continue
		}
		if prev, ok := latestByVoter[voter]; !ok || tsMs >= prev.SenderTsMs {
			latestByVoter[voter] = store.StorePollVoteRow{
				VoterJID:       voter,
				SelectedHashes: hashes,
				SenderTsMs:     tsMs,
			}
		}
	}

	hashToOption := make(map[string]string, len(info.Options))
	for _, opt := range info.Options {
		hashToOption[hex.EncodeToString(wa.HashPollOption(opt))] = opt
	}

	votersByOption := make(map[string][]string, len(info.Options))
	for voter, vote := range latestByVoter {
		for _, h := range vote.SelectedHashes {
			if optName, ok := hashToOption[hex.EncodeToString(h)]; ok {
				if !slices.Contains(votersByOption[optName], voter) {
					votersByOption[optName] = append(votersByOption[optName], voter)
				}
			}
		}
	}

	devInfo := c.DeviceInfo()
	var ownPNUser, ownLIDUser string
	if devInfo.PhoneNumber != nil {
		ownPNUser = jidUserPart(*devInfo.PhoneNumber)
	}
	if devInfo.LID != nil {
		ownLIDUser = jidUserPart(*devInfo.LID)
	}

	tallies := make([]model.PollOptionTally, 0, len(info.Options))
	myVotes := make([]string, 0)
	for _, opt := range info.Options {
		voters := votersByOption[opt]
		if voters == nil {
			voters = []string{}
		}
		slices.Sort(voters)
		tallies = append(tallies, model.PollOptionTally{
			Name:   opt,
			Voters: voters,
		})
		for _, v := range voters {
			vu := jidUserPart(v)
			if (ownPNUser != "" && vu == ownPNUser) || (ownLIDUser != "" && vu == ownLIDUser) {
				myVotes = append(myVotes, opt)
				break
			}
		}
	}

	return model.PollResultsResponse{
		Question:        info.Question,
		SelectableCount: info.SelectableCount,
		Options:         tallies,
		MyVotes:         myVotes,
	}, nil
}

// VotePoll encrypts and sends a poll vote (or empty slice to withdraw) on a stored poll.
func (a *App) VotePoll(ctx context.Context, sessionID, rawChat, messageID string, options []string) (model.PollVoteResponse, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.PollVoteResponse{}, err
	}
	pc, err := featureClient[wa.PollsClient](c, "polls")
	if err != nil {
		return model.PollVoteResponse{}, err
	}
	chat, err := model.ParseJID(rawChat)
	if err != nil {
		return model.PollVoteResponse{}, err
	}
	chatStr := chat.String()
	chatKeys := a.resolveStoreChatKeys(ctx, c, sessionID, chatStr)
	info, err := a.resolvePollInfo(ctx, sessionID, c, pc, chatKeys, chatStr, messageID)
	if err != nil {
		return model.PollVoteResponse{}, err
	}

	for _, opt := range options {
		if !slices.Contains(info.Options, opt) {
			return model.PollVoteResponse{}, &model.BadRequestError{
				Message: fmt.Sprintf("%s is not an option of this poll", opt),
			}
		}
	}
	if info.SelectableCount > 0 && len(options) > int(info.SelectableCount) {
		return model.PollVoteResponse{}, &model.BadRequestError{
			Message: fmt.Sprintf("this poll allows %d option(s)", info.SelectableCount),
		}
	}

	res, err := pc.SendPollVote(ctx, model.SendPollVoteParams{
		ChatJID:        chatStr,
		CreatorJID:     info.CreatorJID,
		PollMsgID:      messageID,
		CreatorIsMe:    info.FromMe,
		Options:        options,
		FallbackSecret: info.Secret,
	})
	if err != nil {
		return model.PollVoteResponse{}, err
	}

	if a.DB != nil {
		_ = a.DB.StoreRecordOutgoing(ctx, sessionID, res.MessageID, chatStr, "unknown", nil, res.SenderTsMs, res.ProtoBytes, nil, nil)
		_ = a.DB.StoreSavePollVote(ctx, sessionID, chatStr, messageID, res.VoterJID, res.SelectedHashes, res.SenderTsMs)
	}
	a.PublishStoreEvent(sessionID, model.WireEvent{Type: "messages", Chat: chatStr})

	return model.PollVoteResponse{MessageID: res.MessageID}, nil
}
