package store_test

import (
	"slices"
	"testing"

	. "github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

func pathStore(t *testing.T, s *Store) {
	t.Helper()
	d := s.Dialect()
	for _, q := range []string{
		`CREATE TABLE orgs (id TEXT PRIMARY KEY, active ` + d.TypeSQL(Bool) + `)`,
		`CREATE TABLE teams (id TEXT PRIMARY KEY, org_id TEXT REFERENCES orgs(id), secret TEXT)`,
		`CREATE TABLE tasks (id TEXT PRIMARY KEY, team_id TEXT REFERENCES teams(id))`,
	} {
		if err := s.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	rows := map[string][]Record{
		"orgs":  {{"id": "o1", "active": true}, {"id": "o2", "active": false}},
		"teams": {{"id": "t1", "org_id": "o1"}, {"id": "t2", "org_id": "o2"}, {"id": "t3", "org_id": nil}},
		"tasks": {{"id": "k1", "team_id": "t1"}, {"id": "k2", "team_id": "t2"}, {"id": "k3", "team_id": "t3"}, {"id": "k4", "team_id": nil}},
	}
	for _, table := range []string{"orgs", "teams", "tasks"} {
		for _, r := range rows[table] {
			if err := s.Insert(ctx, table, r); err != nil {
				t.Fatal(err)
			}
		}
	}
	s.SetPaths(func(table, field string) (string, bool) {
		switch table + "." + field {
		case "tasks.team_id":
			return "teams", true
		case "teams.org_id":
			return "orgs", true
		case "tasks.id", "teams.id", "orgs.id", "orgs.active":
			return "", true
		}
		return "", false
	})
}

func TestFilterPaths(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *Store) {
		pathStore(t, s)
		sel := func(f Filter) []string {
			t.Helper()
			recs, err := s.Select(ctx, "tasks", Query{Filter: f, Sort: []string{"id"}})
			if err != nil {
				t.Fatal(err)
			}
			var out []string
			for _, r := range recs {
				out = append(out, r.String("id"))
			}
			return out
		}
		for name, tc := range map[string]struct {
			f    Filter
			want []string
		}{
			"one hop":      {Eq("team_id.org_id", "o1"), []string{"k1"}},
			"two hops":     {Eq("team_id.org_id.active", true), []string{"k1"}},
			"two hops ne":  {Eq("team_id.org_id.active", false), []string{"k2"}},
			"in":           {In("team_id.org_id.id", "o1", "o2"), []string{"k1", "k2"}},
			"combined":     {Or(Eq("team_id.org_id.active", true), Eq("id", "k4")), []string{"k1", "k4"}},
			"null target":  {Eq("team_id.org_id", nil), []string{"k3"}},
			"null != rel":  {Ne("team_id.org_id", "o1"), []string{"k2"}},
			"null in path": {Eq("team_id.org_id.active", nil), nil},
		} {
			if got := sel(tc.f); !slices.Equal(got, tc.want) {
				t.Errorf("%s: got %v, want %v", name, got, tc.want)
			}
		}

		n, err := s.Update(ctx, "tasks", Eq("team_id.org_id.active", true), Record{"team_id": nil})
		if err != nil || n != 1 {
			t.Errorf("update through path: %d %v", n, err)
		}
		n, err = s.Delete(ctx, "tasks", Eq("team_id.org_id.active", false))
		if err != nil || n != 1 {
			t.Errorf("delete through path: %d %v", n, err)
		}
	})
}

func TestFilterPathsRejected(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *Store) {
		pathStore(t, s)
		for _, field := range []string{
			"team_id.nope",
			"nope.id",
			"team_id.secret",
			"id.id",
			"team_id.",
			".id",
			"team_id.org_id.active.x",
			`team_id.id" OR 1=1 --`,
			`team_id.id; DROP TABLE tasks`,
			`team_id."id"`,
			"team_id.id) OR (1=1",
		} {
			_, err := s.Select(ctx, "tasks", Query{Filter: Eq(field, "o1")})
			if err == nil {
				t.Errorf("%q must be rejected", field)
			}
		}
		if n, err := s.Count(ctx, "tasks", nil); err != nil || n != 4 {
			t.Errorf("tasks table damaged: %d %v", n, err)
		}
	})
}

func TestFilterPathsNeedResolver(t *testing.T) {
	each(t, func(t *testing.T, s *Store) {
		if _, err := s.Select(ctx, "posts", Query{Filter: Eq("a.b", 1)}); err == nil {
			t.Error("a path without a resolver must be rejected")
		}
	})
}
