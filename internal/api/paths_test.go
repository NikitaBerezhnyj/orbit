package api

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/NikitaBerezhnyj/orbit/internal/schema"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

func TestFilterPaths(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		orgs, err := schema.New("orgs", schema.Fields{"name": schema.String(), "active": schema.Bool()})
		if err != nil {
			t.Fatal(err)
		}
		teams, err := schema.New("teams", schema.Fields{"name": schema.String(), "org_id": schema.Relation("orgs"), "token": schema.Password()})
		if err != nil {
			t.Fatal(err)
		}
		tasks, err := schema.New("tasks", schema.Fields{"title": schema.String(), "team_id": schema.Relation("teams")})
		if err != nil {
			t.Fatal(err)
		}
		e := newEnvHooks(t, s, func(r *Rules) {
			for _, n := range []string{"orgs", "teams", "tasks"} {
				r.Set(Read, n, func(*Ctx) store.Filter { return store.All() })
				r.SetCreate(n, func(*Ctx) bool { return true })
			}
			r.Set(Read, "tasks", func(*Ctx) store.Filter { return store.Ne("team_id.org_id.name", "hidden") })
			r.Set(Read, "teams", func(*Ctx) store.Filter { return store.Eq("org_id.active", true) })
		}, func(*Hooks) {}, orgs, teams, tasks)

		o1 := e.create("orgs", `{"name":"acme","active":true}`)
		o2 := e.create("orgs", `{"name":"idle","active":false}`)
		o3 := e.create("orgs", `{"name":"hidden","active":true}`)
		ta := e.create("teams", fmt.Sprintf(`{"name":"a","org_id":%q}`, o1))
		tb := e.create("teams", fmt.Sprintf(`{"name":"b","org_id":%q}`, o2))
		tc := e.create("teams", fmt.Sprintf(`{"name":"c","org_id":%q}`, o3))
		e.create("teams", `{"name":"d"}`)
		e.create("tasks", fmt.Sprintf(`{"title":"1","team_id":%q}`, ta))
		e.create("tasks", fmt.Sprintf(`{"title":"2","team_id":%q}`, tb))
		e.create("tasks", fmt.Sprintf(`{"title":"3","team_id":%q}`, tc))
		e.create("tasks", `{"title":"4"}`)

		list := func(coll, query string) (int, []string) {
			t.Helper()
			code, out := e.do("", "GET", "/api/collections/"+coll+"/records?sort="+"id&"+query, "")
			if code != http.StatusOK {
				return code, nil
			}
			key := "title"
			if coll != "tasks" {
				key = "name"
			}
			var got []string
			for _, it := range out["items"].([]any) {
				got = append(got, it.(map[string]any)[key].(string))
			}
			slices.Sort(got)
			return code, got
		}
		check := func(coll, query string, want ...string) {
			t.Helper()
			if code, got := list(coll, query); code != http.StatusOK || !slices.Equal(got, want) {
				t.Errorf("%s?%s: %d %v, want %v", coll, query, code, got, want)
			}
		}

		// the rule on tasks follows two hops; tasks without team or org never match Ne
		check("tasks", "", "1", "2")
		check("teams", "", "a", "c")
		check("tasks", "team_id.name=a", "1")
		check("tasks", "team_id.org_id.active=false", "2")
		check("tasks", "team_id.org_id.name=acme", "1")
		check("tasks", "team_id.org_id.active=true&team_id.name=a", "1")
		check("teams", "org_id.name=acme", "a")
		check("tasks", "team_id.name=zzz")

		for _, q := range []string{
			"team_id.nope=1",
			"title.x=1",
			"team_id.token=x",
			"team_id.org_id.team_id.name=a",
			"team_id.org_id.active=maybe",
			"team_id.=a",
			"nope.name=a",
			url.QueryEscape(`team_id.name" OR 1=1 --`) + "=a",
			url.QueryEscape("team_id.name;DROP TABLE tasks") + "=a",
		} {
			if code, _ := list("tasks", q); code != http.StatusBadRequest {
				t.Errorf("%s: %d, want 400", q, code)
			}
		}
		check("tasks", "", "1", "2")
	})
}
