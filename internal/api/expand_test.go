package api

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/NikitaBerezhnyj/orbit/internal/schema"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

func expandEnv(t *testing.T, s *store.Store) *env {
	t.Helper()
	teams, err := schema.New("teams", schema.Fields{"name": schema.String(), "token": schema.Password()})
	if err != nil {
		t.Fatal(err)
	}
	vault, err := schema.New("vault", schema.Fields{"label": schema.String()})
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := schema.New("tasks", schema.Fields{
		"title":    schema.String(),
		"team_id":  schema.Relation("teams"),
		"vault_id": schema.Relation("vault"),
	})
	if err != nil {
		t.Fatal(err)
	}
	rules := func(r *Rules) {
		for _, n := range []string{"teams", "tasks", "vault"} {
			r.Set(Read, n, func(*Ctx) store.Filter { return store.All() })
			r.SetCreate(n, func(*Ctx) bool { return true })
		}
		r.Set(Read, "vault", func(*Ctx) store.Filter { return store.None() })
	}
	return newEnvHooks(t, s, rules, func(*Hooks) {}, teams, vault, tasks)
}

func TestExpand(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := expandEnv(t, s)
		a := e.create("teams", `{"name":"a","token":"secret-token"}`)
		b := e.create("teams", `{"name":"b"}`)
		v := e.create("vault", `{"label":"v"}`)
		t1 := e.create("tasks", fmt.Sprintf(`{"title":"1","team_id":%q,"vault_id":%q}`, a, v))
		t2 := e.create("tasks", fmt.Sprintf(`{"title":"2","team_id":%q}`, a))
		t3 := e.create("tasks", fmt.Sprintf(`{"title":"3","team_id":%q}`, b))
		t4 := e.create("tasks", `{"title":"4"}`)

		expanded := func(rec any, field string) map[string]any {
			ex, _ := rec.(map[string]any)["expand"].(map[string]any)
			m, _ := ex[field].(map[string]any)
			return m
		}

		code, out := e.do("", "GET", "/api/collections/tasks/records/"+t1+"?expand=team_id", "")
		if code != http.StatusOK || out["team_id"] != a || expanded(out, "team_id")["name"] != "a" {
			t.Fatalf("single: %d %v", code, out)
		}
		if _, leaked := expanded(out, "team_id")["token"]; leaked {
			t.Error("password leaked in expanded record")
		}

		code, out = e.do("", "GET", "/api/collections/tasks/records?expand=team_id,vault_id&sort=title", "")
		if code != http.StatusOK {
			t.Fatalf("list: %d %v", code, out)
		}
		items := out["items"].([]any)
		if len(items) != 4 {
			t.Fatalf("items: %v", items)
		}
		for i, want := range []string{"a", "a", "b"} {
			if got := expanded(items[i], "team_id")["name"]; got != want {
				t.Errorf("item %d team = %v, want %s", i, got, want)
			}
		}
		for i, it := range items {
			if expanded(it, "vault_id") != nil {
				t.Errorf("item %d: hidden target must be omitted: %v", i, it)
			}
		}
		if _, has := items[3].(map[string]any)["expand"]; has {
			t.Errorf("null relation must not expand: %v", items[3])
		}

		code, out = e.do("", "GET", "/api/collections/tasks/records/"+t4+"?expand=team_id", "")
		if code != http.StatusOK || out["team_id"] != nil {
			t.Errorf("null relation: %d %v", code, out)
		}
		_, _ = t2, t3

		for _, q := range []string{"expand=nope", "expand=title", "expand=team_id,nope", "expand=id"} {
			if code, _ := e.do("", "GET", "/api/collections/tasks/records?"+q, ""); code != http.StatusBadRequest {
				t.Errorf("list %s: %d", q, code)
			}
			if code, _ := e.do("", "GET", "/api/collections/tasks/records/"+t1+"?"+q, ""); code != http.StatusBadRequest {
				t.Errorf("single %s: %d", q, code)
			}
		}
	})
}
