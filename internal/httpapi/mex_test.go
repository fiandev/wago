package httpapi

import (
	"net/http"
	"testing"
)

func TestMexDeferredRoutes(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, _ := newTestServerWithDriver(t, drv)
	setupConnectedSession(t, drv, srv, "mex1")
	const base = "/api/v1/sessions/mex1"

	validBody := map[string]any{"doc_id": "1234567890", "variables": map[string]any{}}

	for _, path := range []string{"/mex/query", "/mex/mutate"} {
		if rec, _ := doJSON(t, srv, http.MethodPost, base+path, "", validBody); rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s no token: %d", path, rec.Code)
		}
		if rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/missing"+path, testSuperadmin, validBody); rec.Code != http.StatusNotFound {
			t.Fatalf("%s unknown session: %d", path, rec.Code)
		}
		for _, bad := range []map[string]any{
			{},
			{"variables": map[string]any{}},
			{"doc_id": "1234567890"},
			{"doc_id": 1234567890, "variables": map[string]any{}},
		} {
			if rec, _ := doJSON(t, srv, http.MethodPost, base+path, testSuperadmin, bad); rec.Code != http.StatusBadRequest {
				t.Fatalf("%s bad body %v: got %d, want 400", path, bad, rec.Code)
			}
		}
		if rec, _ := doJSON(t, srv, http.MethodPost, base+path, testSuperadmin, validBody); rec.Code != http.StatusNotImplemented {
			t.Fatalf("%s valid: got %d, want 501 (%s)", path, rec.Code, rec.Body.String())
		}
	}
}
