package schema

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

var ctx = context.Background()

func coll(t *testing.T, name string, f Fields) []*Collection {
	t.Helper()
	c, err := New(name, f)
	if err != nil {
		t.Fatal(err)
	}
	return []*Collection{c}
}

func mustExec(t *testing.T, s *store.Store, q string, args ...any) {
	t.Helper()
	if err := s.Exec(ctx, q, args...); err != nil {
		t.Fatal(err)
	}
}

func seed(t *testing.T, s *store.Store, cols []*Collection, rows ...map[string]any) {
	t.Helper()
	if err := Migrate(ctx, s, cols, Options{}); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		rec, err := cols[0].ForCreate(r)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Insert(ctx, cols[0].Name, rec); err != nil {
			t.Fatal(err)
		}
	}
}

func pendingSteps(t *testing.T, s *store.Store, cols []*Collection) []Step {
	t.Helper()
	p, err := Sync(ctx, s, cols)
	if err != nil {
		t.Fatal(err)
	}
	return p.Steps()
}

func TestSafeChangesApplyAutomatically(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		seed(t, s, coll(t, "posts", Fields{"title": String()}), map[string]any{"title": "a"})

		next := coll(t, "posts", Fields{
			"title": String(),
			"views": Int().Default(0),
			"slug":  String().Unique(),
			"body":  String().Required().Default("none"),
		})
		next = append(next, coll(t, "tags", Fields{"name": String()})[0])
		if steps := pendingSteps(t, s, next); len(steps) != 0 {
			t.Fatalf("pending: %v", steps)
		}
		rows, err := s.Select(ctx, "posts", store.Query{})
		if err != nil || len(rows) != 1 || rows[0].String("title") != "a" || rows[0].String("body") != "none" {
			t.Fatalf("rows=%v err=%v", rows, err)
		}
		if _, err := s.Select(ctx, "tags", store.Query{}); err != nil {
			t.Fatal(err)
		}
		if steps := pendingSteps(t, s, next); len(steps) != 0 {
			t.Fatalf("second run not idempotent: %v", steps)
		}
		log, _ := s.Select(ctx, "_orbit_migrations", store.Query{})
		if len(log) < 5 {
			t.Errorf("migration log: %v", log)
		}
	})
}

func TestSafeConstraintChanges(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		seed(t, s, coll(t, "posts", Fields{"title": String().Required(), "slug": String().Unique()}), map[string]any{"title": "a", "slug": "x"})
		next := coll(t, "posts", Fields{"title": String(), "slug": String()})
		if steps := pendingSteps(t, s, next); len(steps) != 0 {
			t.Fatalf("pending: %v", steps)
		}
		cols, _ := s.Dialect().Columns(ctx, s, "posts")
		if cols["title"].NotNull || cols["slug"].Unique {
			t.Errorf("constraints not removed: %v", cols)
		}
		mustExec(t, s, `INSERT INTO posts (id, slug, created_at, updated_at) VALUES ('2', 'x', '', '')`)
	})
}

func destructiveCase(t *testing.T, s *store.Store, old, next Fields, rows []map[string]any, want string) []*Collection {
	t.Helper()
	seed(t, s, coll(t, "posts", old), rows...)
	cols := coll(t, "posts", next)
	steps := pendingSteps(t, s, cols)
	found := false
	for _, st := range steps {
		found = found || st.Destructive && strings.Contains(st.Description, want)
	}
	if !found {
		t.Fatalf("want destructive step containing %q, got %v", want, steps)
	}
	return cols
}

func TestDestructiveKindsAreDetectedAndNotApplied(t *testing.T) {
	row := []map[string]any{{"title": "a", "n": 1}, {"title": "a", "n": 2}}
	old := Fields{"title": String(), "n": Int()}
	cases := map[string]struct {
		next Fields
		want string
	}{
		"drop field":  {Fields{"title": String()}, "drop field posts.n"},
		"rename":      {Fields{"title": String(), "count": Int()}, "drop field posts.n"},
		"text to int": {Fields{"title": Int(), "n": Int()}, "change type of posts.title"},
		"unique":      {Fields{"title": String().Unique(), "n": Int()}, "add unique to posts.title: 1 rows"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			storetest.Each(t, func(t *testing.T, s *store.Store) {
				destructiveCase(t, s, old, tc.next, row, tc.want)
				n, _ := s.Count(ctx, "posts", nil)
				cols, _ := s.Dialect().Columns(ctx, s, "posts")
				if n != 2 || len(cols) != 5 {
					t.Errorf("destructive step was applied: rows=%d cols=%v", n, cols)
				}
			})
		})
	}
	t.Run("drop collection", func(t *testing.T) {
		storetest.Each(t, func(t *testing.T, s *store.Store) {
			seed(t, s, coll(t, "posts", old))
			steps := pendingSteps(t, s, coll(t, "other", Fields{}))
			if len(steps) != 1 || !steps[0].Destructive || !strings.Contains(steps[0].Description, `drop collection "posts"`) {
				t.Fatalf("steps: %v", steps)
			}
			if _, err := s.Select(ctx, "posts", store.Query{}); err != nil {
				t.Errorf("posts dropped: %v", err)
			}
			if _, err := s.Select(ctx, "other", store.Query{}); err != nil {
				t.Errorf("safe step of another collection not applied: %v", err)
			}
		})
	})
	t.Run("migration tables are not collections", func(t *testing.T) {
		storetest.Each(t, func(t *testing.T, s *store.Store) {
			seed(t, s, coll(t, "posts", old))
			if steps := pendingSteps(t, s, coll(t, "posts", old)); len(steps) != 0 {
				t.Fatalf("steps: %v", steps)
			}
		})
	})
}

func TestUniqueOnCleanDataIsSafe(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		seed(t, s, coll(t, "posts", Fields{"slug": String()}), map[string]any{"slug": "a"}, map[string]any{"slug": "b"}, map[string]any{})
		if steps := pendingSteps(t, s, coll(t, "posts", Fields{"slug": String().Unique()})); len(steps) != 0 {
			t.Fatalf("pending: %v", steps)
		}
	})
}

func TestFlagAppliesDestructiveAndKeepsData(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		old := Fields{"title": String(), "slug": String(), "gone": String()}
		cols := destructiveCase(t, s, old, Fields{"title": String(), "slug": String().Unique(), "views": Int().Default(7)}, []map[string]any{
			{"title": "first", "slug": "dup", "gone": "x"},
			{"title": "second", "slug": "dup"},
			{"title": "third", "slug": "ok"},
		}, "drop field")
		if err := Migrate(ctx, s, cols, Options{AllowDestructive: true}); err != nil {
			t.Fatal(err)
		}
		rows, err := s.Select(ctx, "posts", store.Query{Sort: []string{"title"}})
		if err != nil || len(rows) != 2 {
			t.Fatalf("rows=%v err=%v", rows, err)
		}
		if rows[0].String("title") != "first" || rows[1].String("slug") != "ok" || rows[0].Time("created_at").IsZero() || len(rows[0].String("id")) != 16 {
			t.Errorf("data not preserved: %v", rows)
		}
		if _, ok := rows[0]["gone"]; ok {
			t.Error("dropped field still present")
		}
		if steps := pendingSteps(t, s, cols); len(steps) != 0 {
			t.Errorf("still pending: %v", steps)
		}
		log, _ := s.Select(ctx, "_orbit_migrations", store.Query{Filter: store.Eq("destructive", true)})
		if len(log) == 0 {
			t.Error("destructive migration not recorded")
		}
	})
}

func TestMigrateWithoutTerminalFails(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		cols := destructiveCase(t, s, Fields{"a": String(), "b": String()}, Fields{"a": String()}, nil, "drop field")
		err := Migrate(ctx, s, cols, Options{})
		if err == nil || !strings.Contains(err.Error(), "--allow-destructive") {
			t.Fatalf("err: %v", err)
		}
		if got, _ := s.Dialect().Columns(ctx, s, "posts"); len(got) != 5 {
			t.Errorf("columns changed: %v", got)
		}
	})
}

func TestMigrateConfirmAndCancel(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		cols := destructiveCase(t, s, Fields{"a": String(), "b": String()}, Fields{"a": String()}, nil, "drop field")
		var asked []Step
		err := Migrate(ctx, s, cols, Options{Confirm: func(st []Step) (bool, error) { asked = st; return false, nil }})
		if !errors.Is(err, ErrCancelled) || len(asked) != 1 {
			t.Fatalf("cancel: err=%v asked=%v", err, asked)
		}
		if got, _ := s.Dialect().Columns(ctx, s, "posts"); len(got) != 5 {
			t.Errorf("cancel changed columns: %v", got)
		}
		if err := Migrate(ctx, s, cols, Options{Confirm: func([]Step) (bool, error) { return true, nil }}); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.Dialect().Columns(ctx, s, "posts"); len(got) != 4 {
			t.Errorf("confirm did not apply: %v", got)
		}
	})
}

func TestRequiredFieldWithoutDefaultOnFilledTable(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		seed(t, s, coll(t, "posts", Fields{"a": String()}), map[string]any{"a": "x"})
		if _, err := Sync(ctx, s, coll(t, "posts", Fields{"a": String(), "b": String().Required()})); err == nil {
			t.Fatal("required field without default accepted on filled table")
		}
	})
}

func TestFailedMigrationRollsBack(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		seed(t, s, coll(t, "posts", Fields{"a": String()}), map[string]any{"a": "x"})
		// SQLite fails on the leftover table of the rebuild; PostgreSQL on casting "x" to a number.
		next := Fields{"a": String(), "b": String().Required().Default("d")}
		if s.Dialect().Name() == "sqlite" {
			mustExec(t, s, `CREATE VIEW "posts__new" AS SELECT 1`)
		} else {
			next["a"] = Int()
		}
		if err := Migrate(ctx, s, coll(t, "posts", next), Options{AllowDestructive: true}); err == nil {
			t.Fatal("expected the migration to fail")
		}
		rows, _ := s.Select(ctx, "posts", store.Query{})
		cols, _ := s.Dialect().Columns(ctx, s, "posts")
		if len(rows) != 1 || len(cols) != 4 || cols["a"].Type != store.Text {
			t.Errorf("rows=%v cols=%v", rows, cols)
		}
		log, _ := s.Rows(ctx, "SELECT * FROM _orbit_migrations WHERE collection = 'posts' AND description LIKE 'add field%'")
		if len(log) != 0 {
			t.Errorf("failed migration recorded: %v", log)
		}
	})
}

func TestTypeChangeAndDropKeepData(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		seed(t, s, coll(t, "posts", Fields{"title": String(), "n": Int(), "m": Int(), "ok": Bool(), "gone": String()}),
			map[string]any{"title": "a", "n": 3, "m": 4, "ok": true, "gone": "x"},
			map[string]any{"title": "b", "n": 5, "m": 6, "ok": false})
		oid := func() int64 {
			r, err := s.Rows(ctx, `SELECT 'posts'::regclass::oid AS oid`)
			if err != nil {
				t.Fatal(err)
			}
			return r[0].Int("oid")
		}
		native := s.Dialect().Name() == "postgres"
		var before int64
		if native {
			before = oid()
		}

		next := coll(t, "posts", Fields{"title": String(), "n": Float(), "m": String(), "ok": Bool()})
		if steps := pendingSteps(t, s, next); len(steps) != 3 || !steps[2].Destructive {
			t.Fatalf("the collection must be held back for the drop: %v", steps)
		}
		if err := Migrate(ctx, s, next, Options{AllowDestructive: true}); err != nil {
			t.Fatal(err)
		}

		cols, _ := s.Dialect().Columns(ctx, s, "posts")
		if _, ok := cols["gone"]; ok || cols["n"].Type != store.Real || cols["m"].Type != store.Text || cols["ok"].Type != store.Bool && native {
			t.Errorf("columns: %v", cols)
		}
		rows, err := s.Select(ctx, "posts", store.Query{Sort: []string{"title"}})
		if err != nil || len(rows) != 2 {
			t.Fatalf("rows=%v err=%v", rows, err)
		}
		if rows[0].Float("n") != 3 || rows[1].Float("n") != 5 || rows[0].String("m") != "4" || !rows[0].Bool("ok") || rows[1].Bool("ok") {
			t.Errorf("data changed: %v", rows)
		}
		if native && oid() != before {
			t.Error("table was rebuilt instead of altered in place")
		}
		if steps := pendingSteps(t, s, next); len(steps) != 0 {
			t.Errorf("still pending: %v", steps)
		}
	})
}

func TestConstraintChangesKeepData(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		seed(t, s, coll(t, "posts", Fields{"slug": String(), "note": String()}),
			map[string]any{"slug": "dup", "note": "first"},
			map[string]any{"slug": "dup", "note": "second"},
			map[string]any{"slug": "ok", "note": "third"},
			map[string]any{"note": "fourth"})
		next := coll(t, "posts", Fields{"slug": String().Unique(), "note": String().Required()})
		if err := Migrate(ctx, s, next, Options{AllowDestructive: true}); err != nil {
			t.Fatal(err)
		}
		rows, err := s.Select(ctx, "posts", store.Query{Sort: []string{"note"}})
		if err != nil || len(rows) != 3 || rows[0].String("note") != "first" || rows[1].String("note") != "fourth" || rows[2].String("note") != "third" {
			t.Fatalf("rows=%v err=%v", rows, err)
		}
		cols, _ := s.Dialect().Columns(ctx, s, "posts")
		if !cols["slug"].Unique || !cols["note"].NotNull {
			t.Errorf("constraints missing: %v", cols)
		}
		dup := store.Record{"id": "z", "slug": "ok", "note": "n", "created_at": "", "updated_at": ""}
		if err := s.Insert(ctx, "posts", dup); s.Classify(err) != store.ErrUnique {
			t.Errorf("duplicate accepted: %v", err)
		}
		if err := Migrate(ctx, s, coll(t, "posts", Fields{"slug": String(), "note": String()}), Options{}); err != nil {
			t.Fatal(err)
		}
		if err := s.Insert(ctx, "posts", dup); err != nil {
			t.Errorf("unique not removed: %v", err)
		}
	})
}
