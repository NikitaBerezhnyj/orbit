// Package realtime fans record events out to subscribers whose read rule admits the record (docs/adr/0008).
package realtime

import (
	"context"
	"log"
	"sync"

	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

const buffer = 32

// Event is one change of a record. A delete carries only the id.
type Event struct {
	Action     string       `json:"-"`
	Collection string       `json:"collection"`
	Record     store.Record `json:"record"`
}

// Sub is one open stream. It is dropped, and its Done channel closed, when its buffer is full.
type Sub struct {
	hub     *Hub
	session string
	filters map[string]store.Filter
	events  chan Event
	done    chan struct{}
	once    sync.Once
}

func (s *Sub) Events() <-chan Event { return s.events }
func (s *Sub) Done() <-chan struct{} { return s.done }

// Close removes the subscriber from the hub.
func (s *Sub) Close() {
	s.once.Do(func() {
		close(s.done)
		s.hub.mu.Lock()
		delete(s.hub.subs, s)
		s.hub.mu.Unlock()
	})
}

// Hub lives in the memory of one process.
type Hub struct {
	store *store.Store
	mu    sync.Mutex
	subs  map[*Sub]struct{}
}

func NewHub(s *store.Store) *Hub {
	return &Hub{store: s, subs: map[*Sub]struct{}{}}
}

// Len is the number of open streams.
func (h *Hub) Len() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

// Subscribe registers a stream that receives events of the collections in filters, each limited to the
// records its filter matches. session is the session id of the user, empty for anonymous streams.
func (h *Hub) Subscribe(session string, filters map[string]store.Filter) *Sub {
	s := &Sub{hub: h, session: session, filters: filters, events: make(chan Event, buffer), done: make(chan struct{})}
	h.mu.Lock()
	h.subs[s] = struct{}{}
	h.mu.Unlock()
	return s
}

// CloseSession ends the streams of a session that no longer exists.
func (h *Hub) CloseSession(session string) {
	if session == "" {
		return
	}
	h.mu.Lock()
	var ended []*Sub
	for s := range h.subs {
		if s.session == session {
			ended = append(ended, s)
		}
	}
	h.mu.Unlock()
	for _, s := range ended {
		s.Close()
	}
}

// Visible returns the subscribers of collection whose filter matches the record id when read through db.
// Pass the transaction's store to decide before a delete.
func (h *Hub) Visible(ctx context.Context, db *store.Store, collection, id string) []*Sub {
	h.mu.Lock()
	var cands []*Sub
	for s := range h.subs {
		if _, ok := s.filters[collection]; ok {
			cands = append(cands, s)
		}
	}
	h.mu.Unlock()
	var out []*Sub
	for _, s := range cands {
		n, err := db.Count(ctx, collection, store.And(store.Eq("id", id), s.filters[collection]))
		if err != nil {
			log.Printf("realtime: visibility of %s %s: %v", collection, id, err)
			continue
		}
		if n > 0 {
			out = append(out, s)
		}
	}
	return out
}

// Send queues ev for each subscriber without waiting; one whose buffer is full is dropped.
func (h *Hub) Send(subs []*Sub, ev Event) {
	for _, s := range subs {
		select {
		case s.events <- ev:
		default:
			s.Close()
		}
	}
}

// Publish sends a create or update of rec (its id included) to the subscribers who may read it.
func (h *Hub) Publish(ctx context.Context, action, collection string, rec store.Record) {
	h.Send(h.Visible(ctx, h.store, collection, rec.String("id")), Event{Action: action, Collection: collection, Record: rec})
}

// PublishDelete sends the delete of id to subs, which Visible chose before the record was deleted.
func (h *Hub) PublishDelete(subs []*Sub, collection, id string) {
	h.Send(subs, Event{Action: "delete", Collection: collection, Record: store.Record{"id": id}})
}
