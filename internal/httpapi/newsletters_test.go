package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fiandev/wago/internal/model"
)

func TestOpenAPIContractNewsletterAndStatus(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "api", "openapi.json"))
	if err != nil {
		t.Fatalf("read api/openapi.json: %v", err)
	}
	var frozen frozenSpec
	if err := json.Unmarshal(raw, &frozen); err != nil {
		t.Fatalf("parse api/openapi.json: %v", err)
	}

	slicePaths := make(map[string]map[string]frozenOperation)
	count := 0
	for path, methods := range frozen.Paths {
		for method, op := range methods {
			for _, tag := range op.Tags {
				if tag == "newsletter" || tag == "status" {
					if slicePaths[path] == nil {
						slicePaths[path] = make(map[string]frozenOperation)
					}
					slicePaths[path][method] = op
					count++
				}
			}
		}
	}
	if count != 21 {
		t.Fatalf("expected 21 newsletter+status operations in frozen spec, got %d", count)
	}

	srv, _ := newTestServer(t)
	diffs := checkOpenAPIContract(frozenSpec{OpenAPI: frozen.OpenAPI, Paths: slicePaths}, srv.API.OpenAPI())
	if len(diffs) > 0 {
		t.Fatalf("newsletter+status OpenAPI contract failed (%d diffs):\n%s", len(diffs), strings.Join(diffs, "\n"))
	}
}

func TestNewsletterEndpointsMatrix(t *testing.T) {
	const nlJID = "120363000000000000@newsletter"
	const userJID = "559999999999@s.whatsapp.net"

	drv := &fakeDriver{autoConnect: true}
	srv, _ := newTestServerWithDriver(t, drv)
	fc := setupConnectedSession(t, drv, srv, "nl-conn")

	// Seed a disconnected session using a non-autoConnect driver.
	discDrv := &fakeDriver{autoConnect: false}
	discSrv, _ := newTestServerWithDriver(t, discDrv)
	if rec, _ := doJSON(t, discSrv, http.MethodPost, "/api/v1/sessions", testSuperadmin, map[string]any{"id": "nl-disc"}); rec.Code != http.StatusOK {
		t.Fatalf("seed disconnected session: %d", rec.Code)
	}

	cases := []struct {
		name     string
		method   string
		suffix   string
		body     any
		wantCall string
		check    func(t *testing.T, out map[string]any)
	}{
		{
			name:     "send_newsletter_admin_invite",
			method:   http.MethodPost,
			suffix:   "/messages/newsletter-admin-invite",
			body:     map[string]any{"to": userJID, "newsletter_jid": nlJID, "newsletter_name": "Chan", "caption": "Admin"},
			wantCall: "SendNewsletterAdminInvite|" + userJID + "|" + nlJID + "|Chan",
			check: func(t *testing.T, out map[string]any) {
				if out["status"] != "sent" || out["message_id"] == "" || out["to"] != userJID {
					t.Fatalf("unexpected send_newsletter_admin_invite response: %v", out)
				}
			},
		},
		{
			name:     "send_newsletter_follower_invite",
			method:   http.MethodPost,
			suffix:   "/messages/newsletter-follower-invite",
			body:     map[string]any{"to": userJID, "newsletter_jid": nlJID, "newsletter_name": "Chan"},
			wantCall: "SendNewsletterFollowerInvite|" + userJID + "|" + nlJID + "|Chan",
			check: func(t *testing.T, out map[string]any) {
				if out["status"] != "sent" || out["message_id"] == "" {
					t.Fatalf("unexpected send_newsletter_follower_invite response: %v", out)
				}
			},
		},
		{
			name:     "send_newsletter_forward",
			method:   http.MethodPost,
			suffix:   "/messages/newsletter-forward",
			body:     map[string]any{"to": userJID, "text": "Post", "newsletter_jid": nlJID, "server_message_id": 7, "content_type": "update_card"},
			wantCall: "SendNewsletterForward|" + userJID + "|" + nlJID + "|7|Post",
			check: func(t *testing.T, out map[string]any) {
				if out["status"] != "sent" || out["message_id"] == "" {
					t.Fatalf("unexpected send_newsletter_forward response: %v", out)
				}
			},
		},
		{
			name:     "list_subscribed",
			method:   http.MethodGet,
			suffix:   "/newsletters/subscribed",
			wantCall: "ListSubscribedNewsletters",
			check: func(t *testing.T, out map[string]any) {
				list, ok := out["newsletters"].([]any)
				if !ok || len(list) != 1 {
					t.Fatalf("unexpected list_subscribed response: %v", out)
				}
			},
		},
		{
			name:     "get_metadata_by_invite",
			method:   http.MethodGet,
			suffix:   "/newsletters/invite/INV123",
			wantCall: "GetNewsletterMetadataByInvite|INV123",
			check: func(t *testing.T, out map[string]any) {
				meta, ok := out["metadata"].(map[string]any)
				if !ok || meta["invite_code"] != "INV123" {
					t.Fatalf("unexpected get_metadata_by_invite response: %v", out)
				}
			},
		},
		{
			name:     "create_newsletter",
			method:   http.MethodPost,
			suffix:   "/newsletters",
			body:     map[string]any{"name": "My Channel", "description": "News"},
			wantCall: "CreateNewsletter|My Channel",
			check: func(t *testing.T, out map[string]any) {
				meta, ok := out["metadata"].(map[string]any)
				if !ok || meta["name"] != "My Channel" || meta["jid"] == "" {
					t.Fatalf("unexpected create_newsletter response: %v", out)
				}
			},
		},
		{
			name:     "get_metadata",
			method:   http.MethodGet,
			suffix:   "/newsletters/" + nlJID + "/metadata",
			wantCall: "GetNewsletterMetadata|" + nlJID,
			check: func(t *testing.T, out map[string]any) {
				meta, ok := out["metadata"].(map[string]any)
				if !ok || meta["jid"] != nlJID || meta["verified"] != true {
					t.Fatalf("unexpected get_metadata response: %v", out)
				}
			},
		},
		{
			name:     "join_newsletter",
			method:   http.MethodPost,
			suffix:   "/newsletters/" + nlJID + "/join",
			wantCall: "JoinNewsletter|" + nlJID,
			check: func(t *testing.T, out map[string]any) {
				meta, ok := out["metadata"].(map[string]any)
				if !ok || meta["jid"] != nlJID {
					t.Fatalf("unexpected join_newsletter response: %v", out)
				}
			},
		},
		{
			name:     "leave_newsletter",
			method:   http.MethodPost,
			suffix:   "/newsletters/" + nlJID + "/leave",
			wantCall: "LeaveNewsletter|" + nlJID,
			check: func(t *testing.T, out map[string]any) {
				if out["success"] != true {
					t.Fatalf("unexpected leave_newsletter response: %v", out)
				}
			},
		},
		{
			name:     "delete_newsletter",
			method:   http.MethodDelete,
			suffix:   "/newsletters/" + nlJID,
			wantCall: "DeleteNewsletter|" + nlJID,
			check: func(t *testing.T, out map[string]any) {
				if out["success"] != true {
					t.Fatalf("unexpected delete_newsletter response: %v", out)
				}
			},
		},
		{
			name:     "change_owner",
			method:   http.MethodPost,
			suffix:   "/newsletters/" + nlJID + "/change-owner",
			body:     map[string]any{"user": userJID},
			wantCall: "ChangeNewsletterOwner|" + nlJID + "|" + userJID,
			check: func(t *testing.T, out map[string]any) {
				if out["success"] != true {
					t.Fatalf("unexpected change_owner response: %v", out)
				}
			},
		},
		{
			name:     "demote_admin",
			method:   http.MethodPost,
			suffix:   "/newsletters/" + nlJID + "/demote",
			body:     map[string]any{"user": userJID},
			wantCall: "DemoteNewsletterAdmin|" + nlJID + "|" + userJID,
			check: func(t *testing.T, out map[string]any) {
				if out["success"] != true {
					t.Fatalf("unexpected demote_admin response: %v", out)
				}
			},
		},
		{
			name:     "get_admin_info",
			method:   http.MethodGet,
			suffix:   "/newsletters/" + nlJID + "/admin-info",
			wantCall: "GetNewsletterAdminInfo|" + nlJID,
			check: func(t *testing.T, out map[string]any) {
				info, ok := out["admin_info"].(map[string]any)
				if !ok || info["admin_count"] != float64(2) {
					t.Fatalf("unexpected get_admin_info response: %v", out)
				}
			},
		},
		{
			name:     "get_followers",
			method:   http.MethodGet,
			suffix:   "/newsletters/" + nlJID + "/followers?limit=25",
			wantCall: "GetNewsletterFollowers|" + nlJID + "|25",
			check: func(t *testing.T, out map[string]any) {
				followers, ok := out["followers"].([]any)
				if !ok || len(followers) != 1 {
					t.Fatalf("unexpected get_followers response: %v", out)
				}
			},
		},
		{
			name:     "set_mute",
			method:   http.MethodPost,
			suffix:   "/newsletters/" + nlJID + "/mute",
			body:     map[string]any{"muted": true},
			wantCall: "SetNewsletterMute|" + nlJID + "|true",
			check: func(t *testing.T, out map[string]any) {
				if out["success"] != true || out["muted"] != true {
					t.Fatalf("unexpected set_mute response: %v", out)
				}
			},
		},
		{
			name:     "list_messages",
			method:   http.MethodGet,
			suffix:   "/newsletters/" + nlJID + "/messages?count=10&before=200",
			wantCall: "ListNewsletterMessages|" + nlJID + "|10|200",
			check: func(t *testing.T, out map[string]any) {
				msgs, ok := out["messages"].([]any)
				if !ok || len(msgs) != 1 {
					t.Fatalf("unexpected list_messages response: %v", out)
				}
				m0 := msgs[0].(map[string]any)
				if m0["message_id"] != "NL-MSG-1" || m0["server_id"] != float64(101) {
					t.Fatalf("unexpected message item: %v", m0)
				}
			},
		},
		{
			name:     "react_to_post",
			method:   http.MethodPost,
			suffix:   "/newsletters/" + nlJID + "/messages/101/react",
			body:     map[string]any{"emoji": "+1"},
			wantCall: "ReactToNewsletterPost|" + nlJID + "|101|+1",
			check: func(t *testing.T, out map[string]any) {
				if out["success"] != true {
					t.Fatalf("unexpected react_to_post response: %v", out)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// 1. Missing token -> 401
			rec, _ := doJSON(t, srv, tc.method, "/api/v1/sessions/nl-conn"+tc.suffix, "", tc.body)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("no token: got %d, want 401", rec.Code)
			}
			// 2. Unknown session -> 404
			rec, _ = doJSON(t, srv, tc.method, "/api/v1/sessions/missing"+tc.suffix, testSuperadmin, tc.body)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("unknown session: got %d, want 404 (%s)", rec.Code, rec.Body.String())
			}
			// 3. Disconnected session -> 503
			rec, _ = doJSON(t, discSrv, tc.method, "/api/v1/sessions/nl-disc"+tc.suffix, testSuperadmin, tc.body)
			if rec.Code != http.StatusServiceUnavailable {
				t.Fatalf("disconnected session: got %d, want 503 (%s)", rec.Code, rec.Body.String())
			}
			// 4. Connected session -> 200 + shape + fake call
			rec, out := doJSON(t, srv, tc.method, "/api/v1/sessions/nl-conn"+tc.suffix, testSuperadmin, tc.body)
			if rec.Code != http.StatusOK {
				t.Fatalf("connected: got %d, want 200 (%s)", rec.Code, rec.Body.String())
			}
			tc.check(t, out)
		})
	}

	calls := fc.recorded()
	for _, tc := range cases {
		found := false
		for _, c := range calls {
			if c == tc.wantCall {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%s: expected fake call %q in %v", tc.name, tc.wantCall, calls)
		}
	}
}

func TestNewsletterValidationAndPipeline(t *testing.T) {
	const nlJID = "120363000000000000@newsletter"
	const userJID = "559999999999@s.whatsapp.net"

	drv := &fakeDriver{autoConnect: true}
	srv, a := newTestServerWithDriver(t, drv)
	a.Config.AutoPresenceOnSend = true
	fc := setupConnectedSession(t, drv, srv, "nl-val")
	const base = "/api/v1/sessions/nl-val"

	validationCases := []struct {
		name   string
		method string
		path   string
		body   any
	}{
		{"invalid_nl_jid_metadata", http.MethodGet, base + "/newsletters/not-a-jid/metadata", nil},
		{"non_nl_jid_metadata", http.MethodGet, base + "/newsletters/559999999999@s.whatsapp.net/metadata", nil},
		{"invalid_nl_jid_join", http.MethodPost, base + "/newsletters/bad@/join", nil},
		{"invalid_user_change_owner", http.MethodPost, base + "/newsletters/" + nlJID + "/change-owner", map[string]any{"user": "bad@"}},
		{"invalid_user_demote", http.MethodPost, base + "/newsletters/" + nlJID + "/demote", map[string]any{"user": "bad@"}},
		{"create_missing_name", http.MethodPost, base + "/newsletters", map[string]any{"description": "no name"}},
		{"create_empty_name", http.MethodPost, base + "/newsletters", map[string]any{"name": "   "}},
		{"create_bad_picture_b64", http.MethodPost, base + "/newsletters", map[string]any{"name": "Ch", "picture_b64": "!!!not-base64!!!"}},
		{"change_owner_missing_user", http.MethodPost, base + "/newsletters/" + nlJID + "/change-owner", map[string]any{}},
		{"mute_non_boolean", http.MethodPost, base + "/newsletters/" + nlJID + "/mute", map[string]any{"muted": "yes"}},
		{"followers_non_numeric_limit", http.MethodGet, base + "/newsletters/" + nlJID + "/followers?limit=all", nil},
		{"messages_non_numeric_count", http.MethodGet, base + "/newsletters/" + nlJID + "/messages?count=abc", nil},
		{"invite_bad_code", http.MethodGet, base + "/newsletters/invite/bad-invite", nil},
		{"admin_invite_bad_to", http.MethodPost, base + "/messages/newsletter-admin-invite", map[string]any{"to": "bad@", "newsletter_jid": nlJID, "newsletter_name": "C"}},
		{"follower_invite_bad_to", http.MethodPost, base + "/messages/newsletter-follower-invite", map[string]any{"to": "bad@", "newsletter_jid": nlJID, "newsletter_name": "C"}},
		{"forward_bad_to", http.MethodPost, base + "/messages/newsletter-forward", map[string]any{"to": "bad@", "text": "hi", "newsletter_jid": nlJID, "server_message_id": 1}},
	}
	for _, tc := range validationCases {
		t.Run(tc.name, func(t *testing.T) {
			rec, _ := doJSON(t, srv, tc.method, tc.path, testSuperadmin, tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%s: got %d, want 400 (%s)", tc.name, rec.Code, rec.Body.String())
			}
		})
	}

	// count clamping (>100 clamped to 100)
	if rec, _ := doJSON(t, srv, http.MethodGet, base+"/newsletters/"+nlJID+"/messages?count=500", testSuperadmin, nil); rec.Code != http.StatusOK {
		t.Fatalf("clamped count: %d", rec.Code)
	}
	calls := fc.recorded()
	if len(calls) == 0 || calls[len(calls)-1] != "ListNewsletterMessages|"+nlJID+"|100|nil" {
		t.Fatalf("expected clamped count=100, got calls=%v", calls)
	}

	// Empty lists return [] rather than null.
	fc.setExt(extNewsletterList, []model.NewsletterMetadata(nil))
	if rec, out := doJSON(t, srv, http.MethodGet, base+"/newsletters/subscribed", testSuperadmin, nil); rec.Code != http.StatusOK || out["newsletters"] == nil {
		t.Fatalf("empty list_subscribed: %d %v", rec.Code, out)
	}
	fc.setExt(extNewsletterMessages, []model.NewsletterMessageItem(nil))
	if rec, out := doJSON(t, srv, http.MethodGet, base+"/newsletters/"+nlJID+"/messages", testSuperadmin, nil); rec.Code != http.StatusOK || out["messages"] == nil {
		t.Fatalf("empty list_messages: %d %v", rec.Code, out)
	}

	// Valid picture_b64 in create_newsletter
	picB64 := base64.StdEncoding.EncodeToString([]byte("jpegbytes"))
	if rec, _ := doJSON(t, srv, http.MethodPost, base+"/newsletters", testSuperadmin, map[string]any{"name": "WithPic", "picture_b64": picB64}); rec.Code != http.StatusOK {
		t.Fatalf("create with pic: %d %s", rec.Code, rec.Body.String())
	}

	// Future send_at schedules all 3 newsletter send endpoints and dispatches cleanly.
	future := time.Now().UTC().Add(5 * time.Minute).Format(time.RFC3339)
	schedCases := []struct {
		endpoint string
		path     string
		body     map[string]any
	}{
		{"newsletter-admin-invite", "/messages/newsletter-admin-invite", map[string]any{"to": userJID, "newsletter_jid": nlJID, "newsletter_name": "C", "send_at": future}},
		{"newsletter-follower-invite", "/messages/newsletter-follower-invite", map[string]any{"to": userJID, "newsletter_jid": nlJID, "newsletter_name": "C", "send_at": future}},
		{"newsletter-forward", "/messages/newsletter-forward", map[string]any{"to": userJID, "text": "hi", "newsletter_jid": nlJID, "server_message_id": 5, "send_at": future}},
	}
	for _, sc := range schedCases {
		rec, out := doJSON(t, srv, http.MethodPost, base+sc.path, testSuperadmin, sc.body)
		if rec.Code != http.StatusOK || out["status"] != "pending" || out["schedule_id"] == "" {
			t.Fatalf("%s schedule: %d %v", sc.endpoint, rec.Code, out)
		}
		rawBody, _ := json.Marshal(sc.body)
		if err := a.ValidateSendBody(sc.endpoint, rawBody); err != nil {
			t.Fatalf("%s ValidateSendBody: %v", sc.endpoint, err)
		}
		res, err := a.DispatchSend(context.Background(), "nl-val", sc.endpoint, rawBody)
		if err != nil || res.Status != "sent" {
			t.Fatalf("%s DispatchSend: err=%v res=%+v", sc.endpoint, err, res)
		}
	}

	// Auto-presence on send was triggered by DispatchSend.
	fc.mu.RLock()
	composing := len(fc.composingTo)
	fc.mu.RUnlock()
	if composing < 3 {
		t.Fatalf("expected AutoPresenceOnSend for dispatched sends, got %d", composing)
	}
}

func TestNewsletterNewChatLimit(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, _ := newTestServerWithDriver(t, drv)
	setupConnectedSession(t, drv, srv, "nl-limit")
	const base = "/api/v1/sessions/nl-limit"

	rec, _ := doJSON(t, srv, http.MethodPut, base+"/settings/new-chat-limit", testSuperadmin, map[string]any{
		"max_new_chats": 1,
		"window_hours":  1,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("set new-chat-limit: %d %s", rec.Code, rec.Body.String())
	}

	rec, _ = doJSON(t, srv, http.MethodPost, base+"/messages/newsletter-follower-invite", testSuperadmin, map[string]any{
		"to":              "628111111111@s.whatsapp.net",
		"newsletter_jid":  "120363000000000000@newsletter",
		"newsletter_name": "Chan",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("first invite: %d %s", rec.Code, rec.Body.String())
	}

	rec, _ = doJSON(t, srv, http.MethodPost, base+"/messages/newsletter-admin-invite", testSuperadmin, map[string]any{
		"to":              "628222222222@s.whatsapp.net",
		"newsletter_jid":  "120363000000000000@newsletter",
		"newsletter_name": "Chan",
	})
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("expected 429 with Retry-After, got %d headers=%v", rec.Code, rec.Header())
	}
}
