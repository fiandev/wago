package app

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/wa"
)

// SessionRuntime holds the live in-memory state for one WhatsApp session.
type SessionRuntime struct {
	ID          string
	StoragePath string

	mu                sync.RWMutex
	client            wa.SessionClient
	clientCancel      context.CancelFunc
	status            model.SessionStatus
	qrCodes           []string
	pairCode          *string
	pairState         model.PairStatus
	logoutHistory     []int64
	reconnectingSince *int64
	lockCooldownUntil *int64
	lockStrikes       uint32
	webhooks          []model.WebhookConfig

	AutoReconnectPref        atomic.Bool
	SkipHistorySyncPref      atomic.Bool
	Paused                   atomic.Bool
	MessagesForwarded        atomic.Uint64
	LastMessageForwardedAt   atomic.Int64

	subMu       sync.Mutex
	subscribers map[uint64]chan string
	nextSubID   uint64

	newChatMu sync.Mutex
	RecentIDs *RecentIDs
}

// NewSessionRuntime initializes a SessionRuntime with waxum defaults.
func NewSessionRuntime(id, storagePath string) *SessionRuntime {
	sr := &SessionRuntime{
		ID:          id,
		StoragePath: storagePath,
		status:      model.StatusDisconnected,
		subscribers: make(map[uint64]chan string),
		RecentIDs:   NewRecentIDs(defaultRecentIDsCapacity),
	}
	sr.AutoReconnectPref.Store(true)
	return sr
}

// SubscribeEvents returns a bounded event channel and an unsubscribe callback.
func (s *SessionRuntime) SubscribeEvents() (<-chan string, func()) {
	s.subMu.Lock()
	defer s.subMu.Unlock()
	s.nextSubID++
	id := s.nextSubID
	ch := make(chan string, 32)
	s.subscribers[id] = ch
	return ch, func() {
		s.subMu.Lock()
		if c, ok := s.subscribers[id]; ok {
			delete(s.subscribers, id)
			close(c)
		}
		s.subMu.Unlock()
	}
}

// BroadcastEvent sends a JSON event payload to all non-full subscribers without blocking.
func (s *SessionRuntime) BroadcastEvent(payload string) {
	s.subMu.Lock()
	defer s.subMu.Unlock()
	for _, ch := range s.subscribers {
		select {
		case ch <- payload:
		default:
		}
	}
}

// GetClient returns the currently installed wa.SessionClient, if any.
func (s *SessionRuntime) GetClient() wa.SessionClient {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.client
}

// SetClient installs a new client and its cancel func, returning the previous cancel func if any.
func (s *SessionRuntime) SetClient(c wa.SessionClient, cancel context.CancelFunc) {
	s.mu.Lock()
	oldCancel := s.clientCancel
	s.client = c
	s.clientCancel = cancel
	s.mu.Unlock()
	if oldCancel != nil {
		oldCancel()
	}
}

// IsCurrentClient reports whether c is the exact client instance currently installed.
func (s *SessionRuntime) IsCurrentClient(c wa.SessionClient) bool {
	if c == nil {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.client == c
}

// IsAlive reports true iff a client is installed and both socket-connected and logged in.
func (s *SessionRuntime) IsAlive() bool {
	s.mu.RLock()
	c := s.client
	s.mu.RUnlock()
	return c != nil && c.IsSocketConnected() && c.IsLoggedIn()
}

// SocketAlive reports true iff a client is installed and its underlying socket is connected.
func (s *SessionRuntime) SocketAlive() bool {
	s.mu.RLock()
	c := s.client
	s.mu.RUnlock()
	return c != nil && c.IsSocketConnected()
}

// GetStatus returns the raw cached SessionStatus.
func (s *SessionRuntime) GetStatus() model.SessionStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.status
}

// SetStatus updates the cached SessionStatus.
func (s *SessionRuntime) SetStatus(st model.SessionStatus) {
	s.mu.Lock()
	s.status = st
	s.mu.Unlock()
}

// EffectiveStatus reconciles cached LoggedIn against live socket liveness.
func (s *SessionRuntime) EffectiveStatus() model.SessionStatus {
	st := s.GetStatus()
	if st == model.StatusLoggedIn && !s.IsAlive() {
		return model.StatusConnecting
	}
	return st
}

// GetQRCodes returns a copy of the active QR frames.
func (s *SessionRuntime) GetQRCodes() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, len(s.qrCodes))
	copy(out, s.qrCodes)
	return out
}

// SetQRCodes replaces the active QR frames.
func (s *SessionRuntime) SetQRCodes(codes []string) {
	s.mu.Lock()
	s.qrCodes = append([]string(nil), codes...)
	s.mu.Unlock()
}

// GetPairCode returns the active phone pairing code, if any.
func (s *SessionRuntime) GetPairCode() *string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.pairCode == nil {
		return nil
	}
	v := *s.pairCode
	return &v
}

// SetPairCode updates the active phone pairing code.
func (s *SessionRuntime) SetPairCode(code *string) {
	s.mu.Lock()
	if code == nil {
		s.pairCode = nil
	} else {
		v := *code
		s.pairCode = &v
	}
	s.mu.Unlock()
}

// GetPairState returns a snapshot of pairing telemetry.
func (s *SessionRuntime) GetPairState() model.PairStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.pairState
}

// UpdatePairState mutates pairing telemetry under lock.
func (s *SessionRuntime) UpdatePairState(fn func(*model.PairStatus)) {
	s.mu.Lock()
	fn(&s.pairState)
	s.mu.Unlock()
}

// ClearPairState resets pairing telemetry.
func (s *SessionRuntime) ClearPairState() {
	s.mu.Lock()
	s.pairState = model.PairStatus{}
	s.mu.Unlock()
}

// MarkReconnectingNow records the start of an unplanned reconnect window if not already set.
func (s *SessionRuntime) MarkReconnectingNow() {
	s.mu.Lock()
	if s.reconnectingSince == nil {
		now := time.Now().UTC().Unix()
		s.reconnectingSince = &now
	}
	s.mu.Unlock()
}

// ClearReconnecting clears the unplanned reconnect window.
func (s *SessionRuntime) ClearReconnecting() {
	s.mu.Lock()
	s.reconnectingSince = nil
	s.mu.Unlock()
}

// ReconnectingForSecs returns seconds elapsed since reconnect started, or (0, false).
func (s *SessionRuntime) ReconnectingForSecs() (int64, bool) {
	s.mu.RLock()
	since := s.reconnectingSince
	s.mu.RUnlock()
	if since == nil {
		return 0, false
	}
	d := time.Now().UTC().Unix() - *since
	if d < 0 {
		d = 0
	}
	return d, true
}

// RecordLockCooldown applies the next step of schedule and returns (cooldownSecs, cooldownUntil).
func (s *SessionRuntime) RecordLockCooldown(schedule []int64) (int64, int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lockStrikes++
	idx := int(s.lockStrikes) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(schedule) {
		idx = len(schedule) - 1
	}
	secs := int64(300)
	if len(schedule) > 0 {
		secs = schedule[idx]
	}
	until := time.Now().UTC().Unix() + secs
	s.lockCooldownUntil = &until
	return secs, until
}

// ClearLockCooldown resets lock cooldown and strike count.
func (s *SessionRuntime) ClearLockCooldown() {
	s.mu.Lock()
	s.lockCooldownUntil = nil
	s.lockStrikes = 0
	s.mu.Unlock()
}

// LockCooldownRemaining returns remaining cooldown seconds if locked.
func (s *SessionRuntime) LockCooldownRemaining() (int64, bool) {
	s.mu.RLock()
	until := s.lockCooldownUntil
	s.mu.RUnlock()
	if until == nil {
		return 0, false
	}
	rem := *until - time.Now().UTC().Unix()
	if rem > 0 {
		return rem, true
	}
	return 0, false
}

// ClearLogoutHistory clears recorded logout timestamps.
func (s *SessionRuntime) ClearLogoutHistory() {
	s.mu.Lock()
	s.logoutHistory = nil
	s.mu.Unlock()
}

// RecordLogoutAndShouldPurge records a logout and returns true if >=3 occurred in 600s.
func (s *SessionRuntime) RecordLogoutAndShouldPurge() bool {
	const windowSecs = 600
	const threshold = 3
	now := time.Now().UTC().Unix()
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.logoutHistory[:0]
	for _, ts := range s.logoutHistory {
		if now-ts < windowSecs {
			kept = append(kept, ts)
		}
	}
	kept = append(kept, now)
	s.logoutHistory = kept
	return len(kept) >= threshold
}

// SetWebhooks stores the in-memory webhook list for status diagnostics.
func (s *SessionRuntime) SetWebhooks(wh []model.WebhookConfig) {
	s.mu.Lock()
	s.webhooks = append([]model.WebhookConfig(nil), wh...)
	s.mu.Unlock()
}

// AddWebhook appends a webhook config to the in-memory list.
func (s *SessionRuntime) AddWebhook(wh model.WebhookConfig) {
	s.mu.Lock()
	s.webhooks = append(s.webhooks, wh)
	s.mu.Unlock()
}

// GetWebhooks returns a copy of registered webhooks for this session.
func (s *SessionRuntime) GetWebhooks() []model.WebhookConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.WebhookConfig, len(s.webhooks))
	copy(out, s.webhooks)
	return out
}

// SessionRegistry is a concurrency-safe map of session IDs to runtimes.
type SessionRegistry struct {
	mu       sync.RWMutex
	sessions map[string]*SessionRuntime
}

// NewSessionRegistry creates an empty SessionRegistry.
func NewSessionRegistry() *SessionRegistry {
	return &SessionRegistry{
		sessions: make(map[string]*SessionRuntime),
	}
}

// Get returns the runtime for id, or nil if absent.
func (r *SessionRegistry) Get(id string) *SessionRuntime {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.sessions[id]
}

// GetOrCreate returns the existing runtime or creates and stores a new one.
func (r *SessionRegistry) GetOrCreate(id, storagePath string) *SessionRuntime {
	r.mu.Lock()
	defer r.mu.Unlock()
	if rt, ok := r.sessions[id]; ok {
		return rt
	}
	rt := NewSessionRuntime(id, storagePath)
	r.sessions[id] = rt
	return rt
}

// Remove deletes id from the registry.
func (r *SessionRegistry) Remove(id string) {
	r.mu.Lock()
	delete(r.sessions, id)
	r.mu.Unlock()
}

// Snapshot returns a slice of all currently registered runtimes.
func (r *SessionRegistry) Snapshot() []*SessionRuntime {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*SessionRuntime, 0, len(r.sessions))
	for _, rt := range r.sessions {
		out = append(out, rt)
	}
	return out
}
