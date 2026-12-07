package model

import (
	"fmt"
	"strings"
)

// JID represents a parsed WhatsApp JID.
type JID struct {
	User   string
	Server string
}

// String returns the canonical user@server JID representation.
func (j JID) String() string {
	if j.User == "" {
		return j.Server
	}
	return j.User + "@" + j.Server
}

// ParseJID parses either a full JID (e.g. "628111111111@s.whatsapp.net", "123@g.us")
// or a phone number (e.g. "+62 811-111-111" -> "628111111111@s.whatsapp.net").
func ParseJID(raw string) (JID, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return JID{}, &InvalidJIDError{Raw: raw}
	}
	if strings.Contains(trimmed, "@") {
		parts := strings.Split(trimmed, "@")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return JID{}, &InvalidJIDError{Raw: trimmed}
		}
		if strings.ContainsAny(parts[0], " \t\r\n") || strings.ContainsAny(parts[1], " \t\r\n") {
			return JID{}, &InvalidJIDError{Raw: trimmed}
		}
		// Strip optional :device suffix from AD JIDs if present when normalizing user part?
		// Keep full user part as provided (e.g. 628111:0@s.whatsapp.net -> valid JID).
		return JID{User: parts[0], Server: parts[1]}, nil
	}

	var digits strings.Builder
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		if c >= '0' && c <= '9' {
			digits.WriteByte(c)
		}
	}
	if digits.Len() == 0 {
		return JID{}, &InvalidJIDError{Raw: trimmed}
	}
	return JID{User: digits.String(), Server: "s.whatsapp.net"}, nil
}

// NormalizePhoneDigits extracts ASCII digits from a phone number string.
func NormalizePhoneDigits(raw string) string {
	var b strings.Builder
	for i := 0; i < len(raw); i++ {
		if raw[i] >= '0' && raw[i] <= '9' {
			b.WriteByte(raw[i])
		}
	}
	return b.String()
}

// IsDirectChat reports whether a JID is a 1:1 direct chat (@s.whatsapp.net or @lid).
func IsDirectChat(jid string) bool {
	return strings.HasSuffix(jid, "@s.whatsapp.net") || strings.HasSuffix(jid, "@lid")
}

// FormatJIDError formats an invalid JID message.
func FormatJIDError(raw string) string {
	return fmt.Sprintf("Invalid JID: %s", raw)
}
