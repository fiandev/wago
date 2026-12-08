package natsbus

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

func TestExtractSessionIDAndEventSubject(t *testing.T) {
	cases := []struct {
		subject string
		want    string
	}{
		{"wa.send.main", "main"},
		{"wa.send.tenant-42", "tenant-42"},
		{"wa.send.", "unknown"},
		{"other.subject", "unknown"},
		{"", "unknown"},
	}
	for _, tc := range cases {
		if got := ExtractSessionID(tc.subject); got != tc.want {
			t.Errorf("ExtractSessionID(%q) = %q, want %q", tc.subject, got, tc.want)
		}
	}

	if got := EventSubject("main", "message"); got != "wa.events.main.message" {
		t.Errorf("EventSubject = %q, want wa.events.main.message", got)
	}
}

func TestConfigLogValueRedactsToken(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	cfg := Config{
		URL:              "nats://127.0.0.1:4222",
		EventsStream:     "WA_EVENTS",
		SendStream:       "WA_SEND",
		EventsMaxAgeDays: 7,
		SendMaxAgeDays:   1,
		Token:            "super-secret-nats-token",
		CredsFile:        "/etc/nats.creds",
	}
	logger.Info("nats config", "cfg", cfg)
	if strings.Contains(buf.String(), "super-secret-nats-token") {
		t.Fatalf("Config LogValue leaked token: %s", buf.String())
	}
}

func TestDecodeOutboundCommandAllTypes(t *testing.T) {
	payloads := []struct {
		name  string
		raw   string
		check func(t *testing.T, cmd *OutboundCommand)
	}{
		{
			name: "text",
			raw:  `{"type":"text","to":"628111","text":"hi","link_preview":true,"request_id":"r1"}`,
			check: func(t *testing.T, c *OutboundCommand) {
				if c.Text != "hi" || c.LinkPreview == nil || !*c.LinkPreview || *c.RequestID != "r1" {
					t.Fatalf("unexpected text cmd: %+v", c)
				}
			},
		},
		{
			name: "image",
			raw:  `{"type":"image","to":"628111","image":{"url":"https://example.com/a.jpg"},"caption":"cap"}`,
			check: func(t *testing.T, c *OutboundCommand) {
				if c.Image == nil || *c.Image.URL != "https://example.com/a.jpg" || *c.Caption != "cap" {
					t.Fatalf("unexpected image cmd: %+v", c)
				}
			},
		},
		{
			name: "video",
			raw:  `{"type":"video","to":"628111","video":{"data":"AAAA","mimetype":"video/mp4"}}`,
		},
		{
			name: "audio",
			raw:  `{"type":"audio","to":"628111","audio":{"data":"AAAA"},"ptt":true}`,
			check: func(t *testing.T, c *OutboundCommand) {
				if !c.PTT {
					t.Fatal("expected ptt=true")
				}
			},
		},
		{
			name: "document",
			raw:  `{"type":"document","to":"628111","document":{"data":"AAAA"},"filename":"doc.pdf"}`,
			check: func(t *testing.T, c *OutboundCommand) {
				if c.Filename != "doc.pdf" {
					t.Fatalf("unexpected filename: %q", c.Filename)
				}
			},
		},
		{
			name: "sticker aliases",
			raw:  `{"type":"sticker","to":"628111","sticker":{"data":"AAAA"},"pack_name":"P","publisher":"A","id":"ID1","categories":["😀"]}`,
			check: func(t *testing.T, c *OutboundCommand) {
				if c.Pack == nil || *c.Pack != "P" || c.Author == nil || *c.Author != "A" || c.PackID == nil || *c.PackID != "ID1" || len(c.Emojis) != 1 || c.Emojis[0] != "😀" {
					t.Fatalf("sticker aliases not mapped: %+v", c)
				}
			},
		},
		{
			name: "location",
			raw:  `{"type":"location","to":"628111","latitude":-6.2,"longitude":106.8,"name":"JKT"}`,
		},
		{
			name: "contact",
			raw:  `{"type":"contact","to":"628111","contact":{"display_name":"Bob","phones":[{"number":"+62811"}]}}`,
		},
		{
			name: "reaction",
			raw:  `{"type":"reaction","to":"628111","message_id":"M1","emoji":"👍"}`,
		},
		{
			name: "poll",
			raw:  `{"type":"poll","to":"628111","name":"Lunch?","options":["A","B"],"selectable_count":1}`,
		},
		{
			name: "buttons",
			raw:  `{"type":"buttons","to":"628111","content_text":"Pick","buttons":[{"button_id":"b1","display_text":"One"}]}`,
			check: func(t *testing.T, c *OutboundCommand) {
				if len(c.Buttons) != 1 || c.Buttons[0].ButtonID != "b1" {
					t.Fatalf("unexpected buttons: %+v", c.Buttons)
				}
			},
		},
		{
			name: "list",
			raw:  `{"type":"list","to":"628111","title":"Menu","description":"Desc","button_text":"Open","sections":[{"title":"S1","rows":[{"row_id":"r1","title":"Item"}]}]}`,
		},
		{
			name: "interactive",
			raw:  `{"type":"interactive","to":"628111","body_text":"Go","buttons":[{"name":"cta_url","button_params_json":"{}"}]}`,
			check: func(t *testing.T, c *OutboundCommand) {
				if len(c.NativeButtons) != 1 || c.NativeButtons[0].Name != "cta_url" {
					t.Fatalf("unexpected native buttons: %+v", c.NativeButtons)
				}
			},
		},
		{
			name: "revoke",
			raw:  `{"type":"revoke","to":"628111","message_id":"M1","original_sender":"628222"}`,
		},
		{
			name: "edit",
			raw:  `{"type":"edit","to":"628111","message_id":"M1","text":"fixed"}`,
		},
		{
			name: "read",
			raw:  `{"type":"read","chat_jid":"628111@s.whatsapp.net","message_ids":["M1","M2"]}`,
		},
	}

	for _, tc := range payloads {
		t.Run(tc.name, func(t *testing.T) {
			cmd, err := DecodeOutboundCommand([]byte(tc.raw))
			if err != nil {
				t.Fatalf("DecodeOutboundCommand: %v", err)
			}
			if tc.check != nil {
				tc.check(t, cmd)
			}
		})
	}

	for _, bad := range []string{`{`, `{}`, `{"type":"bogus"}`} {
		if _, err := DecodeOutboundCommand([]byte(bad)); err == nil {
			t.Errorf("expected error for %s", bad)
		}
	}
}

func TestDisabledStatusJSON(t *testing.T) {
	b, err := json.Marshal(DisabledStatus())
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m["enabled"] != false || m["connected"] != false {
		t.Fatalf("unexpected disabled status: %v", m)
	}
	for _, k := range []string{"url", "events_stream", "send_stream"} {
		v, ok := m[k]
		if !ok || v != nil {
			t.Fatalf("expected %s=null, got ok=%v val=%v", k, ok, v)
		}
	}
}
