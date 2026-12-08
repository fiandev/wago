package model

import "time"

// ScheduledStatus represents the lifecycle state of a parked scheduled message.
type ScheduledStatus string

const (
	ScheduledPending   ScheduledStatus = "pending"
	ScheduledSending   ScheduledStatus = "sending"
	ScheduledSent      ScheduledStatus = "sent"
	ScheduledFailed    ScheduledStatus = "failed"
	ScheduledCancelled ScheduledStatus = "cancelled"
)

// ParseScheduledStatus converts a stored status string to a ScheduledStatus,
// degrading unknown values to pending so rows are re-examined rather than dropped.
func ParseScheduledStatus(s string) ScheduledStatus {
	switch ScheduledStatus(s) {
	case ScheduledSending:
		return ScheduledSending
	case ScheduledSent:
		return ScheduledSent
	case ScheduledFailed:
		return ScheduledFailed
	case ScheduledCancelled:
		return ScheduledCancelled
	default:
		return ScheduledPending
	}
}

// ScheduledMessage matches the OpenAPI ScheduledMessage schema.
type ScheduledMessage struct {
	ID        string          `json:"id"`
	SessionID string          `json:"session_id"`
	Endpoint  string          `json:"endpoint"`
	Body      map[string]any  `json:"body"`
	SendAt    time.Time       `json:"send_at"`
	Status    ScheduledStatus `json:"status" enum:"pending,sending,sent,failed,cancelled"`
	Error     *string         `json:"error"`
	MessageID *string         `json:"message_id"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
}

// ScheduledListResponse matches the OpenAPI ScheduledListResponse schema.
type ScheduledListResponse struct {
	Messages []ScheduledMessage `json:"messages"`
	Count    int                `json:"count"`
}

// ParseStoredTimestamp parses canonical UTC SQLite/Postgres timestamp strings
// ("2006-01-02 15:04:05", fractional variants, or RFC3339), falling back to Unix epoch.
func ParseStoredTimestamp(s string) time.Time {
	for _, layout := range []string{
		"2006-01-02 15:04:05",
		"2006-01-02 15:04:05.999999999",
		time.RFC3339Nano,
		time.RFC3339,
	} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return t.UTC()
		}
	}
	return time.Unix(0, 0).UTC()
}
