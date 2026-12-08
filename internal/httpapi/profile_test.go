package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"strings"
	"testing"
)

func makeProfileTestPNGBase64(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 10, G: 200, B: 50, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestProfileEndpoints(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, a := newTestServerWithDriver(t, drv)
	fc := setupConnectedSession(t, drv, srv, "pf-live")

	if rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions", testSuperadmin, map[string]any{"id": "pf-disc"}); rec.Code != http.StatusOK {
		t.Fatalf("seed disconnected: %d", rec.Code)
	}
	if err := a.DisconnectSession(context.Background(), "pf-disc"); err != nil {
		t.Fatalf("disconnect: %v", err)
	}

	cases := []struct {
		name   string
		method string
		suffix string
		body   any
	}{
		{"get_profile", http.MethodGet, "/profile", nil},
		{"update_profile", http.MethodPut, "/profile", map[string]any{"name": "Support", "about": ""}},
		{"remove_profile_picture", http.MethodDelete, "/profile/picture", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if rec, _ := doJSON(t, srv, tc.method, "/api/v1/sessions/pf-live"+tc.suffix, "", tc.body); rec.Code != http.StatusUnauthorized {
				t.Fatalf("no token: %d", rec.Code)
			}
			if rec, _ := doJSON(t, srv, tc.method, "/api/v1/sessions/missing"+tc.suffix, testSuperadmin, tc.body); rec.Code != http.StatusNotFound {
				t.Fatalf("unknown session: %d", rec.Code)
			}
			if rec, _ := doJSON(t, srv, tc.method, "/api/v1/sessions/pf-disc"+tc.suffix, testSuperadmin, tc.body); rec.Code != http.StatusServiceUnavailable {
				t.Fatalf("disconnected session: %d", rec.Code)
			}
		})
	}

	// Validation errors are rejected BEFORE client lookup (400 even on disconnected session).
	invalidBodies := []map[string]any{
		{},
		{"name": "   "},
		{"name": strings.Repeat("x", 26)},
		{"about": strings.Repeat("x", 140)},
		{"about_emoji": "x"},
		{"about": "hi", "about_emoji": strings.Repeat("x", 9)},
		{"picture": map[string]any{"data": "bm90IGFuIGltYWdl", "mimetype": "image/png"}},
	}
	for i, body := range invalidBodies {
		if rec, _ := doJSON(t, srv, http.MethodPut, "/api/v1/sessions/pf-disc/profile", testSuperadmin, body); rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid case %d: got %d, want 400 (%s)", i, rec.Code, rec.Body.String())
		}
	}

	// Success: get_profile
	rec, out := doJSON(t, srv, http.MethodGet, "/api/v1/sessions/pf-live/profile", testSuperadmin, nil)
	if rec.Code != http.StatusOK || out["name"] != "Fake User" || out["phone_number"] != "628111111111" || out["jid"] != "628111111111@s.whatsapp.net" || out["about"] != "Support Desk" {
		t.Fatalf("get_profile: %d %v", rec.Code, out)
	}

	// Success: update_profile with name, about, about_emoji, and picture
	rec, out = doJSON(t, srv, http.MethodPut, "/api/v1/sessions/pf-live/profile", testSuperadmin, map[string]any{
		"name":        "  Support Team  ",
		"about":       "Always online",
		"about_emoji": "💬",
		"picture":     map[string]any{"data": makeProfileTestPNGBase64(t, 120, 80), "mimetype": "image/png"},
	})
	if rec.Code != http.StatusOK || out["success"] != true || out["message"] != "Updated about, name, picture" {
		t.Fatalf("update_profile: %d %v", rec.Code, out)
	}

	// Success: remove_profile_picture
	rec, out = doJSON(t, srv, http.MethodDelete, "/api/v1/sessions/pf-live/profile/picture", testSuperadmin, nil)
	if rec.Code != http.StatusOK || out["success"] != true || out["message"] != "Profile picture removed" {
		t.Fatalf("remove_profile_picture: %d %v", rec.Code, out)
	}

	recorded := strings.Join(fc.recorded(), "\n")
	for _, want := range []string{"GetProfile", "SetAbout|Always online|💬", "SetPushName|Support Team", "SetProfilePicture|", "RemoveProfilePicture"} {
		if !strings.Contains(recorded, want) {
			t.Errorf("missing fake call %q in:\n%s", want, recorded)
		}
	}
}
