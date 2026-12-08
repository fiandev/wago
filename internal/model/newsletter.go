package model

// SendNewsletterAdminInviteParams carries parameters for sending a newsletter admin invite message.
type SendNewsletterAdminInviteParams struct {
	NewsletterJID    string
	NewsletterName   string
	Caption          *string
	InviteExpiration *int64
	ReplyTo          *string
}

// SendNewsletterFollowerInviteParams carries parameters for sending a newsletter follower invite message.
type SendNewsletterFollowerInviteParams struct {
	NewsletterJID  string
	NewsletterName string
	Caption        *string
	ReplyTo        *string
}

// SendNewsletterForwardParams carries parameters for forwarding a newsletter post to a chat.
type SendNewsletterForwardParams struct {
	Text            string
	NewsletterJID   string
	ServerMessageID int32
	NewsletterName  *string
	ContentType     *string
}

// CreateNewsletterParams carries parameters for creating a WhatsApp newsletter channel.
type CreateNewsletterParams struct {
	Name        string
	Description string
	Picture     []byte
}

// NewsletterMetadata represents a newsletter's metadata in the API response shape.
type NewsletterMetadata struct {
	JID              string  `json:"jid"`
	Name             string  `json:"name"`
	Description      *string `json:"description"`
	SubscribersCount int     `json:"subscribers_count"`
	Verified         bool    `json:"verified"`
	PictureURL       *string `json:"picture_url"`
	PreviewURL       *string `json:"preview_url"`
	InviteCode       *string `json:"invite_code"`
	Role             *string `json:"role"`
	Muted            bool    `json:"muted"`
	CreatedAt        *int64  `json:"created_at"`
}

// NewsletterAdminProfile represents an admin's public profile within a newsletter.
type NewsletterAdminProfile struct {
	ID                *string `json:"id,omitempty"`
	Name              string  `json:"name"`
	PictureID         *string `json:"picture_id,omitempty"`
	PictureDirectPath *string `json:"picture_direct_path,omitempty"`
}

// NewsletterAdminInfo represents admin-side metadata for a newsletter.
type NewsletterAdminInfo struct {
	AdminCount           *uint32                 `json:"admin_count"`
	AdminProfile         *NewsletterAdminProfile `json:"admin_profile"`
	AdminProfilesEnabled *bool                   `json:"admin_profiles_enabled"`
}

// NewsletterFollower represents a follower entry returned for a newsletter.
type NewsletterFollower struct {
	JID          string                  `json:"jid"`
	PhoneJID     *string                 `json:"phone_jid"`
	DisplayName  *string                 `json:"display_name"`
	Username     *string                 `json:"username"`
	Role         *string                 `json:"role"`
	FollowTime   *uint64                 `json:"follow_time"`
	AdminProfile *NewsletterAdminProfile `json:"admin_profile"`
}

// NewsletterReaction represents a single emoji tally on a newsletter post.
type NewsletterReaction struct {
	Emoji string `json:"emoji"`
	Count uint64 `json:"count"`
}

// NewsletterMessageItem represents one post in a newsletter's history.
type NewsletterMessageItem struct {
	MessageID    string               `json:"message_id"`
	ServerID     uint64               `json:"server_id"`
	Timestamp    uint64               `json:"timestamp"`
	Text         *string              `json:"text"`
	Views        *uint64              `json:"views"`
	Reactions    []NewsletterReaction `json:"reactions"`
	MessageProto *string              `json:"message_proto"`
}

// StatusPostResult represents the response returned after posting a text or image status.
type StatusPostResult struct {
	MessageID  string `json:"message_id"`
	Recipients int    `json:"recipients" minimum:"0"`
}

// ImageStatusPayload carries resolved image bytes and caption for posting an image status.
type ImageStatusPayload struct {
	Data     []byte
	Mimetype string
	Caption  *string
}
