package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestPresenceEndpoints(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, a := newTestServerWithDriver(t, drv)
	fc := setupConnectedSession(t, drv, srv, "pres-live")

	if rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions", testSuperadmin, map[string]any{"id": "pres-disc"}); rec.Code != http.StatusOK {
		t.Fatalf("seed disconnected: %d", rec.Code)
	}
	if err := a.DisconnectSession(context.Background(), "pres-disc"); err != nil {
		t.Fatalf("disconnect: %v", err)
	}

	cases := []struct {
		name   string
		suffix string
		body   any
	}{
		{"set_presence", "/presence/set", map[string]any{"status": "available"}},
		{"subscribe_presence", "/presence/subscribe", map[string]any{"jid": "559999999999@s.whatsapp.net"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/pres-live"+tc.suffix, "", tc.body); rec.Code != http.StatusUnauthorized {
				t.Fatalf("no token: %d", rec.Code)
			}
			if rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/missing"+tc.suffix, testSuperadmin, tc.body); rec.Code != http.StatusNotFound {
				t.Fatalf("unknown session: %d", rec.Code)
			}
			if rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/pres-disc"+tc.suffix, testSuperadmin, tc.body); rec.Code != http.StatusServiceUnavailable {
				t.Fatalf("disconnected session: %d", rec.Code)
			}
		})
	}

	// Validation errors
	if rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/pres-live/presence/set", testSuperadmin, map[string]any{"status": "invisible"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown status enum: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/pres-live/presence/subscribe", testSuperadmin, map[string]any{}); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing jid: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/pres-live/presence/subscribe", testSuperadmin, map[string]any{"jid": "bad@"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid jid: %d %s", rec.Code, rec.Body.String())
	}

	// Success calls
	rec, out := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/pres-live/presence/set", testSuperadmin, map[string]any{"status": "available"})
	if rec.Code != http.StatusOK || out["success"] != true || out["message"] != "Presence set to Available" {
		t.Fatalf("set_presence available: %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/pres-live/presence/set", testSuperadmin, map[string]any{"status": "unavailable"})
	if rec.Code != http.StatusOK || out["success"] != true || out["message"] != "Presence set to Unavailable" {
		t.Fatalf("set_presence unavailable: %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/pres-live/presence/subscribe", testSuperadmin, map[string]any{"jid": "559999999999"})
	if rec.Code != http.StatusOK || out["success"] != true || out["message"] != "Subscribed to presence updates for 559999999999@s.whatsapp.net" {
		t.Fatalf("subscribe_presence: %d %v", rec.Code, out)
	}

	recorded := strings.Join(fc.recorded(), "\n")
	for _, want := range []string{"SetPresence|available", "SetPresence|unavailable", "SubscribePresence|559999999999@s.whatsapp.net"} {
		if !strings.Contains(recorded, want) {
			t.Errorf("missing fake call %q in:\n%s", want, recorded)
		}
	}
}
