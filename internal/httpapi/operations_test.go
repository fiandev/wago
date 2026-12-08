package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestOperationsConfigEndpointsWithoutLiveSocket(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, appInst := newTestServerWithDriver(t, drv)

	// Create a DB-only session without spawning a live client.
	if _, err := appInst.DB.CreateSession(context.Background(), "op-cfg", nil, t.TempDir()); err != nil {
		t.Fatalf("seed session: %v", err)
	}

	// Auth and 404 checks.
	for _, tc := range []struct {
		method, suffix string
		body           any
	}{
		{http.MethodGet, "/reconnect", nil},
		{http.MethodPut, "/reconnect", map[string]any{"enabled": false}},
		{http.MethodGet, "/history-sync", nil},
		{http.MethodPut, "/history-sync", map[string]any{"skip": true}},
	} {
		if rec, _ := doJSON(t, srv, tc.method, "/api/v1/sessions/op-cfg"+tc.suffix, "", tc.body); rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s no token: %d", tc.method, tc.suffix, rec.Code)
		}
		if rec, _ := doJSON(t, srv, tc.method, "/api/v1/sessions/ghost"+tc.suffix, testSuperadmin, tc.body); rec.Code != http.StatusNotFound {
			t.Fatalf("%s %s unknown session: %d", tc.method, tc.suffix, rec.Code)
		}
	}

	// Reconnect preference persists across GET/PUT without a live socket.
	rec, out := doJSON(t, srv, http.MethodGet, "/api/v1/sessions/op-cfg/reconnect", testSuperadmin, nil)
	if rec.Code != http.StatusOK || out["enabled"] != true || out["error_count"] != float64(0) {
		t.Fatalf("get_auto_reconnect default: %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, srv, http.MethodPut, "/api/v1/sessions/op-cfg/reconnect", testSuperadmin, map[string]any{"enabled": false})
	if rec.Code != http.StatusOK || out["enabled"] != false {
		t.Fatalf("set_auto_reconnect: %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/op-cfg/reconnect", testSuperadmin, nil)
	if rec.Code != http.StatusOK || out["enabled"] != false {
		t.Fatalf("get_auto_reconnect persisted: %d %v", rec.Code, out)
	}

	// History sync preference persists across GET/PUT without a live socket.
	rec, out = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/op-cfg/history-sync", testSuperadmin, nil)
	if rec.Code != http.StatusOK || out["skip_history_sync"] != false {
		t.Fatalf("get_history_sync default: %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, srv, http.MethodPut, "/api/v1/sessions/op-cfg/history-sync", testSuperadmin, map[string]any{"skip": true})
	if rec.Code != http.StatusOK || out["skip_history_sync"] != true {
		t.Fatalf("set_history_sync: %d %v", rec.Code, out)
	}
	rec, out = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/op-cfg/history-sync", testSuperadmin, nil)
	if rec.Code != http.StatusOK || out["skip_history_sync"] != true {
		t.Fatalf("get_history_sync persisted: %d %v", rec.Code, out)
	}

	// When a client is later opened/connected, stored preferences take effect.
	if rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/op-cfg/connect", testSuperadmin, nil); rec.Code != http.StatusOK {
		t.Fatalf("connect: %d %s", rec.Code, rec.Body.String())
	}
	var fc *fakeClient
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if c := drv.getClient("op-cfg"); c != nil && c.IsLoggedIn() {
			fc = c
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if fc == nil {
		t.Fatal("expected fakeClient for op-cfg to connect")
	}
	if fc.autoRecon.Load() {
		t.Fatal("expected autoReconnect=false applied on client open")
	}
	if fc.getExt("skip_history_sync") != true {
		t.Fatalf("expected skip_history_sync=true applied on client open, got %v", fc.getExt("skip_history_sync"))
	}

	// Live updates propagate to the installed client.
	if rec, _ := doJSON(t, srv, http.MethodPut, "/api/v1/sessions/op-cfg/reconnect", testSuperadmin, map[string]any{"enabled": true}); rec.Code != http.StatusOK {
		t.Fatalf("set_auto_reconnect live: %d", rec.Code)
	}
	if !fc.autoRecon.Load() {
		t.Fatal("expected SetAutoReconnect(true) propagated to live client")
	}
	if rec, _ := doJSON(t, srv, http.MethodPut, "/api/v1/sessions/op-cfg/history-sync", testSuperadmin, map[string]any{"skip": false}); rec.Code != http.StatusOK {
		t.Fatalf("set_history_sync live: %d", rec.Code)
	}
	if fc.getExt("skip_history_sync") != false {
		t.Fatalf("expected SetSkipHistorySync(false) propagated to live client")
	}
}

func TestPauseResumeAndAppStateResync(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, appInst := newTestServerWithDriver(t, drv)

	// DB-only session without installed client -> 503 on pause/resume/resync.
	if _, err := appInst.DB.CreateSession(context.Background(), "op-db", nil, t.TempDir()); err != nil {
		t.Fatalf("seed db-only session: %v", err)
	}
	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/pause", nil},
		{http.MethodPost, "/resume", nil},
		{http.MethodPost, "/appstate/resync", map[string]any{"collections": []string{"regular"}}},
	} {
		if rec, _ := doJSON(t, srv, tc.method, "/api/v1/sessions/op-db"+tc.path, "", tc.body); rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s no token: %d", tc.path, rec.Code)
		}
		if rec, _ := doJSON(t, srv, tc.method, "/api/v1/sessions/missing"+tc.path, testSuperadmin, tc.body); rec.Code != http.StatusNotFound {
			t.Fatalf("%s unknown session: %d", tc.path, rec.Code)
		}
		if rec, _ := doJSON(t, srv, tc.method, "/api/v1/sessions/op-db"+tc.path, testSuperadmin, tc.body); rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s db-only: %d %s", tc.path, rec.Code, rec.Body.String())
		}
	}

	// Resync validates request body before touching client.
	for _, bad := range []map[string]any{
		{"collections": []string{"bogus"}},
		{"collections": []string{"regular"}, "mode": "full"},
		{"collections": []string{}},
	} {
		if rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/op-db/appstate/resync", testSuperadmin, bad); rec.Code != http.StatusBadRequest {
			t.Fatalf("resync bad body %v: got %d, want 400", bad, rec.Code)
		}
	}

	// Connected session: pause, verify /status paused=true and disconnected, then resume.
	fc := setupConnectedSession(t, drv, srv, "op-live")
	const base = "/api/v1/sessions/op-live"

	rec, out := doJSON(t, srv, http.MethodPost, base+"/pause", testSuperadmin, nil)
	if rec.Code != http.StatusOK || out["paused"] != true {
		t.Fatalf("pause: %d %v", rec.Code, out)
	}
	if fc.IsSocketConnected() {
		t.Fatal("expected socket disconnected after pause")
	}
	_, statusOut := doJSON(t, srv, http.MethodGet, base+"/status", testSuperadmin, nil)
	if statusOut["paused"] != true {
		t.Fatalf("status paused = %v, want true", statusOut["paused"])
	}

	// Resume works while socket is disconnected (paused).
	rec, out = doJSON(t, srv, http.MethodPost, base+"/resume", testSuperadmin, nil)
	if rec.Code != http.StatusOK || out["paused"] != false {
		t.Fatalf("resume: %d %v", rec.Code, out)
	}
	if !fc.IsSocketConnected() {
		t.Fatal("expected socket reconnected after resume")
	}

	// App-state resync incremental & snapshot.
	rec, out = doJSON(t, srv, http.MethodPost, base+"/appstate/resync", testSuperadmin, map[string]any{
		"collections": []string{"critical_block", "regular", "regular"},
		"mode":        "snapshot",
	})
	if rec.Code != http.StatusOK || out["all_synced"] != true {
		t.Fatalf("appstate_resync: %d %v", rec.Code, out)
	}
	if got := fc.recorded(); !slices.Contains(got, "ResyncAppState|critical_block,regular|true") {
		t.Fatalf("expected ResyncAppState call, got %v", got)
	}
}

func TestOperationsDeferred501Routes(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, _ := newTestServerWithDriver(t, drv)
	setupConnectedSession(t, drv, srv, "op-def")
	const base = "/api/v1/sessions/op-def"

	cases := []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/spam/report", map[string]any{"message_id": "M1", "message_timestamp": 1700000000}},
		{http.MethodPost, "/tctoken/issue", map[string]any{"jids": []string{"559999999999@s.whatsapp.net"}}},
		{http.MethodGet, "/tctoken/list", nil},
		{http.MethodDelete, "/tctoken/expired", nil},
		{http.MethodGet, "/tctoken/559999999999@s.whatsapp.net", nil},
	}
	for _, tc := range cases {
		if rec, _ := doJSON(t, srv, tc.method, base+tc.path, "", tc.body); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s no token: %d", tc.method, tc.path, rec.Code)
		}
		if rec, _ := doJSON(t, srv, tc.method, "/api/v1/sessions/missing"+tc.path, testSuperadmin, tc.body); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s unknown session: %d", tc.method, tc.path, rec.Code)
		}
		if rec, _ := doJSON(t, srv, tc.method, base+tc.path, testSuperadmin, tc.body); rec.Code != http.StatusNotImplemented {
			t.Errorf("%s %s: got %d, want 501 (%s)", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
}

func TestSliceOpenAPIContract(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "api", "openapi.json"))
	if err != nil {
		t.Fatalf("read api/openapi.json: %v", err)
	}
	var frozen frozenSpec
	if err := json.Unmarshal(raw, &frozen); err != nil {
		t.Fatalf("parse api/openapi.json: %v", err)
	}

	sliceOps := map[string]string{
		"create_label":         "labels",
		"delete_label":         "labels",
		"add_chat_label":       "labels",
		"remove_chat_label":    "labels",
		"add_message_label":    "labels",
		"remove_message_label": "labels",
		"set_quick_reply":      "labels",
		"delete_quick_reply":   "labels",
		"set_link_previews":    "labels",
		"appstate_resync":      "operations",
		"get_history_sync":     "operations",
		"set_history_sync":     "operations",
		"pause_session":        "operations",
		"get_auto_reconnect":   "operations",
		"set_auto_reconnect":   "operations",
		"resume_session":       "operations",
		"spam_report":          "operations",
		"tctoken_prune":        "operations",
		"tctoken_issue":        "operations",
		"tctoken_list":         "operations",
		"tctoken_get":          "operations",
		"mex_mutate":           "mex",
		"mex_query":            "mex",
	}

	slicePaths := make(map[string]map[string]frozenOperation)
	count := 0
	for path, methods := range frozen.Paths {
		for method, op := range methods {
			if _, ok := sliceOps[op.OperationID]; ok {
				if slicePaths[path] == nil {
					slicePaths[path] = make(map[string]frozenOperation)
				}
				slicePaths[path][method] = op
				count++
			}
		}
	}
	if count != len(sliceOps) {
		t.Fatalf("expected %d slice operations in frozen spec, got %d", len(sliceOps), count)
	}

	srv, _ := newTestServer(t)
	diffs := checkOpenAPIContract(frozenSpec{OpenAPI: frozen.OpenAPI, Paths: slicePaths}, srv.API.OpenAPI())
	if len(diffs) > 0 {
		t.Fatalf("slice OpenAPI contract failed (%d diffs): %v", len(diffs), diffs)
	}

	doc := srv.API.OpenAPI()
	for path, methods := range slicePaths {
		pi := doc.Paths[path]
		for method, fop := range methods {
			var gotTag string
			switch method {
			case "get":
				gotTag = pi.Get.Tags[0]
			case "post":
				gotTag = pi.Post.Tags[0]
			case "put":
				gotTag = pi.Put.Tags[0]
			case "delete":
				gotTag = pi.Delete.Tags[0]
			}
			if wantTag := sliceOps[fop.OperationID]; gotTag != wantTag {
				t.Fatalf("%s tag = %q, want %q", fop.OperationID, gotTag, wantTag)
			}
		}
	}
}
