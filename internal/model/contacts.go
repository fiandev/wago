package model

// StoredContact represents a cached contact row returned by list_contacts.
type StoredContact struct {
	JID          string  `json:"jid"`
	Phone        *string `json:"phone"`
	LIDJID       *string `json:"lid_jid"`
	FullName     *string `json:"full_name"`
	FirstName    *string `json:"first_name"`
	PushName     *string `json:"push_name"`
	BusinessName *string `json:"business_name"`
	Source       string  `json:"source"`
	UpdatedAt    *string `json:"updated_at"`
}

// StoredContactListResponse matches the OpenAPI StoredContactListResponse schema.
type StoredContactListResponse struct {
	Contacts []StoredContact `json:"contacts"`
	Total    uint64          `json:"total" minimum:"0"`
	Limit    uint32          `json:"limit" minimum:"0"`
	Offset   uint32          `json:"offset" minimum:"0"`
}

// ContactUpsert holds fields to insert or update in the gateway contacts table.
type ContactUpsert struct {
	SessionID    string
	JID          string
	Phone        *string
	LIDJID       *string
	FullName     *string
	FirstName    *string
	PushName     *string
	BusinessName *string
	Source       string
}

// WhatsAppCheckResult matches the OpenAPI WhatsAppCheckResult schema.
type WhatsAppCheckResult struct {
	Phone        string  `json:"phone"`
	JID          *string `json:"jid"`
	IsRegistered bool    `json:"is_registered"`
}

// ContactInfo matches the OpenAPI ContactInfo schema.
type ContactInfo struct {
	JID          string  `json:"jid"`
	LID          *string `json:"lid"`
	IsRegistered bool    `json:"is_registered"`
	IsBusiness   bool    `json:"is_business"`
	Status       *string `json:"status"`
	PictureID    *string `json:"picture_id"`
}

// UserInfo matches the OpenAPI UserInfo schema.
type UserInfo struct {
	JID        string  `json:"jid"`
	LID        *string `json:"lid"`
	Status     *string `json:"status"`
	IsBusiness bool    `json:"is_business"`
	PictureID  *string `json:"picture_id"`
}

// ProfilePictureInfo matches the OpenAPI ProfilePictureResponse schema.
type ProfilePictureInfo struct {
	URL        *string `json:"url"`
	DirectPath *string `json:"direct_path"`
	PictureID  *string `json:"picture_id"`
}

// LidPnEntry matches the OpenAPI LidPnEntryResponse schema.
type LidPnEntry struct {
	LID            string `json:"lid"`
	PhoneNumber    string `json:"phone_number"`
	CreatedAt      int64  `json:"created_at"`
	LearningSource string `json:"learning_source"`
}

// SaveContactInput carries fields for saving or renaming a contact.
type SaveContactInput struct {
	FullName                 *string `json:"full_name"`
	FirstName                *string `json:"first_name"`
	SaveOnPrimaryAddressbook bool    `json:"save_on_primary_addressbook,omitempty"`
}

// PresenceStatus identifies the account's online presence state.
type PresenceStatus string

const (
	PresenceAvailable   PresenceStatus = "available"
	PresenceUnavailable PresenceStatus = "unavailable"
)

// PrivacySettingItem matches the OpenAPI PrivacySettingItem schema.
type PrivacySettingItem struct {
	Category string `json:"category"`
	Value    string `json:"value"`
}

// ProfileInfo matches the OpenAPI ProfileResponse schema.
type ProfileInfo struct {
	JID         *string `json:"jid"`
	LID         *string `json:"lid"`
	PhoneNumber *string `json:"phone_number"`
	Name        string  `json:"name"`
	About       *string `json:"about"`
	PictureURL  *string `json:"picture_url"`
}

// UpdateProfileInput carries optional profile fields to update.
type UpdateProfileInput struct {
	Name       *string    `json:"name"`
	About      *string    `json:"about"`
	AboutEmoji *string    `json:"about_emoji"`
	Picture    *MediaData `json:"picture"`
}
