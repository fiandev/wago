package app

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"strings"
	"unicode/utf8"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/wa"
)

const (
	groupSubjectMaxRunes     = 100
	groupDescriptionMaxRunes = 2048
	groupPictureSide         = 640
	groupPictureJPEGQuality  = 85
)

// ListGroups returns all groups the session participates in.
func (a *App) ListGroups(ctx context.Context, sessionID string) ([]model.GroupInfo, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	gc, err := featureClient[wa.GroupsClient](c, "groups")
	if err != nil {
		return nil, err
	}
	return gc.ListGroups(ctx)
}

// GetGroup returns basic metadata and participants for a group.
func (a *App) GetGroup(ctx context.Context, sessionID, rawGroupJID string) (model.GroupInfo, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.GroupInfo{}, err
	}
	gc, err := featureClient[wa.GroupsClient](c, "groups")
	if err != nil {
		return model.GroupInfo{}, err
	}
	jid, err := model.ParseJID(rawGroupJID)
	if err != nil {
		return model.GroupInfo{}, err
	}
	return gc.GetGroup(ctx, jid.String())
}

// GetGroupInfo returns full group metadata including settings and description.
func (a *App) GetGroupInfo(ctx context.Context, sessionID, rawGroupJID string) (model.GroupInfoCached, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.GroupInfoCached{}, err
	}
	gc, err := featureClient[wa.GroupsClient](c, "groups")
	if err != nil {
		return model.GroupInfoCached{}, err
	}
	jid, err := model.ParseJID(rawGroupJID)
	if err != nil {
		return model.GroupInfoCached{}, err
	}
	return gc.GetGroupInfo(ctx, jid.String())
}

// CreateGroup creates a new WhatsApp group and returns its JID.
func (a *App) CreateGroup(ctx context.Context, sessionID string, params model.CreateGroupParams) (string, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return "", err
	}
	gc, err := featureClient[wa.GroupsClient](c, "groups")
	if err != nil {
		return "", err
	}
	participants, err := parseGroupParticipants(params.Participants)
	if err != nil {
		return "", err
	}
	if err := validateGroupModeEnums(params.MembershipApprovalMode, params.MemberAddMode, params.MemberLinkMode); err != nil {
		return "", err
	}
	params.Participants = participants
	return gc.CreateGroup(ctx, params)
}

// SetGroupSubject updates the subject (name) of a group.
func (a *App) SetGroupSubject(ctx context.Context, sessionID, rawGroupJID, subject string) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	gc, err := featureClient[wa.GroupsClient](c, "groups")
	if err != nil {
		return err
	}
	jid, err := model.ParseJID(rawGroupJID)
	if err != nil {
		return err
	}
	if utf8.RuneCountInString(subject) > groupSubjectMaxRunes {
		return &model.BadRequestError{Message: fmt.Sprintf("Group subject exceeds %d characters", groupSubjectMaxRunes)}
	}
	return gc.SetGroupSubject(ctx, jid.String(), subject)
}

// SetGroupDescription updates or clears the description of a group.
func (a *App) SetGroupDescription(ctx context.Context, sessionID, rawGroupJID string, description, prevID *string) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	gc, err := featureClient[wa.GroupsClient](c, "groups")
	if err != nil {
		return err
	}
	jid, err := model.ParseJID(rawGroupJID)
	if err != nil {
		return err
	}
	if description != nil && utf8.RuneCountInString(*description) > groupDescriptionMaxRunes {
		return &model.BadRequestError{Message: fmt.Sprintf("Group description exceeds %d characters", groupDescriptionMaxRunes)}
	}
	return gc.SetGroupDescription(ctx, jid.String(), description, prevID)
}

// LeaveGroup leaves a group.
func (a *App) LeaveGroup(ctx context.Context, sessionID, rawGroupJID string) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	gc, err := featureClient[wa.GroupsClient](c, "groups")
	if err != nil {
		return err
	}
	jid, err := model.ParseJID(rawGroupJID)
	if err != nil {
		return err
	}
	return gc.LeaveGroup(ctx, jid.String())
}

// AddParticipants adds participants to a group.
func (a *App) AddParticipants(ctx context.Context, sessionID, rawGroupJID string, rawParticipants []string) ([]model.ParticipantChangeResult, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	gc, err := featureClient[wa.GroupsClient](c, "groups")
	if err != nil {
		return nil, err
	}
	jid, err := model.ParseJID(rawGroupJID)
	if err != nil {
		return nil, err
	}
	participants, err := parseGroupParticipants(rawParticipants)
	if err != nil {
		return nil, err
	}
	return gc.AddParticipants(ctx, jid.String(), participants)
}

// RemoveParticipants removes participants from a group.
func (a *App) RemoveParticipants(ctx context.Context, sessionID, rawGroupJID string, rawParticipants []string) ([]model.ParticipantChangeResult, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	gc, err := featureClient[wa.GroupsClient](c, "groups")
	if err != nil {
		return nil, err
	}
	jid, err := model.ParseJID(rawGroupJID)
	if err != nil {
		return nil, err
	}
	participants, err := parseGroupParticipants(rawParticipants)
	if err != nil {
		return nil, err
	}
	return gc.RemoveParticipants(ctx, jid.String(), participants)
}

// PromoteParticipants promotes participants to group admin.
func (a *App) PromoteParticipants(ctx context.Context, sessionID, rawGroupJID string, rawParticipants []string) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	gc, err := featureClient[wa.GroupsClient](c, "groups")
	if err != nil {
		return err
	}
	jid, err := model.ParseJID(rawGroupJID)
	if err != nil {
		return err
	}
	participants, err := parseGroupParticipants(rawParticipants)
	if err != nil {
		return err
	}
	return gc.PromoteParticipants(ctx, jid.String(), participants)
}

// DemoteParticipants demotes participants from group admin.
func (a *App) DemoteParticipants(ctx context.Context, sessionID, rawGroupJID string, rawParticipants []string) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	gc, err := featureClient[wa.GroupsClient](c, "groups")
	if err != nil {
		return err
	}
	jid, err := model.ParseJID(rawGroupJID)
	if err != nil {
		return err
	}
	participants, err := parseGroupParticipants(rawParticipants)
	if err != nil {
		return err
	}
	return gc.DemoteParticipants(ctx, jid.String(), participants)
}

// GetInviteLink retrieves or resets a group's invite link.
func (a *App) GetInviteLink(ctx context.Context, sessionID, rawGroupJID string, reset bool) (string, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return "", err
	}
	gc, err := featureClient[wa.GroupsClient](c, "groups")
	if err != nil {
		return "", err
	}
	jid, err := model.ParseJID(rawGroupJID)
	if err != nil {
		return "", err
	}
	return gc.GetInviteLink(ctx, jid.String(), reset)
}

// SetGroupSettings updates one or more group settings.
func (a *App) SetGroupSettings(ctx context.Context, sessionID, rawGroupJID string, settings model.SetGroupSettingsParams) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	gc, err := featureClient[wa.GroupsClient](c, "groups")
	if err != nil {
		return err
	}
	jid, err := model.ParseJID(rawGroupJID)
	if err != nil {
		return err
	}
	if err := validateGroupModeEnums(settings.MembershipApprovalMode, settings.MemberAddMode, settings.MemberLinkMode); err != nil {
		return err
	}
	return gc.SetGroupSettings(ctx, jid.String(), settings)
}

// SetGroupPicture downloads/decodes the image, crops it to a 640x640 JPEG, and sets the group photo.
func (a *App) SetGroupPicture(ctx context.Context, sessionID, rawGroupJID string, media model.MediaData) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	gc, err := featureClient[wa.GroupsClient](c, "groups")
	if err != nil {
		return err
	}
	jid, err := model.ParseJID(rawGroupJID)
	if err != nil {
		return err
	}
	rawBytes, _, err := a.resolveMediaData(ctx, media, "image/jpeg")
	if err != nil {
		return err
	}
	jpegBytes, err := squareJPEG(rawBytes)
	if err != nil {
		return err
	}
	return gc.SetGroupPhoto(ctx, jid.String(), jpegBytes)
}

// JoinGroup joins a group using an invite code or full chat.whatsapp.com URL.
func (a *App) JoinGroup(ctx context.Context, sessionID, code string) (model.JoinGroupResponse, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.JoinGroupResponse{}, err
	}
	gc, err := featureClient[wa.GroupsClient](c, "groups")
	if err != nil {
		return model.JoinGroupResponse{}, err
	}
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		return model.JoinGroupResponse{}, &model.BadRequestError{Message: "Invite code must not be empty"}
	}
	return gc.JoinGroup(ctx, trimmed)
}

// GetInviteInfo fetches preview metadata for a group invite code without joining.
func (a *App) GetInviteInfo(ctx context.Context, sessionID, code string) (model.InviteInfoResponse, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.InviteInfoResponse{}, err
	}
	gc, err := featureClient[wa.GroupsClient](c, "groups")
	if err != nil {
		return model.InviteInfoResponse{}, err
	}
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		return model.InviteInfoResponse{}, &model.BadRequestError{Message: "Invite code must not be empty"}
	}
	return gc.GetInviteInfo(ctx, trimmed)
}

func parseGroupParticipants(raw []string) ([]string, error) {
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		jid, err := model.ParseJID(p)
		if err != nil {
			return nil, err
		}
		out = append(out, jid.String())
	}
	return out, nil
}

func validateGroupModeEnums(approval, addMode, linkMode *string) error {
	if approval != nil {
		switch *approval {
		case "off", "on":
		default:
			return &model.BadRequestError{Message: fmt.Sprintf("Invalid membership_approval_mode: %s", *approval)}
		}
	}
	if addMode != nil {
		switch *addMode {
		case "admin_add", "all_member_add":
		default:
			return &model.BadRequestError{Message: fmt.Sprintf("Invalid member_add_mode: %s", *addMode)}
		}
	}
	if linkMode != nil {
		switch *linkMode {
		case "admin_link", "all_member_link":
		default:
			return &model.BadRequestError{Message: fmt.Sprintf("Invalid member_link_mode: %s", *linkMode)}
		}
	}
	return nil
}

func squareJPEG(raw []byte) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, &model.BadRequestError{Message: "picture is not a readable image"}
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, &model.BadRequestError{Message: "picture is not a readable image"}
	}
	side := min(w, h)
	x0 := b.Min.X + (w-side)/2
	y0 := b.Min.Y + (h-side)/2
	cropRect := image.Rect(x0, y0, x0+side, y0+side)

	dst := image.NewRGBA(image.Rect(0, 0, groupPictureSide, groupPictureSide))
	draw.Draw(dst, dst.Bounds(), image.Black, image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, cropRect, draw.Over, nil)

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: groupPictureJPEGQuality}); err != nil {
		return nil, fmt.Errorf("encode group picture jpeg: %w", err)
	}
	return buf.Bytes(), nil
}
