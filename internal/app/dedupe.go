package app

import "sync"

const defaultRecentIDsCapacity = 4096

// RecentIDs is a bounded FIFO set used to deduplicate inbound WhatsApp message IDs per session.
type RecentIDs struct {
	mu    sync.Mutex
	cap   int
	ring  []string
	idx   int
	count int
	set   map[string]struct{}
}

// NewRecentIDs creates a bounded deduplication ring with the given capacity (default 4096 if <= 0).
func NewRecentIDs(capacity int) *RecentIDs {
	if capacity <= 0 {
		capacity = defaultRecentIDsCapacity
	}
	return &RecentIDs{
		cap:  capacity,
		ring: make([]string, capacity),
		set:  make(map[string]struct{}, capacity),
	}
}

// FirstSighting records key and returns true if it has not been seen in the active window.
func (r *RecentIDs) FirstSighting(key string) bool {
	if r == nil || key == "" {
		return true
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.set[key]; exists {
		return false
	}
	if r.count == r.cap {
		evict := r.ring[r.idx]
		delete(r.set, evict)
	} else {
		r.count++
	}
	r.ring[r.idx] = key
	r.set[key] = struct{}{}
	r.idx = (r.idx + 1) % r.cap
	return true
}
