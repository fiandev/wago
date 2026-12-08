package httpapi

import (
	"context"
	"fmt"
	"strings"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/wa"
)

var (
	_ wa.ContactsClient = (*fakeClient)(nil)
	_ wa.PresenceClient = (*fakeClient)(nil)
	_ wa.PrivacyClient  = (*fakeClient)(nil)
	_ wa.ProfileClient  = (*fakeClient)(nil)
)

func (f *fakeClient) CheckOnWhatsApp(_ context.Context, phones []string) ([]model.WhatsAppCheckResult, error) {
	f.record("CheckOnWhatsApp|" + strings.Join(phones, ","))
	if f.sendErr != nil {
		return nil, f.sendErr
	}
	if v, ok := f.getExt("check_results").([]model.WhatsAppCheckResult); ok {
		return v, nil
	}
	out := make([]model.WhatsAppCheckResult, 0, len(phones))
	for _, p := range phones {
		digits := model.NormalizePhoneDigits(p)
		jid := digits + "@s.whatsapp.net"
		out = append(out, model.WhatsAppCheckResult{
			Phone:        digits,
			JID:          &jid,
			IsRegistered: true,
		})
	}
	return out, nil
}

func (f *fakeClient) GetUserInfo(_ context.Context, jids []string) ([]model.UserInfo, error) {
	f.record("GetUserInfo|" + strings.Join(jids, ","))
	if f.sendErr != nil {
		return nil, f.sendErr
	}
	if v, ok := f.getExt("user_info").([]model.UserInfo); ok {
		return v, nil
	}
	out := make([]model.UserInfo, 0, len(jids))
	for _, j := range jids {
		lid := "100000000000001@lid"
		status := "Available"
		picID := "pic-1"
		out = append(out, model.UserInfo{
			JID:        j,
			LID:        &lid,
			Status:     &status,
			IsBusiness: false,
			PictureID:  &picID,
		})
	}
	return out, nil
}

func (f *fakeClient) SaveContact(_ context.Context, jid string, in model.SaveContactInput) error {
	var full, first string
	if in.FullName != nil {
		full = *in.FullName
	}
	if in.FirstName != nil {
		first = *in.FirstName
	}
	f.record(fmt.Sprintf("SaveContact|%s|%s|%s|%v", jid, full, first, in.SaveOnPrimaryAddressbook))
	return f.sendErr
}

func (f *fakeClient) ResolveLIDEntry(_ context.Context, jid string) (*model.LidPnEntry, error) {
	f.record("ResolveLIDEntry|" + jid)
	if f.sendErr != nil {
		return nil, f.sendErr
	}
	if m, ok := f.getExt("lid_entries").(map[string]model.LidPnEntry); ok {
		if entry, exists := m[jid]; exists {
			e := entry
			return &e, nil
		}
	}
	return nil, nil
}

func (f *fakeClient) GetProfilePicture(_ context.Context, jid string) (model.ProfilePictureInfo, error) {
	f.record("GetProfilePicture|" + jid)
	if f.sendErr != nil {
		return model.ProfilePictureInfo{}, f.sendErr
	}
	if v, ok := f.getExt("profile_picture").(model.ProfilePictureInfo); ok {
		return v, nil
	}
	u := "https://pps.whatsapp.net/v/fake.jpg"
	dp := "/v/fake.jpg"
	id := "123456"
	return model.ProfilePictureInfo{URL: &u, DirectPath: &dp, PictureID: &id}, nil
}

func (f *fakeClient) SetPresence(_ context.Context, status model.PresenceStatus) error {
	f.record("SetPresence|" + string(status))
	return f.sendErr
}

func (f *fakeClient) SubscribePresence(_ context.Context, jid string) error {
	f.record("SubscribePresence|" + jid)
	return f.sendErr
}

func (f *fakeClient) GetPrivacySettings(_ context.Context) ([]model.PrivacySettingItem, error) {
	f.record("GetPrivacySettings")
	if f.sendErr != nil {
		return nil, f.sendErr
	}
	if v, ok := f.getExt("privacy_settings").([]model.PrivacySettingItem); ok {
		return v, nil
	}
	return []model.PrivacySettingItem{
		{Category: "Last", Value: "Contacts"},
		{Category: "ReadReceipts", Value: "All"},
	}, nil
}

func (f *fakeClient) SetPrivacySetting(_ context.Context, category, value string) error {
	f.record("SetPrivacySetting|" + category + "|" + value)
	return f.sendErr
}

func (f *fakeClient) SetDefaultDisappearing(_ context.Context, seconds uint32) error {
	f.record(fmt.Sprintf("SetDefaultDisappearing|%d", seconds))
	return f.sendErr
}

func (f *fakeClient) GetProfile(_ context.Context) (model.ProfileInfo, error) {
	f.record("GetProfile")
	if f.sendErr != nil {
		return model.ProfileInfo{}, f.sendErr
	}
	info := f.DeviceInfo()
	about := "Support Desk"
	pic := "https://pps.whatsapp.net/v/own.jpg"
	name := f.pushName
	if name == "" && info.PushName != nil {
		name = *info.PushName
	}
	var phonePtr *string
	if f.phone != "" {
		p := f.phone
		phonePtr = &p
	}
	return model.ProfileInfo{
		JID:         info.PhoneNumber,
		LID:         info.LID,
		PhoneNumber: phonePtr,
		Name:        name,
		About:       &about,
		PictureURL:  &pic,
	}, nil
}

func (f *fakeClient) SetAbout(_ context.Context, about string, emoji *string) error {
	em := ""
	if emoji != nil {
		em = *emoji
	}
	f.record("SetAbout|" + about + "|" + em)
	return f.sendErr
}

func (f *fakeClient) SetPushName(_ context.Context, name string) (bool, error) {
	f.record("SetPushName|" + name)
	if f.sendErr != nil {
		return false, f.sendErr
	}
	f.mu.Lock()
	f.pushName = name
	f.mu.Unlock()
	return false, nil
}

func (f *fakeClient) SetProfilePicture(_ context.Context, jpeg []byte) error {
	f.record(fmt.Sprintf("SetProfilePicture|%d", len(jpeg)))
	f.setExt("last_profile_jpeg", jpeg)
	return f.sendErr
}

func (f *fakeClient) RemoveProfilePicture(_ context.Context) error {
	f.record("RemoveProfilePicture")
	return f.sendErr
}
