package schema

import (
	"strings"
	"testing"

	"github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

func mustNew(t *testing.T, name string, f Fields) *Collection {
	t.Helper()
	c, err := New(name, f)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func insert(t *testing.T, s *store.Store, c *Collection, in map[string]any) string {
	t.Helper()
	rec, err := c.ForCreate(in)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Insert(ctx, c.Name, rec); err != nil {
		t.Fatal(err)
	}
	return rec.String("id")
}

func TestRelationDeclarationErrors(t *testing.T) {
	cases := map[string]*Field{
		"set null on required": Relation("a").Required().OnDelete(SetNull),
		"no target":            Relation(""),
		"default":              Relation("a").Default("x"),
		"on delete on string":  String().OnDelete(Cascade),
	}
	for name, f := range cases {
		if _, err := New("b", Fields{"a_id": f}); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

func TestOrderPutsTargetsFirstAndRejectsCycles(t *testing.T) {
	posts := mustNew(t, "posts", Fields{"author_id": Relation("authors")})
	authors := mustNew(t, "authors", Fields{"parent_id": Relation("authors")})
	order, err := Order([]*Collection{posts, authors})
	if err != nil || order[0] != authors || order[1] != posts {
		t.Fatalf("order %v, err %v", order, err)
	}

	a := mustNew(t, "a", Fields{"b_id": Relation("b")})
	b := mustNew(t, "b", Fields{"c_id": Relation("c")})
	c := mustNew(t, "c", Fields{"a_id": Relation("a")})
	if _, err := Order([]*Collection{a, b, c}); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("want a cycle error, got %v", err)
	}
}

func TestCollectionsAreCreatedInDependencyOrder(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		posts := mustNew(t, "posts", Fields{"author_id": Relation("authors").Required()})
		authors := mustNew(t, "authors", Fields{"boss_id": Relation("authors")})
		if err := Migrate(ctx, s, []*Collection{posts, authors}, Options{}); err != nil {
			t.Fatal(err)
		}
		boss := insert(t, s, authors, map[string]any{})
		insert(t, s, authors, map[string]any{"boss_id": boss})
		insert(t, s, posts, map[string]any{"author_id": boss})

		rec, _ := posts.ForCreate(map[string]any{"author_id": "missing"})
		if err := s.Insert(ctx, "posts", rec); err == nil || s.Classify(err) != store.ErrForeignKey {
			t.Fatalf("want a foreign key error, got %v", err)
		}
		if steps := pendingSteps(t, s, []*Collection{posts, authors}); len(steps) != 0 {
			t.Fatalf("a second run must find nothing to do: %v", steps)
		}
	})
}

func TestRelationToUnknownCollectionFails(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		err := Migrate(ctx, s, coll(t, "posts", Fields{"author_id": Relation("ghosts")}), Options{})
		if err == nil || !strings.Contains(err.Error(), "ghosts") {
			t.Fatalf("got %v", err)
		}
	})
}

func plainPosts(t *testing.T, s *store.Store, ownerIDs ...string) (*Collection, *Collection) {
	t.Helper()
	users := mustNew(t, "users", Fields{"name": String()})
	posts := mustNew(t, "posts", Fields{"owner_id": String()})
	if err := Migrate(ctx, s, []*Collection{users, posts}, Options{}); err != nil {
		t.Fatal(err)
	}
	for _, id := range ownerIDs {
		insert(t, s, posts, map[string]any{"owner_id": id})
	}
	return users, mustNew(t, "posts", Fields{"owner_id": Relation("users")})
}

func TestAddingRelationToExistingTableWithValidData(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		users, _ := plainPosts(t, s)
		owner := insert(t, s, users, map[string]any{"name": "a"})
		posts := mustNew(t, "posts", Fields{"owner_id": String()})
		insert(t, s, posts, map[string]any{"owner_id": owner})

		related := mustNew(t, "posts", Fields{"owner_id": Relation("users")})
		if steps := pendingSteps(t, s, []*Collection{users, related}); len(steps) != 0 {
			t.Fatalf("a valid relation must apply without confirmation: %v", steps)
		}
		if n, _ := s.Count(ctx, "posts", nil); n != 1 {
			t.Fatalf("rows %d", n)
		}
		rec, _ := related.ForCreate(map[string]any{"owner_id": "missing"})
		if err := s.Insert(ctx, "posts", rec); err == nil || s.Classify(err) != store.ErrForeignKey {
			t.Fatalf("the foreign key must be enforced after migration, got %v", err)
		}
	})
}

func TestAddingRelationOverOrphansIsDestructive(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		users, related := plainPosts(t, s, "missing")
		cols := []*Collection{users, related}
		held, err := Sync(ctx, s, cols)
		if err != nil {
			t.Fatal(err)
		}
		if steps := held.Steps(); len(steps) != 1 || !steps[0].Destructive {
			t.Fatalf("steps %v", steps)
		}
		if n, _ := s.Count(ctx, "posts", nil); n != 1 {
			t.Fatal("a held change must leave the data alone")
		}
		if err := Migrate(ctx, s, cols, Options{AllowDestructive: true}); err != nil {
			t.Fatal(err)
		}
		if n, _ := s.Count(ctx, "posts", nil); n != 0 {
			t.Fatalf("orphan rows must be deleted, %d left", n)
		}
	})
}

func TestAddingRequiredRelationToNonEmptyTableIsDestructive(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		users := mustNew(t, "users", Fields{})
		posts := mustNew(t, "posts", Fields{"title": String()})
		if err := Migrate(ctx, s, []*Collection{users, posts}, Options{}); err != nil {
			t.Fatal(err)
		}
		insert(t, s, posts, map[string]any{"title": "x"})

		next := mustNew(t, "posts", Fields{"title": String(), "owner_id": Relation("users").Required()})
		cols := []*Collection{users, next}
		if steps := pendingSteps(t, s, cols); len(steps) != 1 || !steps[0].Destructive {
			t.Fatalf("steps %v", steps)
		}
		if err := Migrate(ctx, s, cols, Options{AllowDestructive: true}); err != nil {
			t.Fatal(err)
		}
		if n, _ := s.Count(ctx, "posts", nil); n != 0 {
			t.Fatalf("rows %d", n)
		}
		owner := insert(t, s, users, map[string]any{})
		insert(t, s, next, map[string]any{"title": "y", "owner_id": owner})
	})
}

func TestAddingOptionalRelationToNonEmptyTableIsSafe(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		users := mustNew(t, "users", Fields{})
		posts := mustNew(t, "posts", Fields{"title": String()})
		if err := Migrate(ctx, s, []*Collection{users, posts}, Options{}); err != nil {
			t.Fatal(err)
		}
		insert(t, s, posts, map[string]any{"title": "x"})
		next := mustNew(t, "posts", Fields{"title": String(), "owner_id": Relation("users")})
		if steps := pendingSteps(t, s, []*Collection{users, next}); len(steps) != 0 {
			t.Fatalf("steps %v", steps)
		}
		if n, _ := s.Count(ctx, "posts", nil); n != 1 {
			t.Fatalf("rows %d", n)
		}
		rec, _ := next.ForCreate(map[string]any{"owner_id": "missing"})
		if err := s.Insert(ctx, "posts", rec); err == nil {
			t.Fatal("the new relation must be a foreign key")
		}
	})
}

func TestChangingAndRemovingRelation(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		users := mustNew(t, "users", Fields{})
		restrict := mustNew(t, "posts", Fields{"owner_id": Relation("users")})
		if err := Migrate(ctx, s, []*Collection{users, restrict}, Options{}); err != nil {
			t.Fatal(err)
		}
		owner := insert(t, s, users, map[string]any{})
		insert(t, s, restrict, map[string]any{"owner_id": owner})

		cascade := mustNew(t, "posts", Fields{"owner_id": Relation("users").OnDelete(Cascade)})
		if steps := pendingSteps(t, s, []*Collection{users, cascade}); len(steps) != 0 {
			t.Fatalf("steps %v", steps)
		}
		if _, err := s.Delete(ctx, "users", store.Eq("id", owner)); err != nil {
			t.Fatalf("cascade must apply after the change: %v", err)
		}
		if n, _ := s.Count(ctx, "posts", nil); n != 0 {
			t.Fatalf("rows %d", n)
		}

		plain := mustNew(t, "posts", Fields{"owner_id": String()})
		if steps := pendingSteps(t, s, []*Collection{users, plain}); len(steps) != 0 {
			t.Fatalf("steps %v", steps)
		}
		insert(t, s, plain, map[string]any{"owner_id": "anything"})
	})
}

func TestRebuildingReferencedTableKeepsItsChildren(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		users := mustNew(t, "users", Fields{"name": String()})
		posts := mustNew(t, "posts", Fields{"owner_id": Relation("users").Required().OnDelete(Cascade)})
		if err := Migrate(ctx, s, []*Collection{users, posts}, Options{}); err != nil {
			t.Fatal(err)
		}
		owner := insert(t, s, users, map[string]any{"name": "a"})
		insert(t, s, posts, map[string]any{"owner_id": owner})

		next := mustNew(t, "users", Fields{"name": String().Required()})
		if err := Migrate(ctx, s, []*Collection{next, posts}, Options{}); err != nil {
			t.Fatal(err)
		}
		if n, _ := s.Count(ctx, "posts", nil); n != 1 {
			t.Fatalf("rebuilding users must not cascade into posts, %d left", n)
		}
		if n, _ := s.Count(ctx, "users", nil); n != 1 {
			t.Fatalf("users %d", n)
		}
	})
}
