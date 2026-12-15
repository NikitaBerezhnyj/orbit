package api

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/NikitaBerezhnyj/orbit/internal/auth"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

func ids(t *testing.T, s *store.Store, f store.Filter) []string {
	t.Helper()
	ctx := context.Background()
	if err := s.Exec(ctx, `DROP TABLE IF EXISTS posts`); err != nil {
		t.Fatal(err)
	}
	if err := s.Exec(ctx, `CREATE TABLE posts (id TEXT PRIMARY KEY, owner_id TEXT, status TEXT)`); err != nil {
		t.Fatal(err)
	}
	for _, r := range []store.Record{
		{"id": "1", "owner_id": "a", "status": "draft"},
		{"id": "2", "owner_id": "a", "status": "live"},
		{"id": "3", "owner_id": "b", "status": "live"},
	} {
		if err := s.Insert(ctx, "posts", r); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := s.Select(ctx, "posts", store.Query{Filter: f, Sort: []string{"id"}})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range rows {
		out = append(out, r.String("id"))
	}
	return out
}

func owner(c *Ctx) store.Filter {
	if c.User == nil {
		return store.None()
	}
	return store.Eq("owner_id", c.User.ID)
}

func TestMissingRuleDenies(t *testing.T) {
	r := NewRules()
	for _, op := range []Op{Read, Update, Delete} {
		if _, ok := r.Filter(op, "posts", &Ctx{}, nil); ok {
			t.Errorf("%s allowed without a rule", op)
		}
	}
	if r.AllowCreate("posts", &Ctx{}) {
		t.Error("create allowed without a rule")
	}
}

func TestRulesAreScopedPerOperationAndCollection(t *testing.T) {
	r := NewRules()
	r.Set(Read, "posts", func(*Ctx) store.Filter { return store.All() })
	if _, ok := r.Filter(Read, "posts", &Ctx{}, nil); !ok {
		t.Error("read rule not applied")
	}
	if _, ok := r.Filter(Update, "posts", &Ctx{}, nil); ok {
		t.Error("read rule leaked into update")
	}
	if _, ok := r.Filter(Read, "comments", &Ctx{}, nil); ok {
		t.Error("rule leaked into another collection")
	}
}

func TestAllowAndDenyFilters(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		r := NewRules()
		r.Set(Read, "posts", func(*Ctx) store.Filter { return store.All() })
		r.Set(Delete, "posts", func(*Ctx) store.Filter { return store.None() })
		f, ok := r.Filter(Read, "posts", &Ctx{}, nil)
		if !ok || !slices.Equal(ids(t, s, f), []string{"1", "2", "3"}) {
			t.Errorf("allow: ok=%v %v", ok, ids(t, s, f))
		}
		f, ok = r.Filter(Delete, "posts", &Ctx{}, nil)
		if !ok || len(ids(t, s, f)) != 0 {
			t.Errorf("deny: ok=%v %v", ok, ids(t, s, f))
		}
	})
}

func TestNilFilterDenies(t *testing.T) {
	r := NewRules()
	r.Set(Read, "posts", func(*Ctx) store.Filter { return nil })
	if _, ok := r.Filter(Read, "posts", &Ctx{}, nil); ok {
		t.Error("nil filter must deny")
	}
}

func TestAnonymousUser(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		r := NewRules()
		r.Set(Read, "posts", owner)
		f, ok := r.Filter(Read, "posts", &Ctx{}, nil)
		if !ok || len(ids(t, s, f)) != 0 {
			t.Errorf("anonymous saw %v", ids(t, s, f))
		}
		f, _ = r.Filter(Read, "posts", &Ctx{User: &auth.User{ID: "a"}}, nil)
		if got := ids(t, s, f); !slices.Equal(got, []string{"1", "2"}) {
			t.Errorf("owner saw %v", got)
		}

		r.SetCreate("posts", func(c *Ctx) bool { return c.User != nil })
		if r.AllowCreate("posts", &Ctx{}) {
			t.Error("anonymous create allowed")
		}
		if !r.AllowCreate("posts", &Ctx{User: &auth.User{ID: "a"}}) {
			t.Error("signed-in create denied")
		}
	})
}

func TestFilterCombinedWithRequestFilter(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		r := NewRules()
		r.Set(Read, "posts", owner)
		ctx := &Ctx{User: &auth.User{ID: "a"}}

		f, _ := r.Filter(Read, "posts", ctx, store.Eq("status", "live"))
		if got := ids(t, s, f); !slices.Equal(got, []string{"2"}) {
			t.Errorf("rule AND request: %v", got)
		}
		// a request filter cannot widen the rule, even with an OR
		f, _ = r.Filter(Read, "posts", ctx, store.Or(store.Eq("owner_id", "b"), store.Eq("status", "live")))
		if got := ids(t, s, f); !slices.Equal(got, []string{"2"}) {
			t.Errorf("request OR widened the rule: %v", got)
		}
	})
}

func TestValidateUnknownCollection(t *testing.T) {
	known := []string{"users", "posts"}
	r := NewRules()
	r.Set(Read, "posts", owner)
	r.SetCreate("users", func(*Ctx) bool { return true })
	if err := r.Validate(known); err != nil {
		t.Fatal(err)
	}
	r.Set(Update, "postz", owner)
	if err := r.Validate(known); err == nil || !strings.Contains(err.Error(), `"postz"`) {
		t.Fatalf("update: %v", err)
	}

	r = NewRules()
	r.SetCreate("nope", func(*Ctx) bool { return true })
	if err := r.Validate(known); err == nil || !strings.Contains(err.Error(), `"nope"`) {
		t.Fatalf("create: %v", err)
	}
}
