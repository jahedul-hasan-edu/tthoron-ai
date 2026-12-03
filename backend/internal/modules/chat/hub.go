package chat

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Event is one SSE event of a generation (01 §6.3).
type Event struct {
	ID   int
	Name string
	Data []byte
}

// run buffers a generation's events so a client can reattach with Last-Event-ID.
// MVP: in-process. The spec's Redis Streams fan-out replaces this for multi-instance deployments.
type run struct {
	mu     sync.Mutex
	userID uuid.UUID
	events []Event
	subs   map[chan Event]struct{}
	done   bool
	cancel context.CancelFunc
}

type hub struct {
	mu   sync.Mutex
	runs map[uuid.UUID]*run
}

func newHub() *hub { return &hub{runs: map[uuid.UUID]*run{}} }

func (h *hub) start(genID, userID uuid.UUID, cancel context.CancelFunc) *run {
	r := &run{userID: userID, subs: map[chan Event]struct{}{}, cancel: cancel}
	h.mu.Lock()
	h.runs[genID] = r
	h.mu.Unlock()
	return r
}

func (h *hub) get(genID uuid.UUID) *run {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.runs[genID]
}

// finish keeps the buffer for 5 minutes for late reattaches, then drops it.
func (h *hub) finish(genID uuid.UUID, r *run) {
	r.mu.Lock()
	r.done = true
	for ch := range r.subs {
		close(ch)
	}
	r.subs = map[chan Event]struct{}{}
	r.mu.Unlock()
	time.AfterFunc(5*time.Minute, func() {
		h.mu.Lock()
		delete(h.runs, genID)
		h.mu.Unlock()
	})
}

func (r *run) emit(name string, v any) {
	b, _ := json.Marshal(v)
	r.mu.Lock()
	ev := Event{ID: len(r.events) + 1, Name: name, Data: b}
	r.events = append(r.events, ev)
	for ch := range r.subs {
		select {
		case ch <- ev:
		default: // slow consumer: it will miss live events but can reattach with Last-Event-ID
		}
	}
	r.mu.Unlock()
}

// subscribe returns buffered events after lastID plus a live channel (nil if the run is done).
func (r *run) subscribe(lastID int) ([]Event, chan Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var backlog []Event
	if lastID < len(r.events) {
		backlog = append(backlog, r.events[lastID:]...)
	}
	if r.done {
		return backlog, nil
	}
	ch := make(chan Event, 256)
	r.subs[ch] = struct{}{}
	return backlog, ch
}

func (r *run) unsubscribe(ch chan Event) {
	r.mu.Lock()
	if _, ok := r.subs[ch]; ok {
		delete(r.subs, ch)
		close(ch)
	}
	r.mu.Unlock()
}
