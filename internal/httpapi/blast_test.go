package httpapi

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/fiandev/wago/internal/app"
)

func startBlastWorker(t *testing.T, a *app.App) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		a.RunBlastWorker(ctx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
}

func waitBlastStatus(t *testing.T, srv *Server, sid, id string, want ...string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var out map[string]any
	for time.Now().Before(deadline) {
		rec, o := doJSON(t, srv, http.MethodGet, "/api/v1/sessions/"+sid+"/blasts/"+id, testSuperadmin, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("get blast: %d %s", rec.Code, rec.Body.String())
		}
		out = o
		for _, w := range want {
			if o["status"] == w {
				return o
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("blast %s never reached %v; last=%v", id, want, out)
	return nil
}

func TestBlastCreateValidation(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, _ := newTestServerWithDriver(t, drv)
	setupConnectedSession(t, drv, srv, "bv")

	body := map[string]any{"endpoint": "text", "body": map[string]any{"to": "x", "text": "hi"}, "recipients": []string{"628111111111"}}

	if rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/bv/blast", "", body); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", rec.Code)
	}
	if rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/nope/blast", testSuperadmin, body); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown session: %d %s", rec.Code, rec.Body.String())
	}
	cases := map[string]map[string]any{
		"unknown endpoint": {"endpoint": "nope", "body": map[string]any{}, "recipients": []string{"628111111111"}},
		"bad body shape":   {"endpoint": "text", "body": map[string]any{"to": "x"}, "recipients": []string{"628111111111"}},
		"empty recipients": {"endpoint": "text", "body": map[string]any{"to": "x", "text": "hi"}, "recipients": []string{}},
		"bad recipient":    {"endpoint": "text", "body": map[string]any{"to": "x", "text": "hi"}, "recipients": []string{"not-a-jid"}},
	}
	for name, c := range cases {
		rec, out := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/bv/blast", testSuperadmin, c)
		if rec.Code != http.StatusBadRequest && rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: want 400/422, got %d %s", name, rec.Code, rec.Body.String())
		}
		_ = out
	}
	for _, name := range []string{"unknown endpoint", "empty recipients", "bad recipient"} {
		rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/bv/blast", testSuperadmin, cases[name])
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: want exactly 400, got %d", name, rec.Code)
		}
	}
}

func TestBlastRunsAndCounts(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, a := newTestServerWithDriver(t, drv)
	a.Config.BlastPoll = 10 * time.Millisecond
	fc := setupConnectedSession(t, drv, srv, "br")

	rec, out := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/br/blast", testSuperadmin, map[string]any{
		"endpoint":   "text",
		"body":       map[string]any{"to": "ignored", "text": "hello all", "send_at": "2099-01-01T00:00:00Z"},
		"recipients": []string{"628111111111", "+628222222222", "628111111111@s.whatsapp.net"},
		"delay_ms":   0,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	if out["total"] != float64(2) || out["skipped_dup"] != float64(1) || out["status"] != "pending" {
		t.Fatalf("unexpected create response: %v", out)
	}
	id := out["job_id"].(string)

	startBlastWorker(t, a)
	job := waitBlastStatus(t, srv, "br", id, "completed", "completed_with_failures")
	if job["status"] != "completed" || job["sent_count"] != float64(2) || job["failed_count"] != float64(0) || job["dlq_count"] != float64(0) {
		t.Fatalf("unexpected job: %v", job)
	}

	fc.mu.Lock()
	sent := len(fc.sentTexts)
	var tos []string
	for _, c := range fc.sentTexts {
		tos = append(tos, c.To)
	}
	fc.mu.Unlock()
	if sent != 2 {
		t.Fatalf("expected 2 sends, got %d (%v)", sent, tos)
	}

	rec, rout := doJSON(t, srv, http.MethodGet, "/api/v1/sessions/br/blasts/"+id+"/recipients?status=sent&limit=1", testSuperadmin, nil)
	if rec.Code != http.StatusOK || rout["count"] != float64(1) {
		t.Fatalf("recipients: %d %v", rec.Code, rout)
	}
	first := rout["recipients"].([]any)[0].(map[string]any)
	if first["status"] != "sent" || first["message_id"] == nil {
		t.Fatalf("recipient not settled: %v", first)
	}

	rec, lout := doJSON(t, srv, http.MethodGet, "/api/v1/sessions/br/blasts?status=completed", testSuperadmin, nil)
	if rec.Code != http.StatusOK || lout["count"] != float64(1) {
		t.Fatalf("list: %d %v", rec.Code, lout)
	}
	rec, lout = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/other/blasts", testSuperadmin, nil)
	if rec.Code != http.StatusOK || lout["count"] != float64(0) {
		t.Fatalf("list other session: %d %v", rec.Code, lout)
	}

	// Cross-job dedup: both recipients were already sent, so a second job skips them.
	rec, out = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/br/blast", testSuperadmin, map[string]any{
		"endpoint": "text", "body": map[string]any{"to": "x", "text": "again"},
		"recipients": []string{"628111111111", "628333333333"}, "delay_ms": 0, "dedup_across_jobs": true,
	})
	if rec.Code != http.StatusOK || out["total"] != float64(1) || out["skipped_dup"] != float64(1) {
		t.Fatalf("dedup create: %d %v", rec.Code, out)
	}
	waitBlastStatus(t, srv, "br", out["job_id"].(string), "completed")
	fc.mu.Lock()
	sent = len(fc.sentTexts)
	fc.mu.Unlock()
	if sent != 3 {
		t.Fatalf("expected 3 total sends after dedup, got %d", sent)
	}
}

func TestBlastDLQAfterMaxAttempts(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, a := newTestServerWithDriver(t, drv)
	a.Config.BlastPoll = 10 * time.Millisecond
	fc := setupConnectedSession(t, drv, srv, "bd")
	fc.mu.Lock()
	fc.sendErr = errors.New("boom")
	fc.mu.Unlock()

	rec, out := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/bd/blast", testSuperadmin, map[string]any{
		"endpoint": "text", "body": map[string]any{"to": "x", "text": "hi"},
		"recipients": []string{"628111111111", "628222222222"}, "delay_ms": 0, "max_attempts": 2,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	id := out["job_id"].(string)
	startBlastWorker(t, a)
	job := waitBlastStatus(t, srv, "bd", id, "completed", "completed_with_failures")
	if job["status"] != "completed_with_failures" || job["dlq_count"] != float64(2) || job["failed_count"] != float64(4) || job["sent_count"] != float64(0) {
		t.Fatalf("unexpected job: %v", job)
	}
	_, rout := doJSON(t, srv, http.MethodGet, "/api/v1/sessions/bd/blasts/"+id+"/recipients?status=dlq", testSuperadmin, nil)
	if rout["count"] != float64(2) {
		t.Fatalf("expected 2 dlq recipients: %v", rout)
	}
	r0 := rout["recipients"].([]any)[0].(map[string]any)
	if r0["attempts"] != float64(2) || r0["last_error"] == nil {
		t.Fatalf("dlq recipient: %v", r0)
	}
}

func TestBlastCancelAndNotFound(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, _ := newTestServerWithDriver(t, drv)
	setupConnectedSession(t, drv, srv, "bc")

	rec, out := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/bc/blast", testSuperadmin, map[string]any{
		"endpoint": "text", "body": map[string]any{"to": "x", "text": "later"},
		"recipients": []string{"628111111111"}, "send_at": "2099-01-01T00:00:00Z",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	id := out["job_id"].(string)

	rec, job := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/bc/blasts/"+id+"/cancel", testSuperadmin, nil)
	if rec.Code != http.StatusOK || job["status"] != "cancelled" || job["finished_at"] == nil {
		t.Fatalf("cancel: %d %v", rec.Code, job)
	}
	if job["send_at"] != "2099-01-01T00:00:00Z" {
		t.Fatalf("send_at not round-tripped: %v", job["send_at"])
	}
	if rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/bc/blasts/"+id+"/cancel", testSuperadmin, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("re-cancel: want 400 got %d", rec.Code)
	}
	for _, path := range []string{
		"/api/v1/sessions/bc/blasts/missing",
		"/api/v1/sessions/bc/blasts/missing/recipients",
	} {
		if rec, _ = doJSON(t, srv, http.MethodGet, path, testSuperadmin, nil); rec.Code != http.StatusNotFound {
			t.Fatalf("%s: want 404 got %d", path, rec.Code)
		}
	}
	if rec, _ = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/bc/blasts/missing/cancel", testSuperadmin, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("cancel missing: want 404 got %d", rec.Code)
	}
	if rec, _ = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/other/blasts/"+id, testSuperadmin, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-session get: want 404 got %d", rec.Code)
	}
}
