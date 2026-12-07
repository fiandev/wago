package httpapi

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func createTestSession(t *testing.T, srv *Server, id string) {
	t.Helper()
	rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions", testSuperadmin, map[string]any{"id": id})
	if rec.Code != http.StatusOK {
		t.Fatalf("create session %s failed: %d %s", id, rec.Code, rec.Body.String())
	}
}

func mintTestToken(t *testing.T, srv *Server, sessionIDs, prefixes []string, name string) (string, string) {
	t.Helper()
	payload := map[string]any{
		"session_ids":      sessionIDs,
		"session_prefixes": prefixes,
	}
	if name != "" {
		payload["name"] = name
	}
	rec, body := doJSON(t, srv, http.MethodPost, "/api/v1/tokens", testSuperadmin, payload)
	if rec.Code != http.StatusOK {
		t.Fatalf("mint token failed: %d %s", rec.Code, rec.Body.String())
	}
	return body["id"].(string), body["token"].(string)
}

func TestTokensMintScopeRevokeAndList(t *testing.T) {
	srv, a := newTestServer(t)
	createTestSession(t, srv, "s-mine")
	createTestSession(t, srv, "s-other")
	createTestSession(t, srv, "rq-mkt-a")

	// Empty session_ids and session_prefixes -> 400.
	rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/tokens", testSuperadmin, map[string]any{"session_ids": []string{}})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty scope got %d, want 400", rec.Code)
	}

	// Bad prefixes -> 400.
	for _, bad := range []string{"", "a", "ab", "rq/", "rq mkt"} {
		rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/tokens", testSuperadmin, map[string]any{"session_prefixes": []string{bad}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("bad prefix %q got %d, want 400", bad, rec.Code)
		}
	}

	// Unknown session -> 404.
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/tokens", testSuperadmin, map[string]any{"session_ids": []string{"missing"}})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown session got %d, want 404", rec.Code)
	}

	// Scoped token to s-mine.
	tokID, tok := mintTestToken(t, srv, []string{"s-mine"}, nil, "mobile-app")
	rec, _ = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/s-mine", tok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("own session got %d, want 200", rec.Code)
	}
	rec, _ = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/s-other", tok, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("other session got %d, want 403", rec.Code)
	}

	// Fleet-wide endpoints reject scoped token with 403.
	for _, p := range []string{"/api/v1/tokens", "/api/v1/sessions/search"} {
		rec, _ := doJSON(t, srv, http.MethodGet, p, tok, nil)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("fleet endpoint %s got %d, want 403", p, rec.Code)
		}
	}
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/purge", tok, map[string]any{})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("purge with scoped token got %d, want 403", rec.Code)
	}

	// Exact-only token cannot POST /sessions.
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions", tok, map[string]any{"id": "s-mine-2"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("exact-only create session got %d, want 403", rec.Code)
	}

	// List tokens never leaks raw bearer token.
	rec, listBody := doJSON(t, srv, http.MethodGet, "/api/v1/tokens", testSuperadmin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list_tokens got %d, want 200", rec.Code)
	}
	if strings.Contains(rec.Body.String(), tok) {
		t.Fatal("list_tokens leaked raw bearer value")
	}
	if int(listBody["count"].(float64)) != 1 {
		t.Fatalf("list_tokens count = %v, want 1", listBody["count"])
	}

	// Revoke token -> 200, immediate 403 on use, second revoke -> 404.
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/tokens/"+tokID+"/revoke", testSuperadmin, map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke got %d, want 200", rec.Code)
	}
	rec, _ = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/s-mine", tok, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("revoked token got %d, want 403", rec.Code)
	}
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/tokens/"+tokID+"/revoke", testSuperadmin, map[string]any{})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("second revoke got %d, want 404", rec.Code)
	}

	// Prefix token creates, reads, lists, and deletes only inside prefix.
	_, pTok := mintTestToken(t, srv, []string{"s-mine"}, []string{"rq-mkt-"}, "panel")
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions", pTok, map[string]any{"id": "rq-mkt-99"})
	if rec.Code != http.StatusOK {
		t.Fatalf("prefix create got %d, want 200: %s", rec.Code, rec.Body.String())
	}
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions", pTok, map[string]any{"id": "outside-1"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("outside prefix create got %d, want 403", rec.Code)
	}
	rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions", pTok, map[string]any{"name": "no-id"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("omitted id create got %d, want 403", rec.Code)
	}
	rec, sessList := doJSON(t, srv, http.MethodGet, "/api/v1/sessions", pTok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("prefix list got %d, want 200", rec.Code)
	}
	// Should see s-mine, rq-mkt-a, rq-mkt-99 (3 sessions), not s-other.
	if int(sessList["total"].(float64)) != 3 {
		t.Fatalf("prefix list total = %v, want 3", sessList["total"])
	}
	rec, _ = doJSON(t, srv, http.MethodDelete, "/api/v1/sessions/rq-mkt-99", pTok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("prefix delete got %d, want 200", rec.Code)
	}

	// Unscoped JWT still reaches everything.
	unscoped, err := a.Auth.GenerateToken("boot", "superadmin", time.Hour, nil)
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	rec, _ = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/s-other", unscoped, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("unscoped JWT got %d, want 200", rec.Code)
	}
}
