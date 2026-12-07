package httpapi

import (
	"net/http"
	"sync"
	"testing"

	"github.com/fiandev/wago/internal/model"
)

func TestNewChatLimitEndpointsAndAdmission(t *testing.T) {
	srv, a := newTestServer(t)
	createTestSession(t, srv, "nc-1")

	limitPath := "/api/v1/sessions/nc-1/settings/new-chat-limit"

	// Default is off (limit: null).
	rec, body := doJSON(t, srv, http.MethodGet, limitPath, testSuperadmin, nil)
	if rec.Code != http.StatusOK || body["limit"] != nil {
		t.Fatalf("default limit = %d %v", rec.Code, body)
	}

	// Validation: 0, negative, >720h -> 400.
	for _, bad := range []map[string]any{
		{"max_new_chats": 0},
		{"max_new_chats": -3},
		{"max_new_chats": 10, "window_hours": 0},
		{"max_new_chats": 10, "window_hours": 100000},
	} {
		rec, _ := doJSON(t, srv, http.MethodPut, limitPath, testSuperadmin, bad)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("bad limit %v got %d, want 400", bad, rec.Code)
		}
	}

	// Set limit with default 24h window.
	rec, body = doJSON(t, srv, http.MethodPut, limitPath, testSuperadmin, map[string]any{"max_new_chats": 2})
	if rec.Code != http.StatusOK {
		t.Fatalf("set limit got %d %s", rec.Code, rec.Body.String())
	}
	lim := body["limit"].(map[string]any)
	if int(lim["max_new_chats"].(float64)) != 2 || int(lim["window_hours"].(float64)) != 24 {
		t.Fatalf("unexpected limit: %v", lim)
	}

	// Admit 2 new direct chats; 3rd fails with NewChatLimitError.
	j1 := "628111111111@s.whatsapp.net"
	j2 := "628222222222@s.whatsapp.net"
	j3 := "628333333333@s.whatsapp.net"
	grp := "120363000000000001@g.us"

	if err := a.AdmitNewChat(t.Context(), "nc-1", j1, j1); err != nil {
		t.Fatalf("admit 1: %v", err)
	}
	if err := a.AdmitNewChat(t.Context(), "nc-1", j2, "628222222222"); err != nil {
		t.Fatalf("admit 2: %v", err)
	}
	if err := a.AdmitNewChat(t.Context(), "nc-1", j1, j1); err != nil {
		t.Fatalf("existing chat must be allowed: %v", err)
	}
	if err := a.AdmitNewChat(t.Context(), "nc-1", grp, grp); err != nil {
		t.Fatalf("group chat must be allowed: %v", err)
	}
	err := a.AdmitNewChat(t.Context(), "nc-1", j3, j3)
	if _, ok := err.(*model.NewChatLimitError); !ok {
		t.Fatalf("expected NewChatLimitError on 3rd chat, got %v", err)
	}

	// MapError attaches Retry-After header.
	mapped := MapError(a.Logger, err)
	if mapped == nil {
		t.Fatal("expected non-nil mapped error")
	}

	// chat_exists endpoint.
	rec, ex1 := doJSON(t, srv, http.MethodGet, "/api/v1/sessions/nc-1/chats/"+j1+"/exists", testSuperadmin, nil)
	if rec.Code != http.StatusOK || ex1["exists"] != true || ex1["counts_as_new_chat"] != false {
		t.Fatalf("exists j1 = %d %v", rec.Code, ex1)
	}
	rec, ex3 := doJSON(t, srv, http.MethodGet, "/api/v1/sessions/nc-1/chats/628333333333/exists", testSuperadmin, nil)
	if rec.Code != http.StatusOK || ex3["exists"] != false || ex3["counts_as_new_chat"] != true || ex3["jid"] != j3 {
		t.Fatalf("exists j3 = %d %v", rec.Code, ex3)
	}
	rec, exGrp := doJSON(t, srv, http.MethodGet, "/api/v1/sessions/nc-1/chats/"+grp+"/exists", testSuperadmin, nil)
	if rec.Code != http.StatusOK || exGrp["counts_as_new_chat"] != false {
		t.Fatalf("exists group = %d %v", rec.Code, exGrp)
	}
	rec, _ = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/nc-1/chats/abc/exists", testSuperadmin, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid jid got %d, want 400", rec.Code)
	}

	// Delete limit -> 200, limit is null, counting continues.
	rec, body = doJSON(t, srv, http.MethodDelete, limitPath, testSuperadmin, nil)
	if rec.Code != http.StatusOK || body["limit"] != nil {
		t.Fatalf("delete limit = %d %v", rec.Code, body)
	}
	if err := a.AdmitNewChat(t.Context(), "nc-1", j3, j3); err != nil {
		t.Fatalf("after limit cleared, admit 3 failed: %v", err)
	}

	// Concurrent serialization test.
	createTestSession(t, srv, "nc-conc")
	_, _ = doJSON(t, srv, http.MethodPut, "/api/v1/sessions/nc-conc/settings/new-chat-limit", testSuperadmin, map[string]any{"max_new_chats": 5})
	var wg sync.WaitGroup
	var mu sync.Mutex
	admitted := 0
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			num := "62850000" + string(rune('0'+n/10)) + string(rune('0'+n%10)) + "@s.whatsapp.net"
			if err := a.AdmitNewChat(t.Context(), "nc-conc", num, num); err == nil {
				mu.Lock()
				admitted++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if admitted != 5 {
		t.Fatalf("concurrent admitted = %d, want 5", admitted)
	}
}
