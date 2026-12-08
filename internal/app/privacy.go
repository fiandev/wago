package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/wa"
)

// GetPrivacySettings fetches the account's current privacy settings.
func (a *App) GetPrivacySettings(ctx context.Context, sessionID string) ([]model.PrivacySettingItem, error) {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	pc, err := featureClient[wa.PrivacyClient](c, "privacy")
	if err != nil {
		return nil, err
	}
	items, err := pc.GetPrivacySettings(ctx)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []model.PrivacySettingItem{}
	}
	return items, nil
}

// SetPrivacySetting validates and updates one privacy category on the connected session.
func (a *App) SetPrivacySetting(ctx context.Context, sessionID, rawCategory, rawValue string) error {
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	pc, err := featureClient[wa.PrivacyClient](c, "privacy")
	if err != nil {
		return err
	}
	cat, ok := parsePrivacyCategory(rawCategory)
	if !ok {
		return &model.BadRequestError{Message: fmt.Sprintf("unknown privacy category %s", rawCategory)}
	}
	val, ok := parsePrivacyValue(rawValue)
	if !ok || !isValidPrivacyValue(cat, val) {
		return &model.BadRequestError{Message: fmt.Sprintf("%s is not a valid value for %s", rawValue, rawCategory)}
	}
	return pc.SetPrivacySetting(ctx, cat, val)
}

// SetDefaultDisappearing sets the default disappearing-message timer for new chats.
func (a *App) SetDefaultDisappearing(ctx context.Context, sessionID string, seconds int32) error {
	if seconds < 0 {
		return &model.BadRequestError{Message: "seconds must be non-negative"}
	}
	_, c, err := a.connectedSession(ctx, sessionID)
	if err != nil {
		return err
	}
	pc, err := featureClient[wa.PrivacyClient](c, "privacy")
	if err != nil {
		return err
	}
	return pc.SetDefaultDisappearing(ctx, uint32(seconds))
}

func parsePrivacyCategory(raw string) (string, bool) {
	norm := strings.NewReplacer("_", "", "-", "").Replace(strings.ToLower(strings.TrimSpace(raw)))
	switch norm {
	case "last", "lastseen":
		return "last", true
	case "online":
		return "online", true
	case "profile", "profilephoto":
		return "profile", true
	case "status", "about":
		return "status", true
	case "groupadd", "groups":
		return "groupadd", true
	case "readreceipts":
		return "readreceipts", true
	case "calladd", "calls":
		return "calladd", true
	case "messages":
		return "messages", true
	default:
		return "", false
	}
}

func parsePrivacyValue(raw string) (string, bool) {
	norm := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(raw)), "-", "_")
	switch norm {
	case "all", "everyone":
		return "all", true
	case "contacts":
		return "contacts", true
	case "none", "nobody":
		return "none", true
	case "contact_blacklist", "contacts_except":
		return "contact_blacklist", true
	case "match_last_seen":
		return "match_last_seen", true
	case "known":
		return "known", true
	default:
		return "", false
	}
}

func isValidPrivacyValue(category, value string) bool {
	switch category {
	case "last", "profile", "status", "groupadd":
		return value == "all" || value == "contacts" || value == "contact_blacklist" || value == "none"
	case "readreceipts":
		return value == "all" || value == "none"
	case "online":
		return value == "all" || value == "match_last_seen"
	case "calladd":
		return value == "all" || value == "known" || value == "contacts"
	case "messages":
		return value == "all" || value == "contacts"
	default:
		return false
	}
}
