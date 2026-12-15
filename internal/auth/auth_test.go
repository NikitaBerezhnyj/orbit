package auth

import (
	"context"
	"strings"
	"testing"

	"github.com/NikitaBerezhnyj/orbit/internal/schema"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

var ctx = context.Background()

func setup(t *testing.T, s *store.Store, extra schema.Fields) {
	t.Helper()
	users, err := Users(extra)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Exec(ctx, `CREATE TABLE IF NOT EXISTS _orbit_roles (id TEXT PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if err := schema.Migrate(ctx, s, []*schema.Collection{users}, schema.Options{}); err != nil {
		t.Fatal(err)
	}
}

func addRole(t *testing.T, s *store.Store, id string) {
	t.Helper()
	if err := s.Exec(ctx, `INSERT INTO _orbit_roles (id) VALUES (?)`, id); err != nil {
		t.Fatal(err)
	}
}

func roleIDs(t *testing.T, s *store.Store) []string {
	t.Helper()
	rows, err := s.Rows(ctx, `SELECT id FROM _orbit_roles ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range rows {
		ids = append(ids, r.String("id"))
	}
	return ids
}

func addUser(t *testing.T, s *store.Store, email string, role Role) {
	t.Helper()
	users, _ := Users(nil)
	rec, err := users.ForCreate(map[string]any{"email": email, "password": "secret-password", "role_id": string(role)})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Insert(ctx, "users", rec); err != nil {
		t.Fatal(err)
	}
}

func TestValidate(t *testing.T) {
	cases := map[string]Roles{
		"no default":         {Declared: []Role{"admin"}},
		"undeclared default": {Declared: []Role{"admin"}, Default: "user"},
		"duplicate":          {Declared: []Role{"admin", "admin"}, Default: "admin"},
		"empty role":         {Declared: []Role{""}, Default: ""},
	}
	for name, r := range cases {
		if err := r.Validate(); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
	ok := Roles{Declared: []Role{"admin", "user"}, Default: "user"}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestSyncRejectsInvalidRoles(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		setup(t, s, nil)
		r := Roles{Declared: []Role{"admin"}, Default: "user"}
		if _, err := r.Sync(ctx, s); err == nil || !strings.Contains(err.Error(), "default role") {
			t.Fatalf("got %v", err)
		}
	})
}

func TestSyncAddsAndRemovesUnusedRoles(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		setup(t, s, nil)
		r := Roles{Declared: []Role{"admin", "user"}, Default: "user"}
		held, err := r.Sync(ctx, s)
		if err != nil || len(held.Steps()) != 0 {
			t.Fatalf("held %v err %v", held.Steps(), err)
		}
		if got := roleIDs(t, s); strings.Join(got, ",") != "admin,user" {
			t.Fatalf("roles %v", got)
		}
		r = Roles{Declared: []Role{"user", "editor"}, Default: "user"}
		held, err = r.Sync(ctx, s)
		if err != nil || len(held.Steps()) != 0 {
			t.Fatalf("held %v err %v", held.Steps(), err)
		}
		if got := roleIDs(t, s); strings.Join(got, ",") != "editor,user" {
			t.Fatalf("roles %v", got)
		}
		if _, err := r.Sync(ctx, s); err != nil {
			t.Fatalf("sync is not idempotent: %v", err)
		}
	})
}

func TestRemovingRoleInUseIsDestructive(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		setup(t, s, nil)
		both := Roles{Declared: []Role{"admin", "user"}, Default: "user"}
		if _, err := both.Sync(ctx, s); err != nil {
			t.Fatal(err)
		}
		addUser(t, s, "a@x.io", "admin")
		addUser(t, s, "b@x.io", "user")

		only := Roles{Declared: []Role{"user"}, Default: "user"}
		held, err := only.Sync(ctx, s)
		if err != nil {
			t.Fatal(err)
		}
		steps := held.Steps()
		if len(steps) != 1 || !steps[0].Destructive || !strings.Contains(steps[0].Description, `"admin"`) {
			t.Fatalf("steps %+v", steps)
		}
		if n, _ := s.Count(ctx, "users", nil); n != 2 {
			t.Fatalf("users deleted before confirmation: %d", n)
		}
		if got := roleIDs(t, s); strings.Join(got, ",") != "admin,user" {
			t.Fatalf("role removed before confirmation: %v", got)
		}

		err = schema.Resolve(ctx, s, held, schema.Options{})
		if err == nil || !strings.Contains(err.Error(), "--allow-destructive") {
			t.Fatalf("got %v", err)
		}
		if err := schema.Resolve(ctx, s, held, schema.Options{AllowDestructive: true}); err != nil {
			t.Fatal(err)
		}
		if n, _ := s.Count(ctx, "users", nil); n != 1 {
			t.Fatalf("users %d", n)
		}
		if got := roleIDs(t, s); strings.Join(got, ",") != "user" {
			t.Fatalf("roles %v", got)
		}
	})
}

func TestUserFieldExtension(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		setup(t, s, schema.Fields{"name": schema.String().Required()})
		addRole(t, s, "user")
		users, _ := Users(schema.Fields{"name": schema.String().Required()})
		if _, err := users.ForCreate(map[string]any{"email": "a@x.io", "password": "pw", "role_id": "user"}); err == nil {
			t.Fatal("extra required field not enforced")
		}
		rec, err := users.ForCreate(map[string]any{"email": "a@x.io", "password": "pw", "role_id": "user", "name": "Ann"})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Insert(ctx, "users", rec); err != nil {
			t.Fatal(err)
		}
		rec2, _ := users.ForCreate(map[string]any{"email": "a@x.io", "password": "pw", "role_id": "user", "name": "Bob"})
		if err := s.Insert(ctx, "users", rec2); err == nil {
			t.Fatal("email must be unique")
		}
		if _, ok := users.Public(rec)["password"]; ok {
			t.Fatal("password leaked")
		}
	})
}

func TestUserFieldsCannotRedefineBuiltins(t *testing.T) {
	for _, n := range []string{"email", "password", "role_id"} {
		if _, err := Users(schema.Fields{n: schema.String()}); err == nil {
			t.Errorf("%s: want error", n)
		}
	}
}

func TestUser(t *testing.T) {
	u := UserFromRecord(store.Record{"id": "i1", "email": "a@x.io", "role_id": "admin"})
	if u.ID != "i1" || u.Email != "a@x.io" || u.Role != "admin" {
		t.Fatalf("%+v", u)
	}
	if !u.HasRole("admin") || u.HasRole("user") {
		t.Fatal("HasRole")
	}
}
