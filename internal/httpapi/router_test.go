package httpapi

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/config"
	"github.com/fiandev/wago/internal/metrics"
	"github.com/fiandev/wago/internal/store"
	"github.com/fiandev/wago/internal/wa"
)

func newTestServer(t *testing.T) (*Server, *app.App) {
	return newTestServerWithDriver(t, &fakeDriver{})
}

func newTestServerWithDriver(t *testing.T, drv wa.Driver) (*Server, *app.App) {
	return newTestServerWithConfig(t, drv, nil)
}

// newTestServerWithConfig is the shared constructor: mutate the base config
// before the store and App are built (used by the Cloud test suite to point
// the Graph client at an httptest server).
func newTestServerWithConfig(t *testing.T, drv wa.Driver, mutate func(*config.Config)) (*Server, *app.App) {
	t.Helper()
	t.Setenv("WAGO_DISABLE_IPAPI", "1")
	t.Setenv("WA_LOCATION_CODE", "ID")
	t.Setenv("WA_LOCATION_COUNTRY", "Indonesia")
	t.Setenv("WA_LOCATION_CITY", "Jakarta")

	cfg := &config.Config{
		Port:                  3451,
		SQLitePath:            filepath.Join(t.TempDir(), "test.db"),
		WhatsAppStoragePath:   t.TempDir(),
		SuperadminToken:       "test-superadmin-token",
		JWTSecret:             "test-jwt-secret",
		AccountLockBackoff:    []int64{300, 900, 3600},
		ReconnectWatchdogPoll: 30 * time.Second,
		ReconnectMaxAttempts:  10,
		ReconnectMaxStuckSecs: 600,
		SessionStartupStagger: 0,
		StaleSocketSecs:       150,
		DeviceOS:              "Windows",
		DevicePlatform:        "desktop",
	}
	if mutate != nil {
		mutate(cfg)
	}
	db, err := store.Open(t.Context(), cfg)
	if err != nil {
		t.Fatalf("store.Open() error: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(t.Context()); err != nil {
		t.Fatalf("db.Migrate() error: %v", err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := app.NewWithDriver(cfg, logger, db, metrics.New(), drv, "0.17.0-dev")
	return NewRouter(a), a
}

func TestProbesAndMetrics(t *testing.T) {
	srv, _ := newTestServer(t)

	for _, path := range []string{"/health", "/livez"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		srv.Router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Body.String() != "OK" {
			t.Errorf("%s: got %d %q, want 200 OK", path, rec.Code, rec.Body.String())
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	rec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("/readyz: got %d, want 200", rec.Code)
	}
	var ready map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &ready); err != nil {
		t.Fatalf("/readyz invalid json: %v", err)
	}
	if ready["db"] != "ok" {
		t.Errorf("/readyz db = %v, want ok", ready["db"])
	}

	req = httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec = httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("/metrics: got %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "wago_sessions_total") {
		t.Errorf("/metrics missing wago_sessions_total")
	}
}

func TestDocsAndOpenAPIPublic(t *testing.T) {
	srv, _ := newTestServer(t)

	for _, path := range []string{"/openapi.json", "/api-docs/openapi.json", "/api-docs/openapi.yaml", "/swagger-ui"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		srv.Router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: got %d, want 200 (body: %s)", path, rec.Code, rec.Body.String())
		}
	}
}

func TestAuthAndInfo(t *testing.T) {
	srv, a := newTestServer(t)

	jwtTok, err := a.Auth.GenerateToken("op", "superadmin", time.Hour, nil)
	if err != nil {
		t.Fatalf("GenerateToken error: %v", err)
	}
	nonAdminTok, err := a.Auth.GenerateToken("user", "viewer", time.Hour, nil)
	if err != nil {
		t.Fatalf("GenerateToken error: %v", err)
	}

	tests := []struct {
		name     string
		authHdr  string
		cookie   string
		wantCode int
	}{
		{name: "missing token", wantCode: http.StatusUnauthorized},
		{name: "invalid token", authHdr: "Bearer bad", wantCode: http.StatusUnauthorized},
		{name: "non-superadmin role", authHdr: "Bearer " + nonAdminTok, wantCode: http.StatusForbidden},
		{name: "superadmin token", authHdr: "Bearer test-superadmin-token", wantCode: http.StatusOK},
		{name: "valid jwt", authHdr: "Bearer " + jwtTok, wantCode: http.StatusOK},
		{name: "valid console cookie", cookie: "test-superadmin-token", wantCode: http.StatusOK},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/info", nil)
			if tc.authHdr != "" {
				req.Header.Set("Authorization", tc.authHdr)
			}
			if tc.cookie != "" {
				req.AddCookie(&http.Cookie{Name: "wago_console", Value: tc.cookie})
			}
			rec := httptest.NewRecorder()
			srv.Router.ServeHTTP(rec, req)
			if rec.Code != tc.wantCode {
				t.Fatalf("got %d, want %d (body: %s)", rec.Code, tc.wantCode, rec.Body.String())
			}
			if tc.wantCode == http.StatusOK {
				var info ServerInfo
				if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
					t.Fatalf("decode ServerInfo: %v", err)
				}
				if info.Version != "0.17.0-dev" {
					t.Errorf("version = %q, want 0.17.0-dev", info.Version)
				}
				if info.Location.CountryCode == nil || *info.Location.CountryCode != "ID" {
					t.Errorf("unexpected location: %+v", info.Location)
				}
			} else {
				var env ErrorEnvelope
				if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
					t.Fatalf("decode ErrorEnvelope: %v", err)
				}
				if env.Success || env.Error.Code != tc.wantCode {
					t.Errorf("unexpected error envelope: %+v", env)
				}
			}
		})
	}
}
