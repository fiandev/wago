package model

// ParticipantRole represents a member's role within a WhatsApp group.
type ParticipantRole string

const (
	ParticipantRoleMember     ParticipantRole = "member"
	ParticipantRoleAdmin      ParticipantRole = "admin"
	ParticipantRoleSuperAdmin ParticipantRole = "super_admin"
)

// GroupParticipant matches the OpenAPI GroupParticipant schema.
type GroupParticipant struct {
	JID         string          `json:"jid"`
	PhoneNumber *string         `json:"phone_number"`
	Role        ParticipantRole `json:"role" enum:"member,admin,super_admin"`
}

// GroupInfo matches the OpenAPI GroupInfo schema.
type GroupInfo struct {
	JID            string             `json:"jid"`
	Subject        string             `json:"subject"`
	Participants   []GroupParticipant `json:"participants"`
	AddressingMode string             `json:"addressing_mode"`
}

// GroupListResponse matches the OpenAPI GroupListResponse schema.
type GroupListResponse struct {
	Groups []GroupInfo `json:"groups"`
	Total  int         `json:"total" minimum:"0"`
}

// GroupInfoCached matches the OpenAPI GroupInfoCached schema.
type GroupInfoCached struct {
	Participants        []GroupParticipant `json:"participants"`
	AddressingMode      string             `json:"addressing_mode"`
	Subject             *string            `json:"subject"`
	Description         *string            `json:"description"`
	Creator             *string            `json:"creator"`
	CreationTime        *int64             `json:"creation_time" minimum:"0"`
	IsAnnounce          bool               `json:"is_announce"`
	IsLocked            bool               `json:"is_locked"`
	EphemeralExpiration *int32             `json:"ephemeral_expiration" minimum:"0"`
	MembershipApproval  bool               `json:"membership_approval"`
}

// CreateGroupParams holds normalized parameters for creating a WhatsApp group.
type CreateGroupParams struct {
	Name                   string
	Participants           []string
	MembershipApprovalMode *string
	MemberAddMode          *string
	MemberLinkMode         *string
}

// CreateGroupResponse matches the OpenAPI CreateGroupResponse schema.
type CreateGroupResponse struct {
	GroupJID string `json:"group_jid"`
}

// ParticipantChangeResult matches the OpenAPI ParticipantChangeResult schema.
type ParticipantChangeResult struct {
	JID    string `json:"jid"`
	Status string `json:"status"`
}

// ParticipantsResponse matches the OpenAPI ParticipantsResponse schema.
type ParticipantsResponse struct {
	Results []ParticipantChangeResult `json:"results"`
}

// InviteLinkResponse matches the OpenAPI InviteLinkResponse schema.
type InviteLinkResponse struct {
	InviteLink string `json:"invite_link"`
}

// SetGroupSettingsParams holds optional group setting updates.
type SetGroupSettingsParams struct {
	MembershipApprovalMode *string
	MemberAddMode          *string
	MemberLinkMode         *string
	Announce               *bool
	Locked                 *bool
}

// JoinGroupResponse matches the OpenAPI JoinGroupResponse schema.
type JoinGroupResponse struct {
	GroupJID        string `json:"group_jid"`
	PendingApproval bool   `json:"pending_approval"`
}

// InviteInfoResponse matches the OpenAPI InviteInfoResponse schema.
type InviteInfoResponse struct {
	GroupJID     string  `json:"group_jid"`
	Subject      *string `json:"subject"`
	Participants int     `json:"participants" minimum:"0"`
	Creator      *string `json:"creator"`
	CreatedAt    *int64  `json:"created_at" minimum:"0"`
}

// CommunitySummary matches the OpenAPI CommunitySummary schema.
type CommunitySummary struct {
	JID          string  `json:"jid"`
	Name         string  `json:"name"`
	Description  *string `json:"description"`
	Participants int     `json:"participants" minimum:"0"`
}

// CommunityListResponse matches the OpenAPI CommunityListResponse schema.
type CommunityListResponse struct {
	Communities []CommunitySummary `json:"communities"`
}

// CommunitySubgroupItem matches the OpenAPI CommunitySubgroupItem schema.
type CommunitySubgroupItem struct {
	JID          string  `json:"jid"`
	Subject      string  `json:"subject"`
	Participants *uint32 `json:"participants" minimum:"0"`
	Announcement bool    `json:"announcement"`
	GeneralChat  bool    `json:"general_chat"`
}

// CommunitySubgroupsResponse matches the OpenAPI CommunitySubgroupsResponse schema.
type CommunitySubgroupsResponse struct {
	Subgroups []CommunitySubgroupItem `json:"subgroups"`
}

// CreateCommunityResponse matches the OpenAPI CreateCommunityResponse schema.
type CreateCommunityResponse struct {
	JID string `json:"jid"`
}
