package app

import (
	"context"
	"strings"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/wa"
)

// ListContacts returns paginated locally cached contacts for a session.
func (a *App) ListContacts(ctx context.Context, sessionID string, q *string, limit, offset int) (model.StoredContactListResponse, error) {
	if err := a.ensureSessionExists(ctx, sessionID); err != nil {
		return model.StoredContactListResponse{}, err
	}
	if limit <= 0 {
		limit = 100
	} else if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}
	rows, total, err := a.DB.ListContacts(ctx, sessionID, q, limit, offset)
	if err != nil {
		return model.StoredContactListResponse{}, err
	}
	if rows == nil {
		rows = []model.StoredContact{}
	}
	return model.StoredContactListResponse{
		Contacts: rows,
		Total:    total,
		Limit:    uint32(limit),
		Offset:   uint32(offset),
	}, nil
}

// CheckOnWhatsApp checks whether the given phone numbers are registered on WhatsApp.
func (a *App) CheckOnWhatsApp(ctx context.Context, sessionID string, phones []string) ([]model.WhatsAppCheckResult, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	cc, err := featureClient[wa.ContactsClient](c, "contacts")
	if err != nil {
		return nil, err
	}
	res, err := cc.CheckOnWhatsApp(ctx, phones)
	if err != nil {
		return nil, err
	}
	if res == nil {
		res = []model.WhatsAppCheckResult{}
	}
	return res, nil
}

// GetContactInfo fetches registered user info for a list of phone numbers or JIDs.
func (a *App) GetContactInfo(ctx context.Context, sessionID string, phones []string) ([]model.ContactInfo, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	cc, err := featureClient[wa.ContactsClient](c, "contacts")
	if err != nil {
		return nil, err
	}
	jids := make([]string, 0, len(phones))
	for _, raw := range phones {
		parsed, err := model.ParseJID(raw)
		if err != nil {
			return nil, err
		}
		jids = append(jids, parsed.String())
	}
	users, err := cc.GetUserInfo(ctx, jids)
	if err != nil {
		return nil, err
	}
	out := make([]model.ContactInfo, 0, len(users))
	for _, u := range users {
		out = append(out, model.ContactInfo{
			JID:          u.JID,
			LID:          u.LID,
			IsRegistered: true,
			IsBusiness:   u.IsBusiness,
			Status:       u.Status,
			PictureID:    u.PictureID,
		})
	}
	return out, nil
}

// GetUserInfo fetches profile metadata for a list of full WhatsApp JIDs.
func (a *App) GetUserInfo(ctx context.Context, sessionID string, rawJIDs []string) ([]model.UserInfo, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	cc, err := featureClient[wa.ContactsClient](c, "contacts")
	if err != nil {
		return nil, err
	}
	jids := make([]string, 0, len(rawJIDs))
	for _, raw := range rawJIDs {
		if !strings.Contains(raw, "@") {
			return nil, &model.InvalidJIDError{Raw: raw}
		}
		parsed, err := model.ParseJID(raw)
		if err != nil {
			return nil, err
		}
		jids = append(jids, parsed.String())
	}
	users, err := cc.GetUserInfo(ctx, jids)
	if err != nil {
		return nil, err
	}
	if users == nil {
		users = []model.UserInfo{}
	}
	return users, nil
}

// SaveContact saves or renames a phone-number contact in the session address book.
func (a *App) SaveContact(ctx context.Context, sessionID, rawJID string, in model.SaveContactInput) error {
	if in.FullName == nil && in.FirstName == nil {
		return &model.BadRequestError{Message: "at least one of full_name or first_name is required"}
	}
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	cc, err := featureClient[wa.ContactsClient](c, "contacts")
	if err != nil {
		return err
	}
	parsed, err := model.ParseJID(rawJID)
	if err != nil {
		return err
	}
	if parsed.Server != "s.whatsapp.net" || strings.Contains(parsed.User, ":") || parsed.User == "" {
		return &model.BadRequestError{
			Message: "save_contact: contact id must be a bare phone-number JID (not a LID, group, or device-specific JID)",
		}
	}
	jidStr := parsed.String()
	if err := cc.SaveContact(ctx, jidStr, in); err != nil {
		return err
	}
	if a.DB != nil {
		phone := parsed.User
		if err := a.DB.UpsertContact(ctx, model.ContactUpsert{
			SessionID: sessionID,
			JID:       jidStr,
			Phone:     &phone,
			FullName:  in.FullName,
			FirstName: in.FirstName,
			Source:    "manual",
		}); err != nil {
			a.Logger.Warn("upsert saved contact", "session_id", sessionID, "jid", jidStr, "error", err)
		}
	}
	return nil
}

// ResolveLID resolves a @lid JID to its phone number or a phone-number JID to its LID.
func (a *App) ResolveLID(ctx context.Context, sessionID, rawJID string) (model.LidPnEntry, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.LidPnEntry{}, err
	}
	cc, err := featureClient[wa.ContactsClient](c, "contacts")
	if err != nil {
		return model.LidPnEntry{}, err
	}
	parsed, err := model.ParseJID(rawJID)
	if err != nil {
		return model.LidPnEntry{}, err
	}
	entry, err := cc.ResolveLIDEntry(ctx, parsed.String())
	if err != nil {
		return model.LidPnEntry{}, err
	}
	if entry == nil {
		return model.LidPnEntry{}, &model.NotFoundError{Kind: "Contact", ID: rawJID}
	}
	return *entry, nil
}

// GetProfilePicture fetches the full-size profile picture metadata for a contact or group JID.
func (a *App) GetProfilePicture(ctx context.Context, sessionID, rawJID string) (model.ProfilePictureInfo, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return model.ProfilePictureInfo{}, err
	}
	cc, err := featureClient[wa.ContactsClient](c, "contacts")
	if err != nil {
		return model.ProfilePictureInfo{}, err
	}
	parsed, err := model.ParseJID(rawJID)
	if err != nil {
		return model.ProfilePictureInfo{}, err
	}
	return cc.GetProfilePicture(ctx, parsed.String())
}

func (a *App) upsertContactFromMessage(ctx context.Context, sessionID string, msg *model.MessageEventData) {
	if a.DB == nil || msg == nil || msg.IsFromMe || msg.From == "" {
		return
	}
	err := a.DB.UpsertContact(ctx, model.ContactUpsert{
		SessionID:    sessionID,
		JID:          msg.From,
		Phone:        msg.FromPhone,
		PushName:     msg.PushName,
		BusinessName: msg.VerifiedName,
		Source:       "message",
	})
	if err != nil {
		a.Logger.Warn("upsert contact from message", "session_id", sessionID, "jid", msg.From, "error", err)
	}
}

func (a *App) applyContactSyncEvent(ctx context.Context, sessionID string, ev *wa.ContactSyncEvent) {
	if a.DB == nil || ev == nil || ev.JID == "" {
		return
	}
	err := a.DB.UpsertContact(ctx, model.ContactUpsert{
		SessionID:    sessionID,
		JID:          ev.JID,
		Phone:        ev.Phone,
		LIDJID:       ev.LIDJID,
		FullName:     ev.FullName,
		FirstName:    ev.FirstName,
		PushName:     ev.PushName,
		BusinessName: ev.BusinessName,
		Source:       ev.Source,
	})
	if err != nil {
		a.Logger.Warn("upsert contact from event", "session_id", sessionID, "jid", ev.JID, "error", err)
	}
}
