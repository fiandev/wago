package wa

import (
	"context"
	"fmt"
	"strings"

	"go.mau.fi/util/jsontime"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/appstate"
	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/types"

	"github.com/fiandev/wago/internal/model"
)

// ProfileClient exposes WhatsApp Web operations on the linked account's own profile.
type ProfileClient interface {
	GetProfile(ctx context.Context) (model.ProfileInfo, error)
	SetAbout(ctx context.Context, about string, emoji *string) error
	SetPushName(ctx context.Context, name string) (syncPending bool, err error)
	SetProfilePicture(ctx context.Context, jpeg []byte) error
	RemoveProfilePicture(ctx context.Context) error
}

var _ ProfileClient = (*whatsmeowClient)(nil)

func (w *whatsmeowClient) GetProfile(ctx context.Context) (model.ProfileInfo, error) {
	var jidPtr, lidPtr, phonePtr, aboutPtr, picURLPtr *string
	var name string
	var ownJID types.JID
	if w.client.Store != nil {
		name = w.client.Store.PushName
		if w.client.Store.ID != nil {
			ownJID = w.client.Store.ID.ToNonAD()
			js := ownJID.String()
			jidPtr = &js
			if ownJID.User != "" {
				ps := ownJID.User
				phonePtr = &ps
			}
		}
		if !w.client.Store.LID.IsEmpty() {
			ls := w.client.Store.LID.String()
			lidPtr = &ls
		}
	}
	if !ownJID.IsEmpty() {
		if infoMap, err := w.client.GetUserInfo(ctx, []types.JID{ownJID}); err == nil {
			if info, ok := infoMap[ownJID]; ok && info.Status != "" {
				s := info.Status
				aboutPtr = &s
			}
		}
		if pic, err := w.client.GetProfilePictureInfo(ctx, ownJID, &whatsmeow.GetProfilePictureParams{Preview: false}); err == nil && pic != nil && pic.URL != "" {
			u := pic.URL
			picURLPtr = &u
		}
	}
	return model.ProfileInfo{
		JID:         jidPtr,
		LID:         lidPtr,
		PhoneNumber: phonePtr,
		Name:        name,
		About:       aboutPtr,
		PictureURL:  picURLPtr,
	}, nil
}

func (w *whatsmeowClient) SetAbout(ctx context.Context, about string, emoji *string) error {
	trimmed := strings.TrimSpace(about)
	var input types.SetStatusInput
	if trimmed == "" {
		input = types.SetStatusInput{
			Text:     nil,
			Duration: jsontime.SInt(0),
		}
	} else {
		input = types.SetStatusInput{
			Text:     &trimmed,
			Duration: jsontime.SInt(-1),
		}
		if emoji != nil {
			if e := strings.TrimSpace(*emoji); e != "" {
				input.Emoji = &types.SetStatusEmoji{Content: e}
			}
		}
	}
	if err := w.client.SetStatusMessage(ctx, input); err != nil {
		return fmt.Errorf("about: %w", err)
	}
	return nil
}

func (w *whatsmeowClient) SetPushName(ctx context.Context, name string) (bool, error) {
	if err := w.client.DangerousInternals().SendNode(ctx, waBinary.Node{
		Tag:   "presence",
		Attrs: waBinary.Attrs{"name": name},
	}); err != nil {
		return false, fmt.Errorf("name: %w", err)
	}
	if w.client.Store != nil {
		w.client.Store.PushName = name
		_ = w.client.Store.Save(ctx)
	}
	if err := w.client.SendAppState(ctx, appstate.BuildSettingPushName(name)); err != nil {
		return true, nil
	}
	return false, nil
}

func (w *whatsmeowClient) SetProfilePicture(ctx context.Context, jpeg []byte) error {
	if _, err := w.client.SetGroupPhoto(ctx, types.JID{}, jpeg); err != nil {
		return fmt.Errorf("picture: %w", err)
	}
	return nil
}

func (w *whatsmeowClient) RemoveProfilePicture(ctx context.Context) error {
	if _, err := w.client.SetGroupPhoto(ctx, types.JID{}, nil); err != nil {
		return fmt.Errorf("remove profile picture: %w", err)
	}
	return nil
}
