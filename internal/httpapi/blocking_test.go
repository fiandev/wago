package httpapi

import (
	"net/http"
	"testing"
)

func TestBlockingEndpoints(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, _ := newTestServerWithDriver(t, drv)
	setupConnectedSession(t, drv, srv, "blk1")
	const base = "/api/v1/sessions/blk1/blocking"

	if rec, _ := doJSON(t, srv, http.MethodGet, base+"/list", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", rec.Code)
	}
	if rec, _ := doJSON(t, srv, http.MethodGet, "/api/v1/sessions/nope/blocking/list", testSuperadmin, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown session: %d", rec.Code)
	}
	if rec, _ := doJSON(t, srv, http.MethodPost, base+"/block", testSuperadmin, map[string]any{"jid": "bad@"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad jid: %d", rec.Code)
	}

	rec, out := doJSON(t, srv, http.MethodPost, base+"/block", testSuperadmin, map[string]any{"jid": "559999999999@s.whatsapp.net"})
	if rec.Code != http.StatusOK || out["success"] != true || out["message"] != "Contact blocked" {
		t.Fatalf("block: %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, srv, http.MethodGet, base+"/check/559999999999@s.whatsapp.net", testSuperadmin, nil)
	if rec.Code != http.StatusOK || out["is_blocked"] != true || out["jid"] != "559999999999@s.whatsapp.net" {
		t.Fatalf("check: %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, srv, http.MethodGet, base+"/list", testSuperadmin, nil)
	if rec.Code != http.StatusOK || out["count"] != float64(1) {
		t.Fatalf("list: %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, srv, http.MethodPost, base+"/unblock", testSuperadmin, map[string]any{"jid": "559999999999@s.whatsapp.net"})
	if rec.Code != http.StatusOK || out["message"] != "Contact unblocked" {
		t.Fatalf("unblock: %d %v", rec.Code, out)
	}
	_, out = doJSON(t, srv, http.MethodGet, base+"/check/559999999999@s.whatsapp.net", testSuperadmin, nil)
	if out["is_blocked"] != false {
		t.Fatalf("still blocked: %v", out)
	}
	_, out = doJSON(t, srv, http.MethodGet, base+"/list", testSuperadmin, nil)
	if out["blocked"] == nil || out["count"] != float64(0) {
		t.Fatalf("empty list shape: %v", out)
	}
}

func TestDeferredWebAndCallReject(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, _ := newTestServerWithDriver(t, drv)
	fc := setupConnectedSession(t, drv, srv, "dw1")
	b := "/api/v1/sessions/dw1"

	rec, _ := doJSON(t, srv, http.MethodPost, b+"/calls/reject", testSuperadmin, map[string]any{"from": "559999999999@s.whatsapp.net", "call_id": "C1"})
	if rec.Code != http.StatusOK {
		t.Fatalf("reject: %d %s", rec.Code, rec.Body.String())
	}
	fc.mu.RLock()
	got := fc.rejectedCalls
	fc.mu.RUnlock()
	if len(got) != 1 || got[0] != "559999999999@s.whatsapp.net|C1" {
		t.Fatalf("rejected = %v", got)
	}

	cases := []struct {
		method, path string
		body         any
	}{
		{"GET", "/bots", nil}, {"GET", "/capping", nil},
		{"GET", "/business/catalog?jid=1@s.whatsapp.net", nil},
		{"GET", "/business/collections?jid=1@s.whatsapp.net", nil},
		{"DELETE", "/business/cover-photo/p1", nil},
		{"GET", "/business/order?jid=1@s.whatsapp.net&order_id=o&token=t", nil},
		{"PATCH", "/business/profile", map[string]any{"email": "a@b.c"}},
		{"POST", "/calls/accept", map[string]any{"from": "1@s.whatsapp.net", "call_id": "c"}},
		{"POST", "/calls/play", map[string]any{"to": "1", "audio_url": "https://x/a.mp3"}},
		{"POST", "/calls/ring", map[string]any{"to": "1"}},
		{"POST", "/calls/terminate", map[string]any{"peer": "1@s.whatsapp.net", "call_id": "c"}},
		{"POST", "/calls/tts", map[string]any{"to": "1", "text": "hi"}},
		{"POST", "/calls/video-orientation", map[string]any{"call_id": "c", "orientation": 1}},
		{"POST", "/calls/c1/transcript", nil},
	}
	for _, c := range cases {
		if rec, _ := doJSON(t, srv, c.method, b+c.path, "", c.body); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s no token: %d", c.method, c.path, rec.Code)
		}
		if rec, _ := doJSON(t, srv, c.method, "/api/v1/sessions/missing"+c.path, testSuperadmin, c.body); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s unknown session: %d", c.method, c.path, rec.Code)
		}
		if rec, _ := doJSON(t, srv, c.method, b+c.path, testSuperadmin, c.body); rec.Code != http.StatusNotImplemented {
			t.Errorf("%s %s: %d %s", c.method, c.path, rec.Code, rec.Body.String())
		}
	}
}
