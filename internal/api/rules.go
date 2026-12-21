package api

import (
	"fmt"
	"net/http"
	"slices"

	"github.com/NikitaBerezhnyj/orbit/internal/auth"
	"github.com/NikitaBerezhnyj/orbit/internal/storage"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

// Ctx is what rules and hooks know about the current request. User is nil for anonymous requests.
type Ctx struct {
	User    *auth.User
	Request *http.Request
	DB      DB
	Storage storage.Storage
}

// Op is a collection operation that a rule guards.
type Op string

const (
	Read   Op = "read"
	Update Op = "update"
	Delete Op = "delete"
)

// Rules holds the declared rules. A missing rule denies.
type Rules struct {
	filters map[Op]map[string]func(*Ctx) store.Filter
	creates map[string]func(*Ctx) bool
}

func NewRules() *Rules {
	return &Rules{
		filters: map[Op]map[string]func(*Ctx) store.Filter{Read: {}, Update: {}, Delete: {}},
		creates: map[string]func(*Ctx) bool{},
	}
}

// Set declares the read, update or delete rule of a collection, replacing an earlier one.
func (r *Rules) Set(op Op, collection string, rule func(*Ctx) store.Filter) {
	r.filters[op][collection] = rule
}

// SetCreate declares the create rule of a collection, replacing an earlier one.
func (r *Rules) SetCreate(collection string, rule func(*Ctx) bool) {
	r.creates[collection] = rule
}

// Validate fails when a rule targets a collection that is not in known.
func (r *Rules) Validate(known []string) error {
	check := func(op string, name string) error {
		if !slices.Contains(known, name) {
			return fmt.Errorf("orbit: %s rule for unknown collection %q", op, name)
		}
		return nil
	}
	for op, byName := range r.filters {
		for name := range byName {
			if err := check(string(op), name); err != nil {
				return err
			}
		}
	}
	for name := range r.creates {
		if err := check("create", name); err != nil {
			return err
		}
	}
	return nil
}

// Filter returns the rule's filter ANDed with the request's filter (which may be nil).
// ok is false when the operation is denied outright: no rule declared, or the rule returned no filter.
func (r *Rules) Filter(op Op, collection string, c *Ctx, requested store.Filter) (f store.Filter, ok bool) {
	rule := r.filters[op][collection]
	if rule == nil {
		return nil, false
	}
	ruled := rule(c)
	if ruled == nil {
		return nil, false
	}
	if requested == nil {
		return ruled, true
	}
	return store.And(ruled, requested), true
}

// AllowCreate reports whether the create rule admits the request.
func (r *Rules) AllowCreate(collection string, c *Ctx) bool {
	rule := r.creates[collection]
	return rule != nil && rule(c)
}

// inTx returns a copy of c whose DB runs inside tx.
func (c *Ctx) inTx(tx *store.Tx) *Ctx {
	cc := *c
	cc.DB = storeDB{tx.Store, true}
	return &cc
}
