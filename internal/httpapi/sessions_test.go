package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fiandev/wago/internal/model"
)

func TestSessionsCRUDAndStatusReconciliation(t *testing.T) {
	srv, a := newTestServer(t)

	// Empty list on fresh DB.
	rec, body := doJSON(t, srv, http.MethodGet, "/api/v1/sessions", testSuperadmin, nil)
	if rec.Code != http.StatusOK || int(body["total"].(float64)) != 0 {
		t.Fatalf("fresh list = %d %v", rec.Code, body)
	}

	// Create with explicit ID.
	rec, body = doJSON(t, srv, http.MethodPost, "/api/v1/sessions", testSuperadmin, map[string]any{
		"id":   "s-01",
		"name": "First",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("create got %d %s", rec.Code, rec.Body.String())
	}
	sess := body["session"].(map[string]any)
	if sess["id"] != "s-01" || sess["name"] != "First" {
		t.Fatalf("unexpected session: %v", sess)
	}

	// Duplicate ID without reuse -> 409.
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions", testSuperadmin, map[string]any{"id": "s-01"})
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate create got %d, want 409", rec.Code)
	}

	// Duplicate ID with reuse: true -> 200 keeping original name.
	rec, body = doJSON(t, srv, http.MethodPost, "/api/v1/sessions", testSuperadmin, map[string]any{
		"id":    "s-01",
		"name":  "Ignored",
		"reuse": true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("reuse create got %d %s", rec.Code, rec.Body.String())
	}
	if body["session"].(map[string]any)["name"] != "First" {
		t.Fatalf("reuse overwrote name: %v", body["session"])
	}

	// Auto-generated UUID when ID omitted.
	rec, body = doJSON(t, srv, http.MethodPost, "/api/v1/sessions", testSuperadmin, map[string]any{"name": "Auto"})
	if rec.Code != http.StatusOK {
		t.Fatalf("auto id create got %d", rec.Code)
	}
	autoID := body["session"].(map[string]any)["id"].(string)
	if len(autoID) != 36 {
		t.Fatalf("expected 36-char UUID, got %q", autoID)
	}

	// Missing session -> 404.
	rec, _ = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/nope", testSuperadmin, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing session got %d, want 404", rec.Code)
	}

	// Stale LoggedIn with no live socket -> get_session degrades to connecting / is_logged_in=false,
	// while /status reports connecting / is_logged_in=true / socket_alive=false ("limbo").
	rt := a.Sessions.GetOrCreate("s-01", "/tmp/s-01")
	rt.SetStatus(model.StatusLoggedIn)
	rt.SetClient(nil, nil)

	rec, body = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/s-01", testSuperadmin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get_session got %d", rec.Code)
	}
	if body["status"] != "connecting" || body["is_logged_in"] != false {
		t.Fatalf("get_session reconciliation mismatch: %v", body)
	}

	rec, body = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/s-01/status", testSuperadmin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get_session_status got %d", rec.Code)
	}
	if body["status"] != "connecting" || body["is_logged_in"] != true || body["socket_alive"] != false || body["paused"] != false {
		t.Fatalf("status limbo mismatch: %v", body)
	}

	// Passkeys return 404 for unknown session, 501 for known session.
	rec, _ = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/nope/passkey", testSuperadmin, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown passkey got %d, want 404", rec.Code)
	}
	rec, _ = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/s-01/passkey", testSuperadmin, nil)
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("known passkey got %d, want 501", rec.Code)
	}
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/s-01/passkey/confirm", testSuperadmin, nil)
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("confirm passkey got %d, want 501", rec.Code)
	}
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/s-01/passkey", testSuperadmin, map[string]any{
		"id":    "cred",
		"rawId": "cred",
		"type":  "public-key",
		"response": map[string]any{
			"clientDataJSON":    "e30",
			"authenticatorData": "AAAA",
			"signature":         "sig",
		},
	})
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("submit passkey got %d, want 501", rec.Code)
	}

	// Delete session -> 200, then 404.
	rec, _ = doJSON(t, srv, http.MethodDelete, "/api/v1/sessions/s-01", testSuperadmin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete got %d", rec.Code)
	}
	rec, _ = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/s-01", testSuperadmin, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("after delete got %d, want 404", rec.Code)
	}
}

func TestSessionLifecycleQRPairConnectLogoutExportImport(t *testing.T) {
	drv := &fakeDriver{autoEmitQR: true}
	srv, a := newTestServerWithDriver(t, drv)

	// Create -> spawns connect -> emits QR.
	rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions", testSuperadmin, map[string]any{"id": "s-life"})
	if rec.Code != http.StatusOK {
		t.Fatalf("create got %d", rec.Code)
	}

	// Wait briefly for async spawnConnect.
	var fc *fakeClient
	for i := 0; i < 40; i++ {
		if fc = drv.getClient("s-life"); fc != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if fc == nil {
		t.Fatal("fakeClient never opened")
	}

	// GET /qr returns emitted QR frame.
	rec, qrBody := doJSON(t, srv, http.MethodGet, "/api/v1/sessions/s-life/qr", testSuperadmin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("qr got %d %s", rec.Code, rec.Body.String())
	}
	if len(qrBody["qr_codes"].([]any)) == 0 {
		t.Fatalf("expected qr_codes, got %v", qrBody)
	}

	// Simulate scan -> connected -> logged_in.
	fc.simulateLogin("628111111111", "Alice")
	rec, stBody := doJSON(t, srv, http.MethodGet, "/api/v1/sessions/s-life/status", testSuperadmin, nil)
	if rec.Code != http.StatusOK || stBody["status"] != "logged_in" || stBody["is_logged_in"] != true {
		t.Fatalf("status after login = %d %v", rec.Code, stBody)
	}

	// GET /device returns device info.
	rec, devBody := doJSON(t, srv, http.MethodGet, "/api/v1/sessions/s-life/device", testSuperadmin, nil)
	if rec.Code != http.StatusOK || devBody["push_name"] != "Alice" {
		t.Fatalf("device = %d %v", rec.Code, devBody)
	}

	// POST /connect while alive -> 409.
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/s-life/connect", testSuperadmin, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("connect while alive got %d, want 409", rec.Code)
	}

	// POST /export returns zip and disconnects session.
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/s-life/export", testSuperadmin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("export got %d %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/zip" {
		t.Fatalf("export Content-Type = %q, want application/zip", ct)
	}
	exportedZip := rec.Body.Bytes()

	// POST /import with valid zip -> 200.
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, _ := mw.CreateFormFile("file", "session.zip")
	_, _ = fw.Write(exportedZip)
	_ = mw.Close()

	impReq := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/s-life/import", &mpBuf)
	impReq.Header.Set("Authorization", "Bearer "+testSuperadmin)
	impReq.Header.Set("Content-Type", mw.FormDataContentType())
	impRec := httptest.NewRecorder()
	srv.Router.ServeHTTP(impRec, impReq)
	if impRec.Code != http.StatusOK {
		t.Fatalf("import got %d %s", impRec.Code, impRec.Body.String())
	}

	// POST /pair on disconnected session -> 200 with 8-char code.
	rec, pairBody := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/s-life/pair", testSuperadmin, map[string]any{
		"phone_number": "+628111111111",
	})
	if rec.Code != http.StatusOK || pairBody["code"] != "ABCD-1234" {
		t.Fatalf("pair = %d %v", rec.Code, pairBody)
	}

	// POST /disconnect -> 200, then second disconnect -> 503.
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/s-life/disconnect", testSuperadmin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("disconnect got %d", rec.Code)
	}
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/s-life/disconnect", testSuperadmin, nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("second disconnect got %d, want 503", rec.Code)
	}

	// POST /logout -> 200 and resets device.
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/s-life/logout", testSuperadmin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("logout got %d", rec.Code)
	}
	if drv.resetCalls == 0 {
		t.Fatal("expected Driver.ResetDevice to be called on logout")
	}

	// /readyz reflects known session.
	rec, ready := doJSON(t, srv, http.MethodGet, "/readyz", "", nil)
	if rec.Code != http.StatusOK || int(ready["sessions_known"].(float64)) != 1 {
		t.Fatalf("/readyz = %d %v", rec.Code, ready)
	}

	// /metrics exposes waxum_sessions_total.
	mReq := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	mRec := httptest.NewRecorder()
	srv.Router.ServeHTTP(mRec, mReq)
	if mRec.Code != http.StatusOK || !strings.Contains(mRec.Body.String(), "waxum_sessions_total 1") {
		t.Fatalf("/metrics unexpected: %d", mRec.Code)
	}

	_ = a
}

func TestConnectAndWaitSSE(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, _ := newTestServerWithDriver(t, drv)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/sessions/s-wait/connect/wait?timeout_seconds=5", nil)
	req.Header.Set("Authorization", "Bearer "+testSuperadmin)
	rec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("connect/wait got %d %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("Content-Type = %q, want text/event-stream", ct)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "event: ready") {
		t.Fatalf("expected ready SSE event, got: %s", body)
	}
}

func TestStartupReconnectsLoggedInSession(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, a := newTestServerWithDriver(t, drv)
	createTestSession(t, srv, "s-recon")

	if err := a.DB.UpdateSessionStatus(t.Context(), "s-recon", model.StatusLoggedIn, true); err != nil {
		t.Fatalf("UpdateSessionStatus: %v", err)
	}

	// Simulate restart: clear in-memory registry and run StartWorkers.
	a.Sessions.Remove("s-recon")
	drv2 := &fakeDriver{autoConnect: true}
	a.Driver = drv2

	workerCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a.StartWorkers(workerCtx)

	var reconnected bool
	for i := 0; i < 40; i++ {
		if fc := drv2.getClient("s-recon"); fc != nil && fc.IsLoggedIn() {
			reconnected = true
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !reconnected {
		t.Fatal("expected StartWorkers to reconnect logged_in session")
	}
	cancel()
}

func TestZipSlipRejectedOnImport(t *testing.T) {
	srv, _ := newTestServer(t)
	createTestSession(t, srv, "s-zip")

	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	fw, err := zw.Create("../escape.txt")
	if err != nil {
		t.Fatalf("zip.Create: %v", err)
	}
	_, _ = fw.Write([]byte("evil"))
	_ = zw.Close()

	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	pf, _ := mw.CreateFormFile("file", "bad.zip")
	_, _ = pf.Write(zipBuf.Bytes())
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sessions/s-zip/import", &mpBuf)
	req.Header.Set("Authorization", "Bearer "+testSuperadmin)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("zip-slip import got %d, want 400 (body: %s)", rec.Code, rec.Body.String())
	}
}
