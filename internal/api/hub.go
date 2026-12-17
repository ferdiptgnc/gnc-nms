package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"gncnms/internal/store"
)

// Event is one live update. Subscribers only receive events of tenants in
// their scope.
type Event struct {
	Type     string `json:"type"` // device | alert
	TenantID int64  `json:"tenant_id"`
	Data     any    `json:"data"`
}

type subscriber struct {
	scope store.Scope
	ch    chan Event
}

// Hub fans events out to SSE subscribers. Slow subscribers drop events.
type Hub struct {
	mu   sync.Mutex
	subs map[*subscriber]struct{}
}

// NewHub creates an empty hub.
func NewHub() *Hub { return &Hub{subs: map[*subscriber]struct{}{}} }

// Publish delivers e to every subscriber whose scope covers its tenant.
func (h *Hub) Publish(e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		if !s.scope.Allows(e.TenantID) {
			continue
		}
		select {
		case s.ch <- e:
		default:
		}
	}
}

// Subscribers returns the number of connected streams.
func (h *Hub) Subscribers() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

func (h *Hub) subscribe(sc store.Scope) (*subscriber, func()) {
	s := &subscriber{scope: sc, ch: make(chan Event, 64)}
	h.mu.Lock()
	h.subs[s] = struct{}{}
	h.mu.Unlock()
	return s, func() {
		h.mu.Lock()
		delete(h.subs, s)
		h.mu.Unlock()
	}
}

// stream serves Server-Sent Events.
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		fail(w, http.StatusInternalServerError, "streaming tidak didukung")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	sub, cancel := s.Hub.subscribe(principal(r).Scope)
	defer cancel()
	fmt.Fprint(w, "retry: 5000\n\n")
	fl.Flush()
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		case e := <-sub.ch:
			b, err := json.Marshal(e)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.Type, b)
			fl.Flush()
		}
	}
}
