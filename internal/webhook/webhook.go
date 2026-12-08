package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/netguard"
)

// SignatureVersion is sent in X-Webhook-Signature-Version.
const SignatureVersion = "v2"

const (
	circuitOpenThreshold = 25
	circuitProbeTimeout  = 600 * time.Second
	circuitBaseCooldown  = 300 * time.Second
	circuitMaxCooldown   = 3600 * time.Second
)

// SignPayload computes HMAC-SHA256 over "{timestamp}.{rawBody}" and returns "sha256=<hex>".
func SignPayload(secret string, timestamp int64, rawBody string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = fmt.Fprintf(mac, "%d.%s", timestamp, rawBody)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// RetryDelay returns the backoff before attempt n (0-based):
// 0 -> 0s, 1 -> 5s, 2 -> 30s, 3 -> 60s, 4 -> 120s, 5 -> 240s, >=6 -> 300s.
func RetryDelay(attempt int) time.Duration {
	switch {
	case attempt <= 0:
		return 0
	case attempt == 1:
		return 5 * time.Second
	case attempt == 2:
		return 30 * time.Second
	default:
		shift := attempt - 3
		if shift > 4 {
			shift = 4
		}
		d := (60 * time.Second) << shift
		if d > 300*time.Second {
			return 300 * time.Second
		}
		return d
	}
}

// CircuitSnapshot mirrors WebhookHealth circuit fields for /status.
type CircuitSnapshot struct {
	Open        bool
	Failures    uint32
	RetryInSecs *uint64
	LastError   *string
	Skipped     uint64
}

// DLQEntry represents an exhausted webhook delivery parked in the bounded in-memory ring.
type DLQEntry struct {
	ID         string  `json:"id"`
	SessionID  string  `json:"session_id"`
	WebhookURL string  `json:"webhook_url"`
	Event      string  `json:"event"`
	Payload    string  `json:"payload"`
	Secret     *string `json:"-"`
	LastError  string  `json:"last_error"`
	Attempts   int     `json:"attempts"`
	FailedAt   int64   `json:"failed_at"`
}

type circuitState struct {
	failures     uint32
	openedUntil  time.Time
	trips        uint32
	lastError    string
	skipped      uint64
	probeStarted time.Time
}

type deliveryJob struct {
	sessionID string
	event     string
	url       string
	secret    *string
	payload   string
}

// Config configures the bounded webhook Dispatcher.
type Config struct {
	MaxAttempts   int
	RetryOn4xx    bool
	DLQCapacity   int
	Workers       int
	AllowInternal bool
	Logger       *slog.Logger
	OnDLQ        func(ctx context.Context, sessionID, url, event, payload, lastErr string, attempts int)
	OnEvent      func(sessionID, event, noteJSON string)
	OnDelivered  func(result string)
	OnDropped    func(reason string)
	OnQueueDepth func(depth int)
}

// Dispatcher delivers webhook events with a bounded worker pool, HMAC v2 signing,
// exponential retries, per-URL circuit breaking, and bounded per-session DLQ.
type Dispatcher struct {
	cfg          Config
	httpClient   *http.Client
	retryDelayFn func(int) time.Duration
	nowFn        func() time.Time
	queue        chan deliveryJob

	mu       sync.Mutex
	circuits map[string]*circuitState
	dlq      map[string][]DLQEntry
}

// NewDispatcher constructs a Dispatcher with SSRF-safe HTTP client by default.
func NewDispatcher(cfg Config) *Dispatcher {
	if cfg.MaxAttempts < 1 {
		cfg.MaxAttempts = 3
	}
	if cfg.DLQCapacity < 1 {
		cfg.DLQCapacity = 100
	}
	if cfg.Workers < 1 {
		cfg.Workers = 16
	}
	qCap := cfg.Workers * 64
	if qCap < 256 {
		qCap = 256
	}
	httpClient := netguard.NewSafeHTTPClient(10 * time.Second)
	if cfg.AllowInternal {
		httpClient = netguard.NewInternalHTTPClient(10 * time.Second)
	}
	return &Dispatcher{
		cfg:          cfg,
		httpClient:   httpClient,
		retryDelayFn: RetryDelay,
		nowFn:        time.Now,
		queue:        make(chan deliveryJob, qCap),
		circuits:     make(map[string]*circuitState),
		dlq:          make(map[string][]DLQEntry),
	}
}

// SetHTTPClient overrides the HTTP client (intended for httptest in unit/integration tests).
func (d *Dispatcher) SetHTTPClient(c *http.Client) {
	d.httpClient = c
}

// SetRetryDelayFn overrides the retry delay schedule (intended for fast tests).
func (d *Dispatcher) SetRetryDelayFn(fn func(int) time.Duration) {
	d.retryDelayFn = fn
}

// SetNowFn overrides the clock (intended for circuit cooldown tests).
func (d *Dispatcher) SetNowFn(fn func() time.Time) {
	d.nowFn = fn
}

// Start launches the bounded worker pool and blocks until ctx is cancelled.
func (d *Dispatcher) Start(ctx context.Context) {
	var wg sync.WaitGroup
	for i := 0; i < d.cfg.Workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case job := <-d.queue:
					if d.cfg.OnQueueDepth != nil {
						d.cfg.OnQueueDepth(len(d.queue))
					}
					d.DeliverSync(ctx, job.sessionID, job.event, job.url, job.secret, job.payload)
				}
			}
		}()
	}
	<-ctx.Done()
	wg.Wait()
}

// Enqueue filters webhooks and enqueues matching deliveries without blocking the caller.
func (d *Dispatcher) Enqueue(sessionID, event string, webhooks []model.WebhookConfig, payload string) {
	for _, wh := range webhooks {
		if !wh.Enabled || !webhookMatches(wh.Events, event) {
			continue
		}
		if !d.CircuitAllows(wh.URL) {
			d.noteSkipped(wh.URL)
			continue
		}
		select {
		case d.queue <- deliveryJob{
			sessionID: sessionID,
			event:     event,
			url:       wh.URL,
			secret:    wh.Secret,
			payload:   payload,
		}:
			if d.cfg.OnQueueDepth != nil {
				d.cfg.OnQueueDepth(len(d.queue))
			}
		default:
			if d.cfg.OnDropped != nil {
				d.cfg.OnDropped("webhook_queue_full")
			}
			if d.cfg.Logger != nil {
				d.cfg.Logger.Warn("webhook queue full; dropping event", "session_id", sessionID, "event", event)
			}
		}
	}
}

// EnqueueSingle enqueues a single delivery job (e.g. DLQ replay).
func (d *Dispatcher) EnqueueSingle(sessionID, event, url string, secret *string, payload string) bool {
	select {
	case d.queue <- deliveryJob{
		sessionID: sessionID,
		event:     event,
		url:       url,
		secret:    secret,
		payload:   payload,
	}:
		if d.cfg.OnQueueDepth != nil {
			d.cfg.OnQueueDepth(len(d.queue))
		}
		return true
	default:
		return false
	}
}

// QueueDepth returns the current number of queued delivery jobs.
func (d *Dispatcher) QueueDepth() int {
	return len(d.queue)
}

func webhookMatches(evs []model.WebhookEvent, event string) bool {
	for _, e := range evs {
		if e.Matches(event) {
			return true
		}
	}
	return false
}

// DeliverSync executes one full delivery with retries, circuit updates, and DLQ fallback.
func (d *Dispatcher) DeliverSync(ctx context.Context, sessionID, event, url string, secret *string, payload string) bool {
	maxAttempts := d.cfg.MaxAttempts
	if maxAttempts < 1 {
		maxAttempts = 1
	}

	var lastErr string
	for attempt := 0; attempt < maxAttempts; attempt++ {
		delay := d.retryDelayFn(attempt)
		if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return false
			case <-timer.C:
			}
		}

		ts := d.nowFn().UTC().Unix()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewBufferString(payload))
		if err != nil {
			lastErr = err.Error()
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Webhook-Timestamp", strconv.FormatInt(ts, 10))
		req.Header.Set("X-Webhook-Signature-Version", SignatureVersion)
		if secret != nil && *secret != "" {
			req.Header.Set("X-Webhook-Signature", SignPayload(*secret, ts, payload))
		}

		resp, err := d.httpClient.Do(req)
		if err != nil {
			lastErr = err.Error()
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if d.recordSuccess(url) && d.cfg.OnEvent != nil {
				note, _ := json.Marshal(map[string]any{"url": url})
				d.cfg.OnEvent(sessionID, "webhook_resumed", string(note))
			}
			if d.cfg.OnDelivered != nil {
				d.cfg.OnDelivered("success")
			}
			return true
		}

		lastErr = fmt.Sprintf("HTTP %d", resp.StatusCode)
		is4xx := resp.StatusCode >= 400 && resp.StatusCode < 500
		if !d.cfg.RetryOn4xx && is4xx && resp.StatusCode != 408 && resp.StatusCode != 429 {
			break
		}
	}

	if lastErr == "" {
		return false
	}

	if d.cfg.OnDelivered != nil {
		d.cfg.OnDelivered("failed")
	}

	if suspended, cooldown := d.recordFailure(url, lastErr); suspended && d.cfg.OnEvent != nil {
		note, _ := json.Marshal(map[string]any{
			"url":              url,
			"retry_in_seconds": int64(cooldown.Seconds()),
			"last_error":       lastErr,
		})
		d.cfg.OnEvent(sessionID, "webhook_suspended", string(note))
	}

	d.DLQPush(DLQEntry{
		ID:         uuid.NewString(),
		SessionID:  sessionID,
		WebhookURL: url,
		Event:      event,
		Payload:    payload,
		Secret:     secret,
		LastError:  lastErr,
		Attempts:   maxAttempts,
		FailedAt:   d.nowFn().UTC().Unix(),
	})

	if d.cfg.OnDLQ != nil {
		d.cfg.OnDLQ(ctx, sessionID, url, event, payload, lastErr, maxAttempts)
	}
	return false
}

// CircuitAllows reports whether a delivery to url should be attempted now.
func (d *Dispatcher) CircuitAllows(url string) bool {
	now := d.nowFn()
	d.mu.Lock()
	defer d.mu.Unlock()
	c, ok := d.circuits[url]
	if !ok || c.openedUntil.IsZero() {
		return true
	}
	if now.Before(c.openedUntil) {
		return false
	}
	if !c.probeStarted.IsZero() && now.Sub(c.probeStarted) < circuitProbeTimeout {
		return false
	}
	c.probeStarted = now
	return true
}

// CircuitSnapshot returns a copy of the circuit state for url.
func (d *Dispatcher) CircuitSnapshot(url string) CircuitSnapshot {
	now := d.nowFn()
	d.mu.Lock()
	defer d.mu.Unlock()
	c, ok := d.circuits[url]
	if !ok {
		return CircuitSnapshot{}
	}
	snap := CircuitSnapshot{
		Failures: c.failures,
		Skipped:  c.skipped,
	}
	if c.lastError != "" {
		e := c.lastError
		snap.LastError = &e
	}
	if !c.openedUntil.IsZero() && now.Before(c.openedUntil) {
		snap.Open = true
		rem := uint64(c.openedUntil.Sub(now).Seconds())
		snap.RetryInSecs = &rem
	}
	return snap
}

// OpenCircuitsCount returns the number of URLs currently in the open circuit state.
func (d *Dispatcher) OpenCircuitsCount() int {
	now := d.nowFn()
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for _, c := range d.circuits {
		if !c.openedUntil.IsZero() && now.Before(c.openedUntil) {
			n++
		}
	}
	return n
}

// ResetCircuit clears circuit state for url.
func (d *Dispatcher) ResetCircuit(url string) {
	d.mu.Lock()
	delete(d.circuits, url)
	d.mu.Unlock()
}

// ReenableAllOpenCircuits resets every currently open circuit and returns their URLs.
func (d *Dispatcher) ReenableAllOpenCircuits() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var reset []string
	for u, c := range d.circuits {
		if !c.openedUntil.IsZero() {
			reset = append(reset, u)
			delete(d.circuits, u)
		}
	}
	return reset
}

func (d *Dispatcher) noteSkipped(url string) {
	d.mu.Lock()
	if c, ok := d.circuits[url]; ok {
		c.skipped++
	}
	d.mu.Unlock()
}

func (d *Dispatcher) recordSuccess(url string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	c, ok := d.circuits[url]
	if !ok {
		return false
	}
	wasSuspended := !c.openedUntil.IsZero()
	c.failures = 0
	c.openedUntil = time.Time{}
	c.trips = 0
	c.lastError = ""
	c.probeStarted = time.Time{}
	return wasSuspended
}

func (d *Dispatcher) recordFailure(url, errMsg string) (bool, time.Duration) {
	now := d.nowFn()
	if len(errMsg) > 200 {
		errMsg = errMsg[:200]
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	c, ok := d.circuits[url]
	if !ok {
		c = &circuitState{}
		d.circuits[url] = c
	}
	c.lastError = errMsg
	if !c.openedUntil.IsZero() {
		if c.probeStarted.IsZero() {
			return false, 0
		}
		c.probeStarted = time.Time{}
		c.trips++
		cd := webhookCooldown(c.trips)
		c.openedUntil = now.Add(cd)
		return true, cd
	}
	c.failures++
	if c.failures < circuitOpenThreshold {
		return false, 0
	}
	cd := webhookCooldown(c.trips)
	c.openedUntil = now.Add(cd)
	return true, cd
}

func webhookCooldown(trips uint32) time.Duration {
	if trips > 4 {
		trips = 4
	}
	cd := circuitBaseCooldown << trips
	if cd > circuitMaxCooldown {
		return circuitMaxCooldown
	}
	return cd
}

// DLQPush appends an entry to the session's bounded DLQ ring.
func (d *Dispatcher) DLQPush(entry DLQEntry) {
	d.mu.Lock()
	defer d.mu.Unlock()
	ring := d.dlq[entry.SessionID]
	for len(ring) >= d.cfg.DLQCapacity {
		ring = ring[1:]
	}
	d.dlq[entry.SessionID] = append(ring, entry)
}

// DLQList returns the session's DLQ entries newest first.
func (d *Dispatcher) DLQList(sessionID string) []DLQEntry {
	d.mu.Lock()
	defer d.mu.Unlock()
	ring := d.dlq[sessionID]
	out := make([]DLQEntry, 0, len(ring))
	for i := len(ring) - 1; i >= 0; i-- {
		out = append(out, ring[i])
	}
	return out
}

// DLQTake removes and returns one DLQ entry by ID.
func (d *Dispatcher) DLQTake(sessionID, entryID string) (DLQEntry, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	ring := d.dlq[sessionID]
	for i, e := range ring {
		if e.ID == entryID {
			d.dlq[sessionID] = append(ring[:i], ring[i+1:]...)
			return e, true
		}
	}
	return DLQEntry{}, false
}

// PurgeSession removes in-memory DLQ entries for sessionID.
func (d *Dispatcher) PurgeSession(sessionID string) {
	d.mu.Lock()
	delete(d.dlq, sessionID)
	d.mu.Unlock()
}
