package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestPrivacyEndpoints(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, a := newTestServerWithDriver(t, drv)
	fc := setupConnectedSession(t, drv, srv, "priv-live")

	if rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions", testSuperadmin, map[string]any{"id": "priv-disc"}); rec.Code != http.StatusOK {
		t.Fatalf("seed disconnected: %d", rec.Code)
	}
	if err := a.DisconnectSession(context.Background(), "priv-disc"); err != nil {
		t.Fatalf("disconnect: %v", err)
	}

	cases := []struct {
		name   string
		method string
		suffix string
		body   any
	}{
		{"get_privacy_settings", http.MethodGet, "/privacy/settings", nil},
		{"set_privacy_setting", http.MethodPut, "/privacy/settings", map[string]any{"category": "last", "value": "contacts"}},
		{"set_default_disappearing", http.MethodPut, "/privacy/disappearing", map[string]any{"seconds": 86400}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if rec, _ := doJSON(t, srv, tc.method, "/api/v1/sessions/priv-live"+tc.suffix, "", tc.body); rec.Code != http.StatusUnauthorized {
				t.Fatalf("no token: %d", rec.Code)
			}
			if rec, _ := doJSON(t, srv, tc.method, "/api/v1/sessions/missing"+tc.suffix, testSuperadmin, tc.body); rec.Code != http.StatusNotFound {
				t.Fatalf("unknown session: %d", rec.Code)
			}
			if rec, _ := doJSON(t, srv, tc.method, "/api/v1/sessions/priv-disc"+tc.suffix, testSuperadmin, tc.body); rec.Code != http.StatusServiceUnavailable {
				t.Fatalf("disconnected session: %d", rec.Code)
			}
		})
	}

	// Validation errors
	if rec, _ := doJSON(t, srv, http.MethodPut, "/api/v1/sessions/priv-live/privacy/settings", testSuperadmin, map[string]any{
		"category": "bogus", "value": "all",
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown category: %d", rec.Code)
	}
	if rec, _ := doJSON(t, srv, http.MethodPut, "/api/v1/sessions/priv-live/privacy/settings", testSuperadmin, map[string]any{
		"category": "online", "value": "contacts",
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid value for online: %d", rec.Code)
	}
	if rec, _ := doJSON(t, srv, http.MethodPut, "/api/v1/sessions/priv-live/privacy/disappearing", testSuperadmin, map[string]any{
		"seconds": -1,
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("negative seconds: %d", rec.Code)
	}

	// Success calls
	rec, out := doJSON(t, srv, http.MethodGet, "/api/v1/sessions/priv-live/privacy/settings", testSuperadmin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get_privacy_settings: %d %s", rec.Code, rec.Body.String())
	}
	settings := out["settings"].([]any)
	if len(settings) != 2 {
		t.Fatalf("settings len = %d: %v", len(settings), settings)
	}
	s0 := settings[0].(map[string]any)
	if s0["category"] != "Last" || s0["value"] != "Contacts" {
		t.Fatalf("unexpected setting item: %v", s0)
	}

	rec, out = doJSON(t, srv, http.MethodPut, "/api/v1/sessions/priv-live/privacy/settings", testSuperadmin, map[string]any{
		"category": "last_seen", "value": "everyone",
	})
	if rec.Code != http.StatusOK || out["success"] != true {
		t.Fatalf("set_privacy_setting: %d %v", rec.Code, out)
	}

	rec, out = doJSON(t, srv, http.MethodPut, "/api/v1/sessions/priv-live/privacy/disappearing", testSuperadmin, map[string]any{
		"seconds": 604800,
	})
	if rec.Code != http.StatusOK || out["success"] != true {
		t.Fatalf("set_default_disappearing: %d %v", rec.Code, out)
	}

	recorded := strings.Join(fc.recorded(), "\n")
	for _, want := range []string{"GetPrivacySettings", "SetPrivacySetting|last|all", "SetDefaultDisappearing|604800"} {
		if !strings.Contains(recorded, want) {
			t.Errorf("missing fake call %q in:\n%s", want, recorded)
		}
	}
}
