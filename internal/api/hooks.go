package api

import (
	"fmt"
	"slices"

	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

// Event is a point in a record's lifecycle that hooks attach to.
type Event string

const (
	BeforeCreate Event = "BeforeCreate"
	AfterCreate  Event = "AfterCreate"
	BeforeUpdate Event = "BeforeUpdate"
	AfterUpdate  Event = "AfterUpdate"
	BeforeDelete Event = "BeforeDelete"
	AfterDelete  Event = "AfterDelete"
)

// Hook runs around a create, update or delete. A before-hook may modify the record.
type Hook func(*Ctx, *store.Record) error

// Hooks holds the declared hooks; several per event run in registration order.
type Hooks struct {
	byEvent map[Event]map[string][]Hook
}

func NewHooks() *Hooks {
	return &Hooks{byEvent: map[Event]map[string][]Hook{}}
}

func (h *Hooks) Add(ev Event, collection string, hook Hook) {
	if h.byEvent[ev] == nil {
		h.byEvent[ev] = map[string][]Hook{}
	}
	h.byEvent[ev][collection] = append(h.byEvent[ev][collection], hook)
}

// Validate fails when a hook targets a collection that is not in known.
func (h *Hooks) Validate(known []string) error {
	for ev, byName := range h.byEvent {
		for name := range byName {
			if !slices.Contains(known, name) {
				return fmt.Errorf("orbit: %s hook for unknown collection %q", ev, name)
			}
		}
	}
	return nil
}

// run calls the hooks in order and stops at the first error.
func (h *Hooks) run(ev Event, collection string, c *Ctx, rec *store.Record) error {
	if h == nil {
		return nil
	}
	for _, hook := range h.byEvent[ev][collection] {
		if err := hook(c, rec); err != nil {
			return err
		}
	}
	return nil
}

// hookError marks an error returned by a before-hook, which answers 400.
type hookError struct{ err error }

func (e hookError) Error() string { return e.err.Error() }
func (e hookError) Unwrap() error { return e.err }
