package cloud

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestVerifyMetaSignature(t *testing.T) {
	const secret = "app-secret"
	body := []byte(`{"object":"whatsapp_business_account"}`)
	good := SignMetaPayload(secret, body)

	tests := []struct {
		name    string
		secret  string
		body    []byte
		header  string
		wantErr bool
	}{
		{name: "valid", secret: secret, body: body, header: good},
		{name: "wrong secret", secret: "other", body: body, header: good, wantErr: true},
		{name: "tampered body", secret: secret, body: []byte(`{"object":"tampered"}`), header: good, wantErr: true},
		{name: "missing header", secret: secret, body: body, header: "", wantErr: true},
		{name: "wrong scheme", secret: secret, body: body, header: "sha1=deadbeef", wantErr: true},
		{name: "bad hex", secret: secret, body: body, header: "sha256=zzzz", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := VerifyMetaSignature(tc.secret, tc.body, tc.header)
			if tc.wantErr && err == nil {
				t.Fatal("expected an error")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.wantErr && tc.name == "missing header" && !errors.Is(err, ErrMetaSignature) {
				t.Fatalf("error = %v, want ErrMetaSignature", err)
			}
		})
	}
}

func TestVerifyMetaChallenge(t *testing.T) {
	str := func(v string) *string { return &v }
	tests := []struct {
		name      string
		mode      *string
		token     *string
		challenge *string
		want      string
		ok        bool
	}{
		{name: "matching", mode: str("subscribe"), token: str("tok"), challenge: str("chal"), want: "chal", ok: true},
		{name: "wrong token", mode: str("subscribe"), token: str("nope"), challenge: str("chal")},
		{name: "wrong mode", mode: str("unsubscribe"), token: str("tok"), challenge: str("chal")},
		{name: "missing mode", token: str("tok"), challenge: str("chal")},
		{name: "missing challenge", mode: str("subscribe"), token: str("tok")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := VerifyMetaChallenge("tok", tc.mode, tc.token, tc.challenge)
			if ok != tc.ok || got != tc.want {
				t.Fatalf("VerifyMetaChallenge = (%q, %v), want (%q, %v)", got, ok, tc.want, tc.ok)
			}
		})
	}
}

// realMetaInboundText is a trimmed copy of Meta's documented inbound text
// message delivery (it keeps the fields the normalizer reads).
const realMetaInboundText = `{
  "object": "whatsapp_business_account",
  "entry": [{
    "id": "102290129340398",
    "changes": [{
      "value": {
        "messaging_product": "whatsapp",
        "metadata": {
          "display_phone_number": "15550783881",
          "phone_number_id": "106540352242922"
        },
        "contacts": [{
          "profile": {"name": "Sheena Nelson"},
          "wa_id": "16505551234"
        }],
        "messages": [{
          "from": "16505551234",
          "id": "wamid.HBgLMTY1MDM4Nzk0MzkVAgASGBQzQTRBNjU5OUFFRTAzODEwMTQ0RQA=",
          "timestamp": "1749416384",
          "type": "text",
          "text": {"body": "Does it come in another color?"},
          "context": {
            "from": "15550783881",
            "id": "wamid.HBgLMTU1NTA3ODM4ODEVAgASGBQzQUVGRjM0N0QyNkExMTEwRQA="
          }
        }]
      },
      "field": "messages"
    }]
  }]
}`

func TestNormalizeMessagesRealFixture(t *testing.T) {
	events, err := NormalizeMessages([]byte(realMetaInboundText))
	if err != nil {
		t.Fatalf("NormalizeMessages: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	e := events[0]
	if e.From != "16505551234" || e.FromPhone != "16505551234" {
		t.Errorf("from = %q / %q", e.From, e.FromPhone)
	}
	if e.Chat != "106540352242922" {
		t.Errorf("chat = %q", e.Chat)
	}
	if e.ChatPhone == nil || *e.ChatPhone != "15550783881" {
		t.Errorf("chat_phone = %v", e.ChatPhone)
	}
	if e.MessageID != "wamid.HBgLMTY1MDM4Nzk0MzkVAgASGBQzQTRBNjU5OUFFRTAzODEwMTQ0RQA=" {
		t.Errorf("message_id = %q", e.MessageID)
	}
	if e.Timestamp != 1749416384 {
		t.Errorf("timestamp = %d", e.Timestamp)
	}
	if e.MediaType != nil {
		t.Errorf("media_type should be nil")
	}
	if e.MessageType != "text" || e.Type != "text" {
		t.Errorf("type = %q / %q", e.Type, e.MessageType)
	}
	if e.Text == nil || *e.Text != "Does it come in another color?" {
		t.Errorf("text = %v", e.Text)
	}
	if e.PushName == nil || *e.PushName != "Sheena Nelson" {
		t.Errorf("push_name = %v", e.PushName)
	}
	if e.IsFromMe || e.IsGroup {
		t.Errorf("is_from_me/is_group = %v/%v", e.IsFromMe, e.IsGroup)
	}
	if e.Participant != "16505551234" {
		t.Errorf("participant = %q", e.Participant)
	}
	if e.QuotedMessageID == nil || *e.QuotedMessageID != "wamid.HBgLMTU1NTA3ODM4ODEVAgASGBQzQUVGRjM0N0QyNkExMTEwRQA=" {
		t.Errorf("quoted_message_id = %v", e.QuotedMessageID)
	}
	if e.QuotedSenderJID == nil || *e.QuotedSenderJID != "15550783881" {
		t.Errorf("quoted_sender_jid = %v", e.QuotedSenderJID)
	}
	if e.DedupeKey() != "106540352242922|wamid.HBgLMTY1MDM4Nzk0MzkVAgASGBQzQTRBNjU5OUFFRTAzODEwMTQ0RQA=" {
		t.Errorf("dedupe key = %q", e.DedupeKey())
	}

	// The serialized shape must keep the Rust field set, including the
	// Cloud-only nulls.
	raw, err := json.Marshal(e)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, key := range []string{"interactive", "flow_response", "order", "referred_product", "media", "location", "verified_name", "media_type"} {
		if v, ok := m[key]; !ok || v != nil {
			t.Errorf("field %q = %v (present=%v), want null", key, v, ok)
		}
	}
}

func TestNormalizeMessagesMediaAndFlow(t *testing.T) {
	payload := []byte(`{"entry":[{"changes":[{"value":{
		"metadata":{"phone_number_id":"pn-1"},
		"messages":[{
			"from":"1","id":"wamid.MEDIA","timestamp":"1700000000","type":"image",
			"image":{"id":"media-1","mime_type":"image/jpeg","caption":"look"}
		},{
			"from":"2","id":"wamid.FLOW","timestamp":"1700000001","type":"interactive",
			"interactive":{"type":"nfm_reply","nfm_reply":{"response_json":"{\"flow_token\":\"tok\"}"}}
		}]
	}}]}]}`)
	events, err := NormalizeMessages(payload)
	if err != nil {
		t.Fatalf("NormalizeMessages: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("got %d events, want 2", len(events))
	}
	if events[0].Media == nil || events[0].Caption == nil || *events[0].Caption != "look" {
		t.Errorf("media = %s caption = %v", events[0].Media, events[0].Caption)
	}
	if events[1].Interactive == nil || events[1].FlowResponse == nil {
		t.Errorf("interactive = %s flow = %s", events[1].Interactive, events[1].FlowResponse)
	}
}

func TestNormalizeStatuses(t *testing.T) {
	payload := []byte(`{"entry":[{"changes":[{"value":{
		"metadata":{"phone_number_id":"106540"},
		"statuses":[{
			"id":"wamid.X","recipient_id":"6281","status":"delivered","timestamp":"1700000000",
			"conversation":{"id":"c1"},"pricing":{"billable":true,"category":"utility"}
		},{
			"id":"wamid.F","from":"6281","status":"failed","timestamp":"1700000001",
			"errors":[{"code":131047,"title":"Re-engagement message"}]
		}]
	}}]}]}`)
	statuses, err := NormalizeStatuses(payload)
	if err != nil {
		t.Fatalf("NormalizeStatuses: %v", err)
	}
	if len(statuses) != 2 {
		t.Fatalf("got %d statuses, want 2", len(statuses))
	}
	if statuses[0].Provider != "whatsapp_cloud" || statuses[0].Chat != "106540" {
		t.Errorf("provider/chat = %q/%q", statuses[0].Provider, statuses[0].Chat)
	}
	if rawString(statuses[0].MessageID) != "wamid.X" || rawString(statuses[0].Status) != "delivered" {
		t.Errorf("message/status = %s/%s", statuses[0].MessageID, statuses[0].Status)
	}
	if statuses[0].Timestamp == nil || *statuses[0].Timestamp != 1700000000 {
		t.Errorf("timestamp = %v", statuses[0].Timestamp)
	}
	if statuses[0].Conversation == nil || statuses[0].Pricing == nil {
		t.Errorf("conversation/pricing missing")
	}
	if rawString(statuses[1].Recipient) != "6281" || statuses[1].Errors == nil {
		t.Errorf("recipient/errors = %s/%s", statuses[1].Recipient, statuses[1].Errors)
	}
}

func TestNormalizeInvalidPayload(t *testing.T) {
	if _, _, err := NormalizePayload([]byte("not json")); err == nil {
		t.Fatal("expected parse error")
	}
	messages, statuses, err := NormalizePayload([]byte(`{}`))
	if err != nil {
		t.Fatalf("empty payload: %v", err)
	}
	if len(messages) != 0 || len(statuses) != 0 {
		t.Fatalf("empty payload produced %d/%d events", len(messages), len(statuses))
	}
}
