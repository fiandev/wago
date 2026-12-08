package app

import (
	"context"
	"fmt"
	"unicode/utf8"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/wa"
)

// ListCommunities returns all communities the session belongs to.
func (a *App) ListCommunities(ctx context.Context, sessionID string) ([]model.CommunitySummary, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	cc, err := featureClient[wa.CommunitiesClient](c, "communities")
	if err != nil {
		return nil, err
	}
	return cc.ListCommunities(ctx)
}

// CreateCommunity creates a new WhatsApp community and returns its JID.
func (a *App) CreateCommunity(ctx context.Context, sessionID, name string, description *string) (string, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return "", err
	}
	cc, err := featureClient[wa.CommunitiesClient](c, "communities")
	if err != nil {
		return "", err
	}
	if utf8.RuneCountInString(name) > groupSubjectMaxRunes {
		return "", &model.BadRequestError{Message: fmt.Sprintf("Group subject exceeds %d characters", groupSubjectMaxRunes)}
	}
	if description != nil && utf8.RuneCountInString(*description) > groupDescriptionMaxRunes {
		return "", &model.BadRequestError{Message: fmt.Sprintf("Group description exceeds %d characters", groupDescriptionMaxRunes)}
	}
	return cc.CreateCommunity(ctx, name, description)
}

// ListSubgroups returns subgroups linked to a community.
func (a *App) ListSubgroups(ctx context.Context, sessionID, rawCommunityJID string) ([]model.CommunitySubgroupItem, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	cc, err := featureClient[wa.CommunitiesClient](c, "communities")
	if err != nil {
		return nil, err
	}
	jid, err := model.ParseJID(rawCommunityJID)
	if err != nil {
		return nil, err
	}
	return cc.ListSubgroups(ctx, jid.String())
}
