package app

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/wa"
)

func parseNewsletterJID(raw string) (model.JID, error) {
	jid, err := model.ParseJID(raw)
	if err != nil {
		return model.JID{}, err
	}
	if !strings.Contains(raw, "@") || jid.Server != "newsletter" {
		return model.JID{}, &model.InvalidJIDError{Raw: raw}
	}
	return jid, nil
}

// SendNewsletterAdminInvite sends a newsletter admin invitation message through the standard send pipeline.
func (a *App) SendNewsletterAdminInvite(ctx context.Context, sessionID, rawTo string, params model.SendNewsletterAdminInviteParams) (model.SendResponse, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.SendResponse{}, err
	}
	nc, err := featureClient[wa.NewsletterClient](c, "newsletter")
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
	msgID, err := nc.SendNewsletterAdminInvite(ctx, to, params)
	if err != nil {
		if recorded {
			_ = a.DB.ForgetNewChat(ctx, sessionID, to)
		}
		return model.SendResponse{}, err
	}
	a.recordOutgoingHistory(ctx, sessionID, msgID, to, "newsletter_admin_invite", params.Caption, params.ReplyTo, nil)
	ts := time.Now().UTC().Unix()
	return model.SendResponse{Status: "sent", MessageID: &msgID, Timestamp: &ts, To: &to}, nil
}

// SendNewsletterFollowerInvite sends a newsletter follower invitation message through the standard send pipeline.
func (a *App) SendNewsletterFollowerInvite(ctx context.Context, sessionID, rawTo string, params model.SendNewsletterFollowerInviteParams) (model.SendResponse, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.SendResponse{}, err
	}
	nc, err := featureClient[wa.NewsletterClient](c, "newsletter")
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
	msgID, err := nc.SendNewsletterFollowerInvite(ctx, to, params)
	if err != nil {
		if recorded {
			_ = a.DB.ForgetNewChat(ctx, sessionID, to)
		}
		return model.SendResponse{}, err
	}
	a.recordOutgoingHistory(ctx, sessionID, msgID, to, "newsletter_follower_invite", params.Caption, params.ReplyTo, nil)
	ts := time.Now().UTC().Unix()
	return model.SendResponse{Status: "sent", MessageID: &msgID, Timestamp: &ts, To: &to}, nil
}

// SendNewsletterForward forwards a newsletter post to a chat through the standard send pipeline.
func (a *App) SendNewsletterForward(ctx context.Context, sessionID, rawTo string, params model.SendNewsletterForwardParams) (model.SendResponse, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.SendResponse{}, err
	}
	nc, err := featureClient[wa.NewsletterClient](c, "newsletter")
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
	msgID, err := nc.SendNewsletterForward(ctx, to, params)
	if err != nil {
		if recorded {
			_ = a.DB.ForgetNewChat(ctx, sessionID, to)
		}
		return model.SendResponse{}, err
	}
	text := params.Text
	a.recordOutgoingHistory(ctx, sessionID, msgID, to, "text", &text, nil, nil)
	ts := time.Now().UTC().Unix()
	return model.SendResponse{Status: "sent", MessageID: &msgID, Timestamp: &ts, To: &to}, nil
}

// CreateNewsletter creates a new WhatsApp channel.
func (a *App) CreateNewsletter(ctx context.Context, sessionID, name string, description, pictureB64 *string) (model.NewsletterMetadata, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.NewsletterMetadata{}, err
	}
	nc, err := featureClient[wa.NewsletterClient](c, "newsletter")
	if err != nil {
		return model.NewsletterMetadata{}, err
	}
	if strings.TrimSpace(name) == "" {
		return model.NewsletterMetadata{}, &model.BadRequestError{Message: "name must not be empty"}
	}
	var desc string
	if description != nil {
		desc = *description
	}
	var pic []byte
	if pictureB64 != nil && *pictureB64 != "" {
		decoded, err := base64.StdEncoding.DecodeString(*pictureB64)
		if err != nil {
			return model.NewsletterMetadata{}, &model.BadRequestError{Message: fmt.Sprintf("Invalid picture_b64: %v", err)}
		}
		pic = decoded
	}
	return nc.CreateNewsletter(ctx, model.CreateNewsletterParams{
		Name:        name,
		Description: desc,
		Picture:     pic,
	})
}

// GetNewsletterMetadata fetches metadata for a newsletter by JID.
func (a *App) GetNewsletterMetadata(ctx context.Context, sessionID, rawJID string) (model.NewsletterMetadata, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.NewsletterMetadata{}, err
	}
	nc, err := featureClient[wa.NewsletterClient](c, "newsletter")
	if err != nil {
		return model.NewsletterMetadata{}, err
	}
	jid, err := parseNewsletterJID(rawJID)
	if err != nil {
		return model.NewsletterMetadata{}, err
	}
	return nc.GetNewsletterMetadata(ctx, jid.String())
}

// GetNewsletterMetadataByInvite fetches metadata for a newsletter by invite code or URL.
func (a *App) GetNewsletterMetadataByInvite(ctx context.Context, sessionID, code string) (model.NewsletterMetadata, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.NewsletterMetadata{}, err
	}
	nc, err := featureClient[wa.NewsletterClient](c, "newsletter")
	if err != nil {
		return model.NewsletterMetadata{}, err
	}
	return nc.GetNewsletterMetadataByInvite(ctx, code)
}

// ListSubscribedNewsletters lists all newsletters subscribed by the session.
func (a *App) ListSubscribedNewsletters(ctx context.Context, sessionID string) ([]model.NewsletterMetadata, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	nc, err := featureClient[wa.NewsletterClient](c, "newsletter")
	if err != nil {
		return nil, err
	}
	return nc.ListSubscribedNewsletters(ctx)
}

// JoinNewsletter subscribes the session to a newsletter.
func (a *App) JoinNewsletter(ctx context.Context, sessionID, rawJID string) (model.NewsletterMetadata, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.NewsletterMetadata{}, err
	}
	nc, err := featureClient[wa.NewsletterClient](c, "newsletter")
	if err != nil {
		return model.NewsletterMetadata{}, err
	}
	jid, err := parseNewsletterJID(rawJID)
	if err != nil {
		return model.NewsletterMetadata{}, err
	}
	return nc.JoinNewsletter(ctx, jid.String())
}

// LeaveNewsletter unsubscribes the session from a newsletter.
func (a *App) LeaveNewsletter(ctx context.Context, sessionID, rawJID string) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	nc, err := featureClient[wa.NewsletterClient](c, "newsletter")
	if err != nil {
		return err
	}
	jid, err := parseNewsletterJID(rawJID)
	if err != nil {
		return err
	}
	return nc.LeaveNewsletter(ctx, jid.String())
}

// DeleteNewsletter deletes an owned newsletter.
func (a *App) DeleteNewsletter(ctx context.Context, sessionID, rawJID string) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	nc, err := featureClient[wa.NewsletterClient](c, "newsletter")
	if err != nil {
		return err
	}
	jid, err := parseNewsletterJID(rawJID)
	if err != nil {
		return err
	}
	return nc.DeleteNewsletter(ctx, jid.String())
}

// ChangeNewsletterOwner transfers ownership of a newsletter to another user.
func (a *App) ChangeNewsletterOwner(ctx context.Context, sessionID, rawJID, rawUser string) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	nc, err := featureClient[wa.NewsletterClient](c, "newsletter")
	if err != nil {
		return err
	}
	jid, err := parseNewsletterJID(rawJID)
	if err != nil {
		return err
	}
	user, err := model.ParseJID(rawUser)
	if err != nil {
		return err
	}
	resolved := c.ResolveLID(ctx, user.String())
	return nc.ChangeNewsletterOwner(ctx, jid.String(), resolved)
}

// DemoteNewsletterAdmin demotes an admin of a newsletter back to subscriber.
func (a *App) DemoteNewsletterAdmin(ctx context.Context, sessionID, rawJID, rawUser string) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	nc, err := featureClient[wa.NewsletterClient](c, "newsletter")
	if err != nil {
		return err
	}
	jid, err := parseNewsletterJID(rawJID)
	if err != nil {
		return err
	}
	user, err := model.ParseJID(rawUser)
	if err != nil {
		return err
	}
	resolved := c.ResolveLID(ctx, user.String())
	return nc.DemoteNewsletterAdmin(ctx, jid.String(), resolved)
}

// GetNewsletterAdminInfo fetches admin metadata for a newsletter.
func (a *App) GetNewsletterAdminInfo(ctx context.Context, sessionID, rawJID string) (model.NewsletterAdminInfo, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.NewsletterAdminInfo{}, err
	}
	nc, err := featureClient[wa.NewsletterClient](c, "newsletter")
	if err != nil {
		return model.NewsletterAdminInfo{}, err
	}
	jid, err := parseNewsletterJID(rawJID)
	if err != nil {
		return model.NewsletterAdminInfo{}, err
	}
	return nc.GetNewsletterAdminInfo(ctx, jid.String())
}

// GetNewsletterFollowers fetches followers of a newsletter up to limit (default 50).
func (a *App) GetNewsletterFollowers(ctx context.Context, sessionID, rawJID string, limit *uint32) ([]model.NewsletterFollower, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	nc, err := featureClient[wa.NewsletterClient](c, "newsletter")
	if err != nil {
		return nil, err
	}
	jid, err := parseNewsletterJID(rawJID)
	if err != nil {
		return nil, err
	}
	n := uint32(50)
	if limit != nil && *limit > 0 {
		n = *limit
	}
	return nc.GetNewsletterFollowers(ctx, jid.String(), n)
}

// SetNewsletterMute toggles mute state for a newsletter.
func (a *App) SetNewsletterMute(ctx context.Context, sessionID, rawJID string, muted bool) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	nc, err := featureClient[wa.NewsletterClient](c, "newsletter")
	if err != nil {
		return err
	}
	jid, err := parseNewsletterJID(rawJID)
	if err != nil {
		return err
	}
	return nc.SetNewsletterMute(ctx, jid.String(), muted)
}

// ListNewsletterMessages lists posts from a newsletter, paginated backwards with before.
func (a *App) ListNewsletterMessages(ctx context.Context, sessionID, rawJID string, count *uint32, before *uint64) ([]model.NewsletterMessageItem, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	nc, err := featureClient[wa.NewsletterClient](c, "newsletter")
	if err != nil {
		return nil, err
	}
	jid, err := parseNewsletterJID(rawJID)
	if err != nil {
		return nil, err
	}
	n := uint32(50)
	if count != nil {
		n = *count
		if n < 1 {
			n = 1
		} else if n > 100 {
			n = 100
		}
	}
	return nc.ListNewsletterMessages(ctx, jid.String(), n, before)
}

// ReactToNewsletterPost sends or clears an emoji reaction on a newsletter post.
func (a *App) ReactToNewsletterPost(ctx context.Context, sessionID, rawJID string, serverID uint64, emoji string) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	nc, err := featureClient[wa.NewsletterClient](c, "newsletter")
	if err != nil {
		return err
	}
	jid, err := parseNewsletterJID(rawJID)
	if err != nil {
		return err
	}
	return nc.ReactToNewsletterPost(ctx, jid.String(), serverID, emoji)
}
