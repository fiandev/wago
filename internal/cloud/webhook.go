package cloud

// Meta webhook contract helpers: the GET verification handshake, the
// X-Hub-Signature-256 HMAC check, and payload normalization.
//
// Meta signs every POST delivery with
// `X-Hub-Signature-256: sha256=<hex>` over the raw request body keyed by the
// app secret. There is no timestamp component and no replay window of its own,
// unlike waxum's outbound `X-Webhook-Signature` scheme. This file mirrors
// src/cloud/webhook.rs in the Rust baseline so a webhook consumer sees the same
// normalized `message`/`receipt` event shapes regardless of provider.

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ErrMetaSignature is returned by VerifyMetaSignature when the header is
// missing, malformed, or does not match the body. Callers respond 401.
var ErrMetaSignature = errors.New("invalid Meta webhook signature")

// SignMetaPayload returns "sha256=<hex>" for rawBody keyed by appSecret.
// It exists for tests and for symmetry with VerifyMetaSignature; Meta itself
// computes the signature on its side.
func SignMetaPayload(appSecret string, rawBody []byte) string {
	mac := hmac.New(sha256.New, []byte(appSecret))
	_, _ = mac.Write(rawBody)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// VerifyMetaSignature validates Meta's X-Hub-Signature-256 header against the
// raw request body. The comparison is constant time (hmac.Equal). header is the
// full header value, e.g. "sha256=abcd...".
func VerifyMetaSignature(appSecret string, rawBody []byte, header string) error {
	header = strings.TrimSpace(header)
	if header == "" {
		return fmt.Errorf("%w: missing X-Hub-Signature-256", ErrMetaSignature)
	}
	const prefix = "sha256="
	if !strings.HasPrefix(header, prefix) {
		return fmt.Errorf("%w: unsupported signature scheme", ErrMetaSignature)
	}
	provided, err := hex.DecodeString(strings.TrimPrefix(header, prefix))
	if err != nil {
		return fmt.Errorf("%w: malformed hex", ErrMetaSignature)
	}

	mac := hmac.New(sha256.New, []byte(appSecret))
	_, _ = mac.Write(rawBody)
	if !hmac.Equal(mac.Sum(nil), provided) {
		return ErrMetaSignature
	}
	return nil
}

// VerifyMetaChallenge answers Meta's GET handshake: it returns hub.challenge
// when hub.mode is "subscribe" and hub.verify_token matches the stored token
// (constant-time compare). The bool is false when the caller must answer 403.
//
// Pointers distinguish "parameter absent" from "parameter present but empty",
// matching the Rust Option<&str> signature exactly.
func VerifyMetaChallenge(verifyToken string, mode, token, challenge *string) (string, bool) {
	if mode == nil || *mode != "subscribe" {
		return "", false
	}
	if token == nil || challenge == nil {
		return "", false
	}
	if subtle.ConstantTimeCompare([]byte(*token), []byte(verifyToken)) != 1 {
		return "", false
	}
	return *challenge, true
}

// InboundMessage is one normalized inbound WhatsApp Cloud message. Its JSON
// shape mirrors the `message` event `data` object produced for whatsapp_web
// sessions (src/cloud/webhook.rs::normalize_one_message), plus the Cloud-only
// `interactive`, `flow_response`, `order` and `referred_product` fields.
type InboundMessage struct {
	From            string          `json:"from"`
	FromPhone       string          `json:"from_phone"`
	Chat            string          `json:"chat"`
	ChatPhone       *string         `json:"chat_phone"`
	QuotedMessageID *string         `json:"quoted_message_id"`
	QuotedSenderJID *string         `json:"quoted_sender_jid"`
	ReferredProduct json.RawMessage `json:"referred_product"`
	Order           json.RawMessage `json:"order"`
	MessageID       string          `json:"message_id"`
	Timestamp       int64           `json:"timestamp"`
	IsFromMe        bool            `json:"is_from_me"`
	PushName        *string         `json:"push_name"`
	VerifiedName    *string         `json:"verified_name"`
	Type            string          `json:"type"`
	MediaType       *string         `json:"media_type"`
	MessageType     string          `json:"message_type"`
	Text            *string         `json:"text"`
	Caption         *string         `json:"caption"`
	Media           json.RawMessage `json:"media"`
	Location        json.RawMessage `json:"location"`
	Interactive     json.RawMessage `json:"interactive"`
	FlowResponse    json.RawMessage `json:"flow_response"`
	IsGroup         bool            `json:"is_group"`
	Participant     string          `json:"participant"`
}

// DedupeKey is the per-session recent-ID key used to drop redelivered messages.
func (m InboundMessage) DedupeKey() string { return m.Chat + "|" + m.MessageID }

// StatusUpdate is one normalized Meta status update, emitted as a `receipt`
// event. Each carries structured fields (unlike the whatsapp_web receipt's
// debug string) so a consumer can see a failed send's reason or a payment's
// reference id.
type StatusUpdate struct {
	Provider     string          `json:"provider"`
	Chat         string          `json:"chat"`
	MessageID    json.RawMessage `json:"message_id"`
	Recipient    json.RawMessage `json:"recipient"`
	Status       json.RawMessage `json:"status"`
	Type         json.RawMessage `json:"type"`
	Timestamp    *int64          `json:"timestamp"`
	Errors       json.RawMessage `json:"errors"`
	Conversation json.RawMessage `json:"conversation"`
	Pricing      json.RawMessage `json:"pricing"`
	Payment      json.RawMessage `json:"payment"`
}

// DedupeKey is the per-session recent-ID key used to drop redelivered statuses.
func (s StatusUpdate) DedupeKey() string {
	return s.Chat + "|" + rawString(s.MessageID) + "|" + rawString(s.Status)
}

type cloudWebhookPayload struct {
	Entry []struct {
		Changes []struct {
			Value cloudWebhookValue `json:"value"`
		} `json:"changes"`
	} `json:"entry"`
}

type cloudWebhookValue struct {
	Metadata struct {
		PhoneNumberID      string `json:"phone_number_id"`
		DisplayPhoneNumber string `json:"display_phone_number"`
	} `json:"metadata"`
	Contacts []struct {
		WAID    string `json:"wa_id"`
		Profile struct {
			Name string `json:"name"`
		} `json:"profile"`
	} `json:"contacts"`
	Messages []map[string]json.RawMessage `json:"messages"`
	Statuses []map[string]json.RawMessage `json:"statuses"`
}

// NormalizeMessages parses a Meta webhook delivery and returns one event per
// inbound messages[] entry. Payloads without an entry array yield no events.
func NormalizeMessages(payload []byte) ([]InboundMessage, error) {
	var doc cloudWebhookPayload
	if err := json.Unmarshal(payload, &doc); err != nil {
		return nil, fmt.Errorf("parse Meta webhook payload: %w", err)
	}
	out := make([]InboundMessage, 0)
	for _, entry := range doc.Entry {
		for _, change := range entry.Changes {
			value := change.Value
			contacts := make(map[string]string, len(value.Contacts))
			for _, contact := range value.Contacts {
				contacts[contact.WAID] = contact.Profile.Name
			}
			for _, msg := range value.Messages {
				out = append(out, normalizeMessage(value, msg, contacts))
			}
		}
	}
	return out, nil
}

// NormalizeStatuses parses a Meta webhook delivery and returns one receipt
// event per statuses[] entry.
func NormalizeStatuses(payload []byte) ([]StatusUpdate, error) {
	var doc cloudWebhookPayload
	if err := json.Unmarshal(payload, &doc); err != nil {
		return nil, fmt.Errorf("parse Meta webhook payload: %w", err)
	}
	out := make([]StatusUpdate, 0)
	for _, entry := range doc.Entry {
		for _, change := range entry.Changes {
			value := change.Value
			for _, status := range value.Statuses {
				out = append(out, StatusUpdate{
					Provider:     "whatsapp_cloud",
					Chat:         value.Metadata.PhoneNumberID,
					MessageID:    rawObject(status["id"]),
					Recipient:    firstRawObject(status, "recipient_id", "from"),
					Status:       rawObject(status["status"]),
					Type:         rawObject(status["type"]),
					Timestamp:    rawTimestamp(status["timestamp"]),
					Errors:       rawObject(status["errors"]),
					Conversation: rawObject(status["conversation"]),
					Pricing:      rawObject(status["pricing"]),
					Payment:      rawObject(status["payment"]),
				})
			}
		}
	}
	return out, nil
}

// NormalizePayload parses a delivery once and returns both message and status
// events, in the order a receiver should emit them.
func NormalizePayload(payload []byte) ([]InboundMessage, []StatusUpdate, error) {
	messages, err := NormalizeMessages(payload)
	if err != nil {
		return nil, nil, err
	}
	statuses, err := NormalizeStatuses(payload)
	if err != nil {
		return nil, nil, err
	}
	return messages, statuses, nil
}

func normalizeMessage(value cloudWebhookValue, msg map[string]json.RawMessage, contacts map[string]string) InboundMessage {
	from := rawString(msg["from"])
	msgType := rawString(msg["type"])
	if msgType == "" {
		msgType = "unknown"
	}
	timestamp, ok := parseTimestamp(msg["timestamp"])
	if !ok {
		timestamp = time.Now().UTC().Unix()
	}

	var pushName *string
	if name, ok := contacts[from]; ok && name != "" {
		n := name
		pushName = &n
	}

	var text *string
	if textObj := rawObject(msg["text"]); textObj != nil {
		text = nestedStringPtr(textObj, "body")
	}

	typeObj := rawObject(msg[msgType])
	var caption *string
	if typeObj != nil {
		caption = nestedStringPtr(typeObj, "caption")
	}

	var media json.RawMessage
	switch msgType {
	case "image", "video", "audio", "document", "sticker":
		media = typeObj
	}

	var location json.RawMessage
	if msgType == "location" {
		location = rawObject(msg["location"])
	}

	var interactive json.RawMessage
	var flowResponse json.RawMessage
	if msgType == "interactive" {
		interactive = rawObject(msg["interactive"])
		flowResponse = parseFlowResponse(interactive)
	}

	var order json.RawMessage
	if msgType == "order" {
		order = rawObject(msg["order"])
	}

	contextObj := rawObject(msg["context"])
	var quotedMessageID, quotedSenderJID *string
	var referredProduct json.RawMessage
	if contextObj != nil {
		quotedMessageID = nestedStringPtr(contextObj, "id")
		quotedSenderJID = nestedStringPtr(contextObj, "from")
		referredProduct = nestedObject(contextObj, "referred_product")
	}

	return InboundMessage{
		From:            from,
		FromPhone:       from,
		Chat:            value.Metadata.PhoneNumberID,
		ChatPhone:       stringPtrOrNil(value.Metadata.DisplayPhoneNumber),
		QuotedMessageID: quotedMessageID,
		QuotedSenderJID: quotedSenderJID,
		ReferredProduct: referredProduct,
		Order:           order,
		MessageID:       rawString(msg["id"]),
		Timestamp:       timestamp,
		IsFromMe:        false,
		PushName:        pushName,
		VerifiedName:    nil,
		Type:            msgType,
		MediaType:       nil,
		MessageType:     msgType,
		Text:            text,
		Caption:         caption,
		Media:           media,
		Location:        location,
		Interactive:     interactive,
		FlowResponse:    flowResponse,
		IsGroup:         false,
		Participant:     from,
	}
}

func parseFlowResponse(interactive json.RawMessage) json.RawMessage {
	nfm := nestedObject(interactive, "nfm_reply")
	if nfm == nil {
		return nil
	}
	raw := nestedStringPtr(nfm, "response_json")
	if raw == nil {
		return nil
	}
	var parsed json.RawMessage
	if err := json.Unmarshal([]byte(*raw), &parsed); err != nil {
		return nil
	}
	return rawObject(parsed)
}

func rawObject(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	return raw
}

func firstRawObject(m map[string]json.RawMessage, keys ...string) json.RawMessage {
	for _, key := range keys {
		if raw := rawObject(m[key]); raw != nil {
			return raw
		}
	}
	return nil
}

func rawString(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	return s
}

func rawTimestamp(raw json.RawMessage) *int64 {
	if ts, ok := parseTimestamp(raw); ok {
		return &ts
	}
	return nil
}

func parseTimestamp(raw json.RawMessage) (int64, bool) {
	s := rawString(raw)
	if s == "" {
		return 0, false
	}
	ts, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return ts, true
}

func nestedObject(raw json.RawMessage, key string) json.RawMessage {
	if raw == nil {
		return nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	return rawObject(m[key])
}

func nestedStringPtr(raw json.RawMessage, key string) *string {
	if raw == nil {
		return nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	s := rawString(m[key])
	if s == "" {
		return nil
	}
	return &s
}

func stringPtrOrNil(s string) *string {
	if s == "" {
		return nil
	}
	v := s
	return &v
}
