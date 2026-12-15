package api

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/NikitaBerezhnyj/orbit/internal/schema"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

func relationEnv(t *testing.T, s *store.Store) *env {
	t.Helper()
	child := func(name string, f *schema.Field) *schema.Collection {
		c, err := schema.New(name, schema.Fields{"team_id": f})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	teams, err := schema.New("teams", schema.Fields{"name": schema.String()})
	if err != nil {
		t.Fatal(err)
	}
	cols := []*schema.Collection{
		child("restricted", schema.Relation("teams").Required()),
		child("cascaded", schema.Relation("teams").Required().OnDelete(schema.Cascade)),
		child("nulled", schema.Relation("teams").OnDelete(schema.SetNull)),
		teams,
	}
	rules := func(r *Rules) {
		for _, n := range []string{"teams", "restricted", "cascaded", "nulled"} {
			r.Set(Read, n, func(*Ctx) store.Filter { return store.All() })
			r.Set(Update, n, func(*Ctx) store.Filter { return store.All() })
			r.Set(Delete, n, func(*Ctx) store.Filter { return store.All() })
			r.SetCreate(n, func(*Ctx) bool { return true })
		}
	}
	return newEnvHooks(t, s, rules, func(*Hooks) {}, cols...)
}

func (e *env) create(collection, body string) string {
	e.t.Helper()
	code, out := e.do("", "POST", "/api/collections/"+collection+"/records", body)
	if code != http.StatusCreated {
		e.t.Fatalf("create %s: %d %v", collection, code, out)
	}
	return out["id"].(string)
}

func TestRelationToMissingRecordIs400(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := relationEnv(t, s)
		code, _ := e.do("", "POST", "/api/collections/restricted/records", `{"team_id":"nope"}`)
		if code != http.StatusBadRequest {
			t.Fatalf("create with missing target: %d", code)
		}
		team := e.create("teams", `{"name":"a"}`)
		id := e.create("restricted", fmt.Sprintf(`{"team_id":%q}`, team))
		code, _ = e.do("", "PATCH", "/api/collections/restricted/records/"+id, `{"team_id":"nope"}`)
		if code != http.StatusBadRequest {
			t.Fatalf("update to missing target: %d", code)
		}
	})
}

func TestDeletePolicies(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		e := relationEnv(t, s)
		body := func(team string) string { return fmt.Sprintf(`{"team_id":%q}`, team) }

		team := e.create("teams", `{"name":"a"}`)
		restricted := e.create("restricted", body(team))
		if code, _ := e.do("", "DELETE", "/api/collections/teams/records/"+team, ""); code != http.StatusConflict {
			t.Fatalf("restrict: %d", code)
		}
		if code, _ := e.do("", "GET", "/api/collections/teams/records/"+team, ""); code != http.StatusOK {
			t.Fatalf("team must survive a restricted delete: %d", code)
		}
		e.do("", "DELETE", "/api/collections/restricted/records/"+restricted, "")

		cascaded := e.create("cascaded", body(team))
		nulled := e.create("nulled", body(team))
		if code, _ := e.do("", "DELETE", "/api/collections/teams/records/"+team, ""); code != http.StatusNoContent {
			t.Fatalf("delete: %d", code)
		}
		if code, _ := e.do("", "GET", "/api/collections/cascaded/records/"+cascaded, ""); code != http.StatusNotFound {
			t.Errorf("cascade must delete the child: %d", code)
		}
		code, out := e.do("", "GET", "/api/collections/nulled/records/"+nulled, "")
		if code != http.StatusOK || out["team_id"] != nil {
			t.Errorf("set null must keep the child with no target: %d %v", code, out)
		}
	})
}
