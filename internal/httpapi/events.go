package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// hub fans server events out to every open /api/events stream (the TVs and /admin pages).
type hub struct {
	mu      sync.Mutex
	clients map[chan event]struct{}
}

type event struct {
	name string
	data []byte
}

func newHub() *hub { return &hub{clients: map[chan event]struct{}{}} }

func (h *hub) publish(name string, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		select {
		case c <- event{name, data}:
		default:
			// A client that stopped reading is dropped; it reconnects and gets a fresh snapshot.
			delete(h.clients, c)
			close(c)
		}
	}
}

func (h *hub) subscribe() (chan event, func()) {
	c := make(chan event, 32)
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
	return c, func() {
		h.mu.Lock()
		if _, ok := h.clients[c]; ok {
			delete(h.clients, c)
			close(c)
		}
		h.mu.Unlock()
	}
}

func (h *hub) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

// serveEvents streams Server-Sent Events: a snapshot first, then only changes, and a ping event
// every 15 s so proxies keep the connection and the TV can spot a dead one.
func (s *Server) serveEvents(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	rc.SetWriteDeadline(time.Time{})
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache, no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	ch, unsubscribe := s.hub.subscribe()
	defer unsubscribe()

	write := func(name string, data []byte) bool {
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, data); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	fmt.Fprint(w, "retry: 2000\n\n")
	for _, e := range s.snapshot() {
		if !write(e.name, e.data) {
			return
		}
	}
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case e, ok := <-ch:
			if !ok || !write(e.name, e.data) {
				return
			}
		case <-ping.C:
			// a real event (not a comment), so the page can tell a silent connection from a dead one
			if !write("ping", []byte("{}")) {
				return
			}
		}
	}
}

func (s *Server) snapshot() []event {
	enc := func(name string, v any) event {
		data, _ := json.Marshal(v)
		return event{name, data}
	}
	return []event{
		enc("status", s.status()),
		enc("settings", s.publicSettings(s.d.Settings.Get())),
		enc("playback", withNow(s.d.State.Get())),
	}
}
