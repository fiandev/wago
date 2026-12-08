package wa

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"

	"github.com/fiandev/wago/internal/model"
)

// CommunitiesClient defines the WhatsApp community operations backed by a live session.
type CommunitiesClient interface {
	ListCommunities(ctx context.Context) ([]model.CommunitySummary, error)
	CreateCommunity(ctx context.Context, name string, description *string) (string, error)
	ListSubgroups(ctx context.Context, communityJID string) ([]model.CommunitySubgroupItem, error)
}

var _ CommunitiesClient = (*whatsmeowClient)(nil)

func (w *whatsmeowClient) ListCommunities(ctx context.Context) ([]model.CommunitySummary, error) {
	joined, err := w.client.GetJoinedGroups(ctx)
	if err != nil {
		return nil, fmt.Errorf("list communities: %w", err)
	}
	out := make([]model.CommunitySummary, 0)
	for _, g := range joined {
		if g == nil || !g.IsParent {
			continue
		}
		var desc *string
		if g.Topic != "" && !g.TopicDeleted {
			d := g.Topic
			desc = &d
		}
		count := len(g.Participants)
		if count == 0 && g.ParticipantCount > 0 {
			count = g.ParticipantCount
		}
		out = append(out, model.CommunitySummary{
			JID:          g.JID.String(),
			Name:         g.Name,
			Description:  desc,
			Participants: count,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		li := strings.ToLower(out[i].Name)
		lj := strings.ToLower(out[j].Name)
		if li != lj {
			return li < lj
		}
		return out[i].JID < out[j].JID
	})
	return out, nil
}

func (w *whatsmeowClient) CreateCommunity(ctx context.Context, name string, description *string) (string, error) {
	req := whatsmeow.ReqCreateGroup{
		Name: name,
		GroupParent: types.GroupParent{
			IsParent:                      true,
			DefaultMembershipApprovalMode: "request_required",
		},
	}
	info, err := w.client.CreateGroup(ctx, req)
	if err != nil {
		return "", fmt.Errorf("create community: %w", err)
	}
	if description != nil {
		if err := w.client.SetGroupTopic(ctx, info.JID, "", "", *description); err != nil {
			return "", fmt.Errorf("community %s created, set description: %w", info.JID, err)
		}
	}
	return info.JID.String(), nil
}

func (w *whatsmeowClient) ListSubgroups(ctx context.Context, communityJID string) ([]model.CommunitySubgroupItem, error) {
	jid, err := types.ParseJID(communityJID)
	if err != nil {
		return nil, &model.InvalidJIDError{Raw: communityJID}
	}
	targets, err := w.client.GetSubGroups(ctx, jid)
	if err != nil {
		return nil, mapGroupError(communityJID, err)
	}
	out := make([]model.CommunitySubgroupItem, 0, len(targets))
	for _, sg := range targets {
		if sg == nil {
			continue
		}
		out = append(out, model.CommunitySubgroupItem{
			JID:          sg.JID.String(),
			Subject:      sg.Name,
			Participants: nil,
			Announcement: sg.IsDefaultSubGroup,
			GeneralChat:  false,
		})
	}
	return out, nil
}
