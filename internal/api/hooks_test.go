package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

func TestBeforeCreateMutatesRecord(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnvHooks(t, s, ownerRules, func(h *Hooks) {
			h.Add(BeforeCreate, "posts", func(c *Ctx, r *store.Record) error {
				r.Set("owner_id", c.User.ID)
				r.Set("title", strings.ToUpper(r.String("title")))
				return nil
			})
		})
		ta, a := e.register("a@example.com")
		code, out := e.do(ta, "POST", "/api/collections/posts/records", `{"title":"hi","owner_id":"someone-else"}`)
		if code != http.StatusCreated || out["owner_id"] != a || out["title"] != "HI" {
			t.Fatalf("create %d %v", code, out)
		}
		_, got := e.do(ta, "GET", "/api/collections/posts/records/"+out["id"].(string), "")
		if got["owner_id"] != a {
			t.Errorf("stored %v", got)
		}
	})
}

func TestBeforeCreateErrorAbortsWithNothingWritten(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnvHooks(t, s, ownerRules, func(h *Hooks) {
			h.Add(BeforeCreate, "posts", func(*Ctx, *store.Record) error {
				return errors.New("no way")
			})
		})
		ta, a := e.register("a@example.com")
		code, out := e.do(ta, "POST", "/api/collections/posts/records", fmt.Sprintf(`{"title":"x","owner_id":%q}`, a))
		if code != http.StatusBadRequest || out["error"] != "no way" {
			t.Fatalf("create %d %v", code, out)
		}
		_, list := e.do(ta, "GET", "/api/collections/posts/records", "")
		if list["total"] != float64(0) {
			t.Errorf("total %v", list["total"])
		}
	})
}

func TestBeforeHookWritesRollBackOnAbort(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		var second bool
		e := newEnvHooks(t, s, ownerRules, func(h *Hooks) {
			h.Add(BeforeCreate, "posts", func(c *Ctx, r *store.Record) error {
				return c.DB.Exec(c.Request.Context(), "UPDATE users SET email = 'changed@example.com'")
			})
			h.Add(BeforeCreate, "posts", func(*Ctx, *store.Record) error {
				second = true
				return errors.New("stop")
			})
		})
		ta, a := e.register("a@example.com")
		code, _ := e.do(ta, "POST", "/api/collections/posts/records", fmt.Sprintf(`{"title":"x","owner_id":%q}`, a))
		if code != http.StatusBadRequest || !second {
			t.Fatalf("code %d second %v", code, second)
		}
		code, _ = e.do("", "POST", "/api/auth/login", `{"email":"a@example.com","password":"correct horse"}`)
		if code != http.StatusOK {
			t.Errorf("hook write was not rolled back: login %d", code)
		}
	})
}

func TestAfterHookErrorDoesNotFailRequest(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		var calls []Event
		fail := func(ev Event) Hook {
			return func(*Ctx, *store.Record) error {
				calls = append(calls, ev)
				return errors.New("boom")
			}
		}
		e := newEnvHooks(t, s, ownerRules, func(h *Hooks) {
			h.Add(AfterCreate, "posts", fail(AfterCreate))
			h.Add(AfterUpdate, "posts", fail(AfterUpdate))
			h.Add(AfterDelete, "posts", fail(AfterDelete))
		})
		ta, a := e.register("a@example.com")
		id := e.post(ta, a, "x")
		path := "/api/collections/posts/records/" + id
		if code, _ := e.do(ta, "PATCH", path, `{"title":"y"}`); code != http.StatusOK {
			t.Errorf("patch %d", code)
		}
		if code, _ := e.do(ta, "DELETE", path, ""); code != http.StatusNoContent {
			t.Errorf("delete %d", code)
		}
		if code, _ := e.do(ta, "GET", path, ""); code != http.StatusNotFound {
			t.Errorf("after delete get %d", code)
		}
		if fmt.Sprint(calls) != "[AfterCreate AfterUpdate AfterDelete]" {
			t.Errorf("calls %v", calls)
		}
	})
}

func TestHooksRunInRegistrationOrder(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnvHooks(t, s, ownerRules, func(h *Hooks) {
			for _, s := range []string{"1", "2", "3"} {
				h.Add(BeforeCreate, "posts", func(_ *Ctx, r *store.Record) error {
					r.Set("title", r.String("title")+s)
					return nil
				})
			}
		})
		ta, a := e.register("a@example.com")
		_, out := e.do(ta, "POST", "/api/collections/posts/records", fmt.Sprintf(`{"title":"t","owner_id":%q}`, a))
		if out["title"] != "t123" {
			t.Errorf("title %v", out["title"])
		}
	})
}

func TestUpdateAndDeleteHooks(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnvHooks(t, s, ownerRules, func(h *Hooks) {
			h.Add(BeforeUpdate, "posts", func(_ *Ctx, r *store.Record) error {
				if r.String("title") == "forbidden" {
					return errors.New("bad title")
				}
				r.Set("views", r.Int("views")+1)
				return nil
			})
			h.Add(BeforeDelete, "posts", func(_ *Ctx, r *store.Record) error {
				if r.String("title") == "keep" {
					return errors.New("protected")
				}
				return nil
			})
		})
		ta, a := e.register("a@example.com")
		id := e.post(ta, a, "x")
		keep := e.post(ta, a, "keep")
		path := "/api/collections/posts/records/"

		code, out := e.do(ta, "PATCH", path+id, `{"title":"y"}`)
		if code != http.StatusOK || out["views"] != float64(1) || out["title"] != "y" {
			t.Errorf("patch %d %v", code, out)
		}
		code, out = e.do(ta, "PATCH", path+id, `{"title":"forbidden"}`)
		if code != http.StatusBadRequest || out["error"] != "bad title" {
			t.Errorf("patch %d %v", code, out)
		}
		_, out = e.do(ta, "GET", path+id, "")
		if out["title"] != "y" {
			t.Errorf("aborted update was written: %v", out)
		}
		code, out = e.do(ta, "DELETE", path+keep, "")
		if code != http.StatusBadRequest || out["error"] != "protected" {
			t.Errorf("delete %d %v", code, out)
		}
		if code, _ := e.do(ta, "GET", path+keep, ""); code != http.StatusOK {
			t.Errorf("aborted delete removed the record: %d", code)
		}
	})
}
