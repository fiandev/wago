package wa

import (
	"context"
	"fmt"
	"time"

	"go.mau.fi/whatsmeow/types"

	"github.com/fiandev/wago/internal/model"
)

// PrivacyClient exposes WhatsApp Web privacy settings and default disappearing timer operations.
type PrivacyClient interface {
	GetPrivacySettings(ctx context.Context) ([]model.PrivacySettingItem, error)
	SetPrivacySetting(ctx context.Context, category, value string) error
	SetDefaultDisappearing(ctx context.Context, seconds uint32) error
}

var _ PrivacyClient = (*whatsmeowClient)(nil)

func (w *whatsmeowClient) GetPrivacySettings(ctx context.Context) ([]model.PrivacySettingItem, error) {
	s, err := w.client.TryFetchPrivacySettings(ctx, true)
	if err != nil {
		return nil, fmt.Errorf("fetch privacy settings: %w", err)
	}
	if s == nil {
		return []model.PrivacySettingItem{}, nil
	}
	entries := []struct {
		category string
		val      types.PrivacySetting
	}{
		{"Last", s.LastSeen},
		{"Online", s.Online},
		{"Profile", s.Profile},
		{"Status", s.Status},
		{"GroupAdd", s.GroupAdd},
		{"ReadReceipts", s.ReadReceipts},
		{"CallAdd", s.CallAdd},
		{"Messages", s.Messages},
		{"DefenseMode", s.Defense},
		{"Stickers", s.Stickers},
	}
	out := make([]model.PrivacySettingItem, 0, len(entries))
	for _, e := range entries {
		if e.val == "" {
			continue
		}
		out = append(out, model.PrivacySettingItem{
			Category: e.category,
			Value:    formatPrivacyValue(e.val),
		})
	}
	return out, nil
}

func formatPrivacyValue(v types.PrivacySetting) string {
	switch v {
	case types.PrivacySettingAll:
		return "All"
	case types.PrivacySettingContacts:
		return "Contacts"
	case types.PrivacySettingNone:
		return "None"
	case types.PrivacySettingContactBlacklist:
		return "ContactBlacklist"
	case types.PrivacySettingMatchLastSeen:
		return "MatchLastSeen"
	case types.PrivacySettingKnown:
		return "Known"
	case types.PrivacySettingOff:
		return "Off"
	case types.PrivacySettingOnStandard:
		return "OnStandard"
	case types.PrivacySettingContactAllowlist:
		return "ContactAllowlist"
	default:
		return string(v)
	}
}

func (w *whatsmeowClient) SetPrivacySetting(ctx context.Context, category, value string) error {
	if _, err := w.client.SetPrivacySetting(ctx, types.PrivacySettingType(category), types.PrivacySetting(value)); err != nil {
		return fmt.Errorf("set privacy setting: %w", err)
	}
	return nil
}

func (w *whatsmeowClient) SetDefaultDisappearing(ctx context.Context, seconds uint32) error {
	if err := w.client.SetDefaultDisappearingTimer(ctx, time.Duration(seconds)*time.Second); err != nil {
		return fmt.Errorf("set default disappearing: %w", err)
	}
	return nil
}
