package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/NikitaBerezhnyj/orbit/internal/schema"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

func userRelationEnv(t *testing.T, s *store.Store) *env {
	t.Helper()
	var cols []*schema.Collection
	for name, f := range map[string]*schema.Field{
		"u_restricted": schema.Relation("users").Required(),
		"u_cascaded":   schema.Relation("users").Required().OnDelete(schema.Cascade),
		"u_nulled":     schema.Relation("users").OnDelete(schema.SetNull),
	} {
		c, err := schema.New(name, schema.Fields{"user_id": f})
		if err != nil {
			t.Fatal(err)
		}
		cols = append(cols, c)
	}
	return newEnvHooks(t, s, func(r *Rules) {
		for _, c := range cols {
			r.SetCreate(c.Name, func(*Ctx) bool { return true })
		}
	}, func(*Hooks) {}, cols...)
}

func countRows(t *testing.T, s *store.Store, table string, f store.Filter) int64 {
	t.Helper()
	n, err := s.Count(context.Background(), table, f)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestDeleteAccount(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		var deleted []string
		e := newEnvHooks(t, s, func(*Rules) {}, func(h *Hooks) {
			h.Add(BeforeDelete, "users", func(c *Ctx, r *store.Record) error {
				if r.String("email") == "blocked@example.com" {
					return errors.New("not this one")
				}
				return nil
			})
			h.Add(AfterDelete, "users", func(c *Ctx, r *store.Record) error {
				deleted = append(deleted, r.String("email"))
				return nil
			})
		})
		ctx := context.Background()
		pw := `{"password":"correct horse"}`
		byUser := func(id string) store.Filter { return store.Eq("user_id", id) }

		token, id := e.register("a@example.com")
		if code, _ := e.do(token, "DELETE", "/api/auth/me", `{"password":"wrong"}`); code != http.StatusBadRequest {
			t.Fatalf("wrong password: %d", code)
		}
		if code, _ := e.do("", "DELETE", "/api/auth/me", pw); code != http.StatusUnauthorized {
			t.Fatalf("anonymous: %d", code)
		}
		if code, _ := e.do(token, "GET", "/api/auth/me", ""); code != http.StatusOK {
			t.Fatalf("user lost: %d", code)
		}

		if err := s.Insert(ctx, "_orbit_tokens", store.Record{"hash": "h1", "purpose": "reset", "user_id": id, "used": 0, "expires_at": "2999-01-01T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}

		if code, out := e.do(token, "DELETE", "/api/auth/me", pw); code != http.StatusNoContent {
			t.Fatalf("delete: %d %v", code, out)
		}
		if code, _ := e.do(token, "GET", "/api/auth/me", ""); code != http.StatusUnauthorized {
			t.Fatalf("old access token still works: %d", code)
		}
		if code, _ := e.do("", "POST", "/api/auth/login", fmt.Sprintf(`{"email":"a@example.com",%s`, pw[1:])); code != http.StatusUnauthorized {
			t.Fatalf("login after delete: %d", code)
		}
		for _, table := range []string{"_orbit_sessions", "_orbit_tokens"} {
			if n := countRows(t, s, table, byUser(id)); n != 0 {
				t.Errorf("%s keeps %d rows", table, n)
			}
		}
		if n := countRows(t, s, "_orbit_refresh_tokens", store.All()); n != 0 {
			t.Errorf("refresh tokens left: %d", n)
		}
		if n := countRows(t, s, "users", store.Eq("id", id)); n != 0 {
			t.Errorf("user left")
		}
		if len(deleted) != 1 || deleted[0] != "a@example.com" {
			t.Errorf("after hook: %v", deleted)
		}
	})
}

func TestDeleteAccountPasswordless(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnvHooks(t, s, func(*Rules) {}, func(*Hooks) {})
		token, id := e.register("p@example.com")
		if _, err := s.Update(context.Background(), "users", store.Eq("id", id), store.Record{"password": nil}); err != nil {
			t.Fatal(err)
		}
		if code, out := e.do(token, "DELETE", "/api/auth/me", ""); code != http.StatusNoContent {
			t.Fatalf("delete: %d %v", code, out)
		}
		if n := countRows(t, s, "users", store.Eq("id", id)); n != 0 {
			t.Fatal("user left")
		}
	})
}

func TestDeleteAccountRelations(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := userRelationEnv(t, s)
		ctx := context.Background()
		pw := `{"password":"correct horse"}`

		token, id := e.register("a@example.com")
		cascaded := e.create("u_cascaded", fmt.Sprintf(`{"user_id":%q}`, id))
		nulled := e.create("u_nulled", fmt.Sprintf(`{"user_id":%q}`, id))
		restricted := e.create("u_restricted", fmt.Sprintf(`{"user_id":%q}`, id))

		if code, _ := e.do(token, "DELETE", "/api/auth/me", pw); code != http.StatusConflict {
			t.Fatalf("restrict: %d", code)
		}
		if n := countRows(t, s, "users", store.Eq("id", id)); n != 1 {
			t.Fatal("user deleted despite restrict")
		}
		if n := countRows(t, s, "_orbit_sessions", store.Eq("user_id", id)); n != 1 {
			t.Fatal("session deleted despite restrict")
		}
		if n := countRows(t, s, "u_cascaded", store.Eq("id", cascaded)); n != 1 {
			t.Fatal("cascade ran despite restrict")
		}
		if code, _ := e.do(token, "GET", "/api/auth/me", ""); code != http.StatusOK {
			t.Fatalf("token after refused delete: %d", code)
		}

		if err := s.Exec(ctx, "DELETE FROM u_restricted WHERE id = ?", restricted); err != nil {
			t.Fatal(err)
		}
		if code, out := e.do(token, "DELETE", "/api/auth/me", pw); code != http.StatusNoContent {
			t.Fatalf("delete: %d %v", code, out)
		}
		if n := countRows(t, s, "u_cascaded", store.Eq("id", cascaded)); n != 0 {
			t.Error("cascaded row kept")
		}
		rows, err := s.Select(ctx, "u_nulled", store.Query{Filter: store.Eq("id", nulled)})
		if err != nil || len(rows) != 1 || rows[0]["user_id"] != nil {
			t.Errorf("set null: %v %v", rows, err)
		}
	})
}

func TestDeleteAccountHookAborts(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := newEnvHooks(t, s, func(*Rules) {}, func(h *Hooks) {
			h.Add(BeforeDelete, "users", func(*Ctx, *store.Record) error { return errors.New("not this one") })
		})
		token, id := e.register("a@example.com")
		code, out := e.do(token, "DELETE", "/api/auth/me", `{"password":"correct horse"}`)
		if code != http.StatusBadRequest || out["error"] != "not this one" {
			t.Fatalf("delete: %d %v", code, out)
		}
		if n := countRows(t, s, "users", store.Eq("id", id)); n != 1 {
			t.Fatal("user deleted")
		}
		if code, _ := e.do(token, "GET", "/api/auth/me", ""); code != http.StatusOK {
			t.Fatalf("token after abort: %d", code)
		}
	})
}
