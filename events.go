package main

import (
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Hub tells open pages that the game changed, so they fetch it again at
// once instead of waiting for their next poll.
type Hub struct {
	mu   sync.Mutex
	subs map[chan struct{}]bool
}

// NewHub makes an empty hub.
func NewHub() *Hub { return &Hub{subs: map[chan struct{}]bool{}} }

// Notify wakes every subscriber. A subscriber that hasn't caught up with
// the last notice yet just gets one notice for both.
func (h *Hub) Notify() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.subs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

func (h *Hub) subscribe() chan struct{} {
	c := make(chan struct{}, 1)
	h.mu.Lock()
	h.subs[c] = true
	h.mu.Unlock()
	return c
}

func (h *Hub) unsubscribe(c chan struct{}) {
	h.mu.Lock()
	delete(h.subs, c)
	h.mu.Unlock()
}

// Subscribers is how many pages are listening (for tests).
func (h *Hub) Subscribers() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

// heartbeat keeps idle connections open through proxies.
const heartbeat = 25 * time.Second

// ServeHTTP is GET /api/events: a server-sent event stream that says
// "changed" whenever there are new hits.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no") // nginx: pass it straight through
	c := h.subscribe()
	defer h.unsubscribe(c)

	fmt.Fprint(w, "retry: 3000\n\n")
	flusher.Flush()
	tick := time.NewTicker(heartbeat)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-c:
			fmt.Fprint(w, "data: changed\n\n")
		case <-tick.C:
			fmt.Fprint(w, ": keep-alive\n\n")
		}
		flusher.Flush()
	}
}
