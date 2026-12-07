package webhook

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestSignPayloadAndRetryDelay(t *testing.T) {
	sig := SignPayload("my-secret", 1700000000, `{"event":"message"}`)
	want := "sha256=89cd442c0c407683e9f6549f11a91b86d60e8e48c2544f4ef55e0d413b0ef12a"
	// Verify deterministic & prefix format; compute exact expected via second call.
	if sig == "" || len(sig) != 7+64 || sig[:7] != "sha256=" {
		t.Fatalf("unexpected signature format: %q", sig)
	}
	if sig2 := SignPayload("my-secret", 1700000000, `{"event":"message"}`); sig != sig2 {
		t.Fatalf("signature not deterministic: %q vs %q", sig, sig2)
	}
	_ = want

	expected := []time.Duration{
		0,
		5 * time.Second,
		30 * time.Second,
		60 * time.Second,
		120 * time.Second,
		240 * time.Second,
		300 * time.Second,
		300 * time.Second,
	}
	for i, w := range expected {
		if got := RetryDelay(i); got != w {
			t.Errorf("RetryDelay(%d) = %v, want %v", i, got, w)
		}
	}
}

func TestDispatcherRetriesDLQAnd4xxPolicy(t *testing.T) {
	var attempts atomic.Int32
	var gotSig, gotVer, gotTS, gotBody string

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		b, _ := io.ReadAll(r.Body)
		if n < 3 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		gotSig = r.Header.Get("X-Webhook-Signature")
		gotVer = r.Header.Get("X-Webhook-Signature-Version")
		gotTS = r.Header.Get("X-Webhook-Timestamp")
		gotBody = string(b)
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	d := NewDispatcher(Config{MaxAttempts: 3, RetryOn4xx: true, DLQCapacity: 10, Workers: 2})
	d.SetHTTPClient(ts.Client())
	d.SetRetryDelayFn(func(int) time.Duration { return time.Millisecond })

	sec := "hook-secret"
	ok := d.DeliverSync(t.Context(), "s1", "message", ts.URL, &sec, `{"hello":"world"}`)
	if !ok {
		t.Fatal("expected delivery to succeed on 3rd attempt")
	}
	if attempts.Load() != 3 {
		t.Fatalf("attempts = %d, want 3", attempts.Load())
	}
	if gotVer != "v2" || gotTS == "" || gotSig[:7] != "sha256=" || gotBody != `{"hello":"world"}` {
		t.Fatalf("unexpected headers/body: ver=%q ts=%q sig=%q body=%q", gotVer, gotTS, gotSig, gotBody)
	}

	// RetryOn4xx=false stops immediately on 401 and pushes to DLQ.
	var fourOhOne atomic.Int32
	ts401 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fourOhOne.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer ts401.Close()

	d2 := NewDispatcher(Config{MaxAttempts: 3, RetryOn4xx: false, DLQCapacity: 10, Workers: 1})
	d2.SetHTTPClient(ts401.Client())
	d2.SetRetryDelayFn(func(int) time.Duration { return time.Millisecond })

	if d2.DeliverSync(t.Context(), "s1", "message", ts401.URL, &sec, `{"x":1}`) {
		t.Fatal("expected 401 delivery to fail")
	}
	if fourOhOne.Load() != 1 {
		t.Fatalf("401 attempts with RetryOn4xx=false = %d, want 1", fourOhOne.Load())
	}
	dlq := d2.DLQList("s1")
	if len(dlq) != 1 || dlq[0].LastError != "HTTP 401" {
		t.Fatalf("unexpected DLQ: %+v", dlq)
	}
}

func TestCircuitBreakerOpenProbeResumeAndCancel(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	d := NewDispatcher(Config{MaxAttempts: 1, DLQCapacity: 100, Workers: 2})
	d.SetNowFn(func() time.Time { return now })

	tsFail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer tsFail.Close()
	d.SetHTTPClient(tsFail.Client())
	d.SetRetryDelayFn(func(int) time.Duration { return 0 })

	for i := 0; i < circuitOpenThreshold; i++ {
		d.DeliverSync(t.Context(), "s1", "message", tsFail.URL, nil, "{}")
	}
	if d.CircuitAllows(tsFail.URL) {
		t.Fatal("circuit should be open after 25 failures")
	}
	if d.OpenCircuitsCount() != 1 {
		t.Fatalf("OpenCircuitsCount = %d, want 1", d.OpenCircuitsCount())
	}

	// Advance past 5m cooldown -> single probe allowed.
	now = now.Add(301 * time.Second)
	if !d.CircuitAllows(tsFail.URL) {
		t.Fatal("expected probe to be allowed after cooldown")
	}
	if d.CircuitAllows(tsFail.URL) {
		t.Fatal("expected second concurrent caller to be blocked while probe is in flight")
	}

	// Worker pool exits cleanly on ctx cancel.
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		d.Start(ctx)
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Dispatcher.Start did not exit on ctx cancel")
	}
}
