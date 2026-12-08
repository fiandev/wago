package wa

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waSyncAction"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/fiandev/wago/internal/model"
)

func contactSyncFromContact(evt *events.Contact) *ContactSyncEvent {
	if evt == nil {
		return nil
	}
	src := "appstate"
	if evt.FromFullSync {
		src = "appstate_sync"
	}
	cs := &ContactSyncEvent{JID: evt.JID.String(), Source: src}
	if evt.JID.Server == types.DefaultUserServer && evt.JID.User != "" {
		p := evt.JID.User
		cs.Phone = &p
	}
	if evt.Action != nil {
		if v := evt.Action.GetFullName(); v != "" {
			cs.FullName = &v
		}
		if v := evt.Action.GetFirstName(); v != "" {
			cs.FirstName = &v
		}
		if v := evt.Action.GetLidJID(); v != "" {
			cs.LIDJID = &v
		}
	}
	return cs
}

func contactSyncFromPushName(evt *events.PushName) *ContactSyncEvent {
	if evt == nil || evt.NewPushName == "" {
		return nil
	}
	pn := evt.NewPushName
	cs := &ContactSyncEvent{JID: evt.JID.ToNonAD().String(), PushName: &pn, Source: "push_name"}
	if evt.JID.Server == types.DefaultUserServer && evt.JID.User != "" {
		p := evt.JID.User
		cs.Phone = &p
	} else if evt.JIDAlt.Server == types.DefaultUserServer && evt.JIDAlt.User != "" {
		p := evt.JIDAlt.User
		cs.Phone = &p
	}
	if evt.JID.Server == types.HiddenUserServer {
		l := evt.JID.ToNonAD().String()
		cs.LIDJID = &l
	} else if evt.JIDAlt.Server == types.HiddenUserServer {
		l := evt.JIDAlt.ToNonAD().String()
		cs.LIDJID = &l
	}
	return cs
}

func contactSyncFromBusinessName(evt *events.BusinessName) *ContactSyncEvent {
	if evt == nil || evt.NewBusinessName == "" {
		return nil
	}
	bn := evt.NewBusinessName
	cs := &ContactSyncEvent{JID: evt.JID.ToNonAD().String(), BusinessName: &bn, Source: "business_name"}
	if evt.JID.Server == types.DefaultUserServer && evt.JID.User != "" {
		p := evt.JID.User
		cs.Phone = &p
	}
	return cs
}

// ContactsClient exposes WhatsApp Web contact lookup, address-book sync, LID resolution, and profile-picture operations.
type ContactsClient interface {
	CheckOnWhatsApp(ctx context.Context, phones []string) ([]model.WhatsAppCheckResult, error)
	GetUserInfo(ctx context.Context, jids []string) ([]model.UserInfo, error)
	SaveContact(ctx context.Context, jid string, in model.SaveContactInput) error
	ResolveLIDEntry(ctx context.Context, jid string) (*model.LidPnEntry, error)
	GetProfilePicture(ctx context.Context, jid string) (model.ProfilePictureInfo, error)
}

var _ ContactsClient = (*whatsmeowClient)(nil)

func (w *whatsmeowClient) CheckOnWhatsApp(ctx context.Context, phones []string) ([]model.WhatsAppCheckResult, error) {
	if len(phones) == 0 {
		return []model.WhatsAppCheckResult{}, nil
	}
	res, err := w.client.IsOnWhatsApp(ctx, phones)
	if err != nil {
		return nil, fmt.Errorf("check on whatsapp: %w", err)
	}
	out := make([]model.WhatsAppCheckResult, 0, len(res))
	for _, r := range res {
		phone := ""
		if !r.PhoneNumber.IsEmpty() {
			phone = r.PhoneNumber.User
		} else if r.Query != "" {
			phone = strings.TrimPrefix(r.Query, "+")
		} else {
			phone = r.JID.User
		}
		var jidPtr *string
		if !r.JID.IsEmpty() {
			s := r.JID.String()
			jidPtr = &s
		}
		out = append(out, model.WhatsAppCheckResult{
			Phone:        phone,
			JID:          jidPtr,
			IsRegistered: r.IsIn,
		})
	}
	return out, nil
}

func (w *whatsmeowClient) GetUserInfo(ctx context.Context, rawJIDs []string) ([]model.UserInfo, error) {
	if len(rawJIDs) == 0 {
		return []model.UserInfo{}, nil
	}
	parsed := make([]types.JID, 0, len(rawJIDs))
	for _, raw := range rawJIDs {
		jid, err := types.ParseJID(raw)
		if err != nil {
			return nil, &model.InvalidJIDError{Raw: raw}
		}
		parsed = append(parsed, jid)
	}
	infoMap, err := w.client.GetUserInfo(ctx, parsed)
	if err != nil {
		return nil, fmt.Errorf("get user info: %w", err)
	}
	out := make([]model.UserInfo, 0, len(infoMap))
	for jid, info := range infoMap {
		var lidPtr, statusPtr, picPtr *string
		if !info.LID.IsEmpty() {
			s := info.LID.String()
			lidPtr = &s
		}
		if info.Status != "" {
			s := info.Status
			statusPtr = &s
		}
		if info.PictureID != "" {
			s := info.PictureID
			picPtr = &s
		}
		out = append(out, model.UserInfo{
			JID:        jid.String(),
			LID:        lidPtr,
			Status:     statusPtr,
			IsBusiness: info.VerifiedName != nil,
			PictureID:  picPtr,
		})
	}
	return out, nil
}

func (w *whatsmeowClient) SaveContact(ctx context.Context, rawJID string, in model.SaveContactInput) error {
	parsed, err := types.ParseJID(rawJID)
	if err != nil {
		return &model.InvalidJIDError{Raw: rawJID}
	}
	if parsed.Server != types.DefaultUserServer || parsed.Device != 0 || parsed.User == "" {
		return &model.BadRequestError{
			Message: "save_contact: contact id must be a bare phone-number JID (not a LID, group, or device-specific JID)",
		}
	}
	patch := appstate.PatchInfo{
		Type: appstate.WAPatchCriticalUnblockLow,
		Mutations: []appstate.MutationInfo{{
			Index:   []string{appstate.IndexContact, parsed.String()},
			Version: 2,
			Value: &waSyncAction.SyncActionValue{
				ContactAction: &waSyncAction.ContactAction{
					FullName:                 in.FullName,
					FirstName:                in.FirstName,
					SaveOnPrimaryAddressbook: proto.Bool(in.SaveOnPrimaryAddressbook),
				},
			},
		}},
	}
	if err := w.client.SendAppState(ctx, patch); err != nil {
		return fmt.Errorf("save contact: %w", err)
	}
	if w.client.Store != nil && w.client.Store.Contacts != nil {
		var full, first string
		if in.FullName != nil {
			full = *in.FullName
		}
		if in.FirstName != nil {
			first = *in.FirstName
		}
		_ = w.client.Store.Contacts.PutContactName(ctx, parsed, full, first)
	}
	return nil
}

func (w *whatsmeowClient) ResolveLIDEntry(ctx context.Context, rawJID string) (*model.LidPnEntry, error) {
	parsed, err := types.ParseJID(rawJID)
	if err != nil {
		return nil, &model.InvalidJIDError{Raw: rawJID}
	}
	if w.client.Store == nil || w.client.Store.LIDs == nil {
		return nil, nil
	}
	switch parsed.Server {
	case types.HiddenUserServer:
		pn, err := w.client.Store.LIDs.GetPNForLID(ctx, parsed)
		if err != nil {
			return nil, fmt.Errorf("get pn for lid: %w", err)
		}
		if pn.IsEmpty() {
			return nil, nil
		}
		return &model.LidPnEntry{
			LID:            parsed.User,
			PhoneNumber:    pn.User,
			CreatedAt:      0,
			LearningSource: "whatsmeow",
		}, nil
	case types.DefaultUserServer:
		lid, err := w.client.Store.LIDs.GetLIDForPN(ctx, parsed)
		if err != nil {
			return nil, fmt.Errorf("get lid for pn: %w", err)
		}
		if lid.IsEmpty() {
			return nil, nil
		}
		return &model.LidPnEntry{
			LID:            lid.User,
			PhoneNumber:    parsed.User,
			CreatedAt:      0,
			LearningSource: "whatsmeow",
		}, nil
	default:
		return nil, nil
	}
}

func (w *whatsmeowClient) GetProfilePicture(ctx context.Context, rawJID string) (model.ProfilePictureInfo, error) {
	parsed, err := types.ParseJID(rawJID)
	if err != nil {
		return model.ProfilePictureInfo{}, &model.InvalidJIDError{Raw: rawJID}
	}
	pic, err := w.client.GetProfilePictureInfo(ctx, parsed, &whatsmeow.GetProfilePictureParams{Preview: false})
	if err != nil {
		if errors.Is(err, whatsmeow.ErrProfilePictureNotSet) || errors.Is(err, whatsmeow.ErrProfilePictureUnauthorized) {
			return model.ProfilePictureInfo{}, nil
		}
		return model.ProfilePictureInfo{}, fmt.Errorf("get profile picture: %w", err)
	}
	if pic == nil {
		return model.ProfilePictureInfo{}, nil
	}
	var dpPtr *string
	if pic.DirectPath != "" {
		dp := pic.DirectPath
		dpPtr = &dp
	}
	url := pic.URL
	id := pic.ID
	return model.ProfilePictureInfo{
		URL:        &url,
		DirectPath: dpPtr,
		PictureID:  &id,
	}, nil
}
