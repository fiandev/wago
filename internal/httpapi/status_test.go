package httpapi

import (
	"encoding/base64"
	"net/http"
	"testing"
)

func TestStatusEndpointsMatrix(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, _ := newTestServerWithDriver(t, drv)
	fc := setupConnectedSession(t, drv, srv, "st-conn")

	discDrv := &fakeDriver{autoConnect: false}
	discSrv, _ := newTestServerWithDriver(t, discDrv)
	if rec, _ := doJSON(t, discSrv, http.MethodPost, "/api/v1/sessions", testSuperadmin, map[string]any{"id": "st-disc"}); rec.Code != http.StatusOK {
		t.Fatalf("seed disconnected session: %d", rec.Code)
	}

	imgB64 := base64.StdEncoding.EncodeToString([]byte("fake-jpeg-bytes"))
	fc.setExt(extStatusRecipients, 5)

	cases := []struct {
		name     string
		suffix   string
		body     any
		wantCall string
		check    func(t *testing.T, out map[string]any)
	}{
		{
			name:     "post_text_status_defaults",
			suffix:   "/status/text",
			body:     map[string]any{"text": "Hello status"},
			wantCall: "PostTextStatus|Hello status|ff007c6c|0",
			check: func(t *testing.T, out map[string]any) {
				if out["message_id"] == "" || out["recipients"] != float64(5) {
					t.Fatalf("unexpected post_text_status response: %v", out)
				}
			},
		},
		{
			name:     "post_text_status_custom",
			suffix:   "/status/text",
			body:     map[string]any{"text": "Styled", "background_argb": uint32(0xFF1E6E4F), "font": 2},
			wantCall: "PostTextStatus|Styled|ff1e6e4f|2",
			check: func(t *testing.T, out map[string]any) {
				if out["message_id"] == "" || out["recipients"] != float64(5) {
					t.Fatalf("unexpected styled post_text_status response: %v", out)
				}
			},
		},
		{
			name:     "post_image_status",
			suffix:   "/status/image",
			body:     map[string]any{"image": map[string]any{"data": imgB64, "mimetype": "image/jpeg"}, "caption": "Pic"},
			wantCall: "PostImageStatus|15|image/jpeg|Pic",
			check: func(t *testing.T, out map[string]any) {
				if out["message_id"] == "" || out["recipients"] != float64(5) {
					t.Fatalf("unexpected post_image_status response: %v", out)
				}
			},
		},
		{
			name:     "send_status_reaction",
			suffix:   "/status/react",
			body:     map[string]any{"status_owner": "559999999999@s.whatsapp.net", "message_id": "3EB01234", "reaction": "+1"},
			wantCall: "SendStatusReaction|559999999999@s.whatsapp.net|3EB01234|+1",
			check: func(t *testing.T, out map[string]any) {
				if out["success"] != true || out["message"] != "Status reaction sent" {
					t.Fatalf("unexpected send_status_reaction response: %v", out)
				}
			},
		},
		{
			name:     "revoke_status",
			suffix:   "/status/3EB01234/revoke",
			body:     nil,
			wantCall: "RevokeStatus|3EB01234",
			check: func(t *testing.T, out map[string]any) {
				if out["success"] != true {
					t.Fatalf("unexpected revoke_status response: %v", out)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// 1. Missing token -> 401
			rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/st-conn"+tc.suffix, "", tc.body)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("no token: got %d, want 401", rec.Code)
			}
			// 2. Unknown session -> 404
			rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/missing"+tc.suffix, testSuperadmin, tc.body)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("unknown session: got %d, want 404 (%s)", rec.Code, rec.Body.String())
			}
			// 3. Disconnected session -> 503
			rec, _ = doJSON(t, discSrv, http.MethodPost, "/api/v1/sessions/st-disc"+tc.suffix, testSuperadmin, tc.body)
			if rec.Code != http.StatusServiceUnavailable {
				t.Fatalf("disconnected session: got %d, want 503 (%s)", rec.Code, rec.Body.String())
			}
			// 4. Connected session -> 200
			rec, out := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/st-conn"+tc.suffix, testSuperadmin, tc.body)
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

func TestStatusValidation(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, _ := newTestServerWithDriver(t, drv)
	setupConnectedSession(t, drv, srv, "st-val")
	const base = "/api/v1/sessions/st-val/status"

	cases := []struct {
		name string
		path string
		body any
	}{
		{"invalid_status_owner", base + "/react", map[string]any{"status_owner": "bad@", "message_id": "M1", "reaction": "+1"}},
		{"empty_reaction_message_id", base + "/react", map[string]any{"status_owner": "559999999999@s.whatsapp.net", "message_id": "   ", "reaction": "+1"}},
		{"ssrf_image_url", base + "/image", map[string]any{"image": map[string]any{"url": "http://127.0.0.1/secret.jpg"}}},
		{"invalid_image_base64", base + "/image", map[string]any{"image": map[string]any{"data": "!!!", "mimetype": "image/jpeg"}}},
		{"missing_image_source", base + "/image", map[string]any{"image": map[string]any{}}},
		{"missing_text", base + "/text", map[string]any{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec, _ := doJSON(t, srv, http.MethodPost, tc.path, testSuperadmin, tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%s: got %d, want 400 (%s)", tc.name, rec.Code, rec.Body.String())
			}
		})
	}
}
