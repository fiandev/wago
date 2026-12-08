package app

import (
	"sync"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/store"
)

const storeEventChannelCap = 256

type storeEventHub struct {
	mu     sync.Mutex
	subs   map[string]map[uint64]chan model.WireEvent
	nextID uint64
}

func newStoreEventHub() *storeEventHub {
	return &storeEventHub{
		subs: make(map[string]map[uint64]chan model.WireEvent),
	}
}

func (h *storeEventHub) subscribe(sessionID string) (<-chan model.WireEvent, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.nextID++
	id := h.nextID
	ch := make(chan model.WireEvent, storeEventChannelCap)
	if h.subs[sessionID] == nil {
		h.subs[sessionID] = make(map[uint64]chan model.WireEvent)
	}
	h.subs[sessionID][id] = ch
	return ch, func() {
		h.mu.Lock()
		if m, ok := h.subs[sessionID]; ok {
			if c, exists := m[id]; exists {
				delete(m, id)
				close(c)
			}
			if len(m) == 0 {
				delete(h.subs, sessionID)
			}
		}
		h.mu.Unlock()
	}
}

func (h *storeEventHub) publish(sessionID string, ev model.WireEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.subs[sessionID]
	for _, ch := range m {
		select {
		case ch <- ev:
		default:
			// Bounded channel: drop on full so we never block the event loop.
		}
	}
}

var (
	storeHubsMu sync.RWMutex
	storeHubs   = make(map[*App]*storeEventHub)
)

func (a *App) initStoreEvents() {
	storeHubsMu.Lock()
	storeHubs[a] = newStoreEventHub()
	storeHubsMu.Unlock()
}

func (a *App) getStoreHub() *storeEventHub {
	storeHubsMu.RLock()
	h := storeHubs[a]
	storeHubsMu.RUnlock()
	if h != nil {
		return h
	}
	storeHubsMu.Lock()
	defer storeHubsMu.Unlock()
	if h = storeHubs[a]; h == nil {
		h = newStoreEventHub()
		storeHubs[a] = h
	}
	return h
}

// SubscribeStoreEvents subscribes to bounded real-time store and presence events for sessionID.
func (a *App) SubscribeStoreEvents(sessionID string) (<-chan model.WireEvent, func()) {
	return a.getStoreHub().subscribe(sessionID)
}

// PublishStoreEvent fans out a WireEvent to all non-full subscribers for sessionID.
func (a *App) PublishStoreEvent(sessionID string, ev model.WireEvent) {
	a.getStoreHub().publish(sessionID, ev)
}

func (a *App) emitStoreChanges(sessionID string, ch store.StoreChangeResult) {
	if ch.Chats {
		a.PublishStoreEvent(sessionID, model.WireEvent{Type: "chats"})
	}
	if ch.Contacts {
		a.PublishStoreEvent(sessionID, model.WireEvent{Type: "contacts"})
	}
	for _, chat := range ch.MessageChats {
		if chat != "" {
			a.PublishStoreEvent(sessionID, model.WireEvent{Type: "messages", Chat: chat})
		}
	}
}

// StoreSessionConnected reports whether sessionID currently has an active connected client.
func (a *App) StoreSessionConnected(sessionID string) bool {
	rt := a.Sessions.Get(sessionID)
	return rt != nil && rt.IsAlive()
}
