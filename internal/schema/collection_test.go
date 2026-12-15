package schema

import (
	"context"
	"strings"
	"testing"

	"github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

func posts(t *testing.T) *Collection {
	t.Helper()
	c, err := New("posts", Fields{
		"title":     String().Required(),
		"slug":      String().Unique(),
		"views":     Int().Default(0),
		"score":     Float(),
		"published": Bool().Default(false),
		"at":        Time(),
		"secret":    Password(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestNames(t *testing.T) {
	for _, name := range []string{"", "Posts", "1a", "a-b", "_x", strings.Repeat("a", 64)} {
		if _, err := New(name, Fields{}); err == nil {
			t.Errorf("collection name %q accepted", name)
		}
	}
	for _, field := range []string{"id", "created_at", "updated_at", "Bad", "a b"} {
		if _, err := New("x", Fields{field: String()}); err == nil {
			t.Errorf("field name %q accepted", field)
		}
	}
	if _, err := New("x", Fields{"n": Int().Default("a")}); err == nil {
		t.Error("default of the wrong type accepted")
	}
	if _, err := New("x", Fields{"p": Password().Default("a")}); err == nil {
		t.Error("password default accepted")
	}
}

func TestCreateRequiredDefaultsAndGenerated(t *testing.T) {
	c := posts(t)
	if _, err := c.ForCreate(map[string]any{}); err == nil || !strings.Contains(err.Error(), "title is required") {
		t.Fatalf("missing required field: %v", err)
	}
	if _, err := c.ForCreate(map[string]any{"title": ""}); err == nil {
		t.Fatal("empty required string accepted")
	}
	rec, err := c.ForCreate(map[string]any{"title": "Hi"})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Int("views") != 0 || rec["published"] != false {
		t.Errorf("defaults not applied: %v", rec)
	}
	if len(rec.String("id")) != 16 || rec.String("created_at") == "" || rec["created_at"] != rec["updated_at"] {
		t.Errorf("generated fields: %v", rec)
	}
	other, _ := c.ForCreate(map[string]any{"title": "Hi"})
	if other.String("id") == rec.String("id") {
		t.Error("ids are not unique")
	}
}

func TestCoercionAndWrongTypes(t *testing.T) {
	c := posts(t)
	rec, err := c.ForCreate(map[string]any{"title": "a", "views": float64(3), "score": 2.0, "published": true, "at": "2026-01-02T03:04:05+02:00"})
	if err != nil {
		t.Fatal(err)
	}
	if rec["views"] != int64(3) || rec.Float("score") != 2 || rec.Time("at").UTC().Hour() != 1 {
		t.Errorf("coercion: %v", rec)
	}
	bad := map[string]any{"title": 1, "views": 1.5, "score": "x", "published": "yes", "at": "yesterday", "secret": 5}
	_, err = c.ForCreate(bad)
	ve, ok := err.(ValidationError)
	if !ok || len(ve) != len(bad) {
		t.Fatalf("want %d errors, got %v", len(bad), err)
	}
}

func TestUnknownFieldsRejected(t *testing.T) {
	c := posts(t)
	for _, k := range []string{"nope", "id", "created_at", "updated_at"} {
		if _, err := c.ForCreate(map[string]any{"title": "a", k: "x"}); err == nil {
			t.Errorf("unknown field %q accepted on create", k)
		}
		if _, err := c.ForUpdate(map[string]any{k: "x"}); err == nil {
			t.Errorf("unknown field %q accepted on update", k)
		}
	}
}

func TestUpdateIsPartial(t *testing.T) {
	c := posts(t)
	rec, err := c.ForUpdate(map[string]any{"views": 4})
	if err != nil {
		t.Fatal(err)
	}
	if len(rec) != 2 || rec.Int("views") != 4 || rec.String("updated_at") == "" {
		t.Errorf("update record: %v", rec)
	}
	if _, err := c.ForUpdate(map[string]any{"title": nil}); err == nil {
		t.Error("required field cleared")
	}
	if rec, err := c.ForUpdate(map[string]any{"score": nil}); err != nil || rec["score"] != nil {
		t.Errorf("optional field not cleared: %v %v", rec, err)
	}
}

func TestUniqueEnforcedByTable(t *testing.T) {
	c := posts(t)
	ctx := context.Background()
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		create := c.CreateSQL(s.Dialect())
		if !strings.Contains(create, `"slug" TEXT UNIQUE`) {
			t.Fatalf("no unique constraint: %s", create)
		}
		if err := s.Exec(ctx, create); err != nil {
			t.Fatal(err)
		}
		for i, wantErr := range []bool{false, true} {
			rec, err := c.ForCreate(map[string]any{"title": "a", "slug": "same"})
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Insert(ctx, "posts", rec); (err != nil) != wantErr {
				t.Errorf("insert %d: err=%v", i, err)
			}
		}
		rows, err := s.Select(ctx, "posts", store.Query{})
		if err != nil || len(rows) != 1 {
			t.Fatalf("rows=%v err=%v", rows, err)
		}
		if rows[0].Int("views") != 0 || rows[0].Time("created_at").IsZero() {
			t.Errorf("stored row: %v", rows[0])
		}
	})
}

func TestPasswordHashedAndOmitted(t *testing.T) {
	c := posts(t)
	rec, err := c.ForCreate(map[string]any{"title": "a", "secret": "hunter22"})
	if err != nil {
		t.Fatal(err)
	}
	hash := rec.String("secret")
	if !strings.HasPrefix(hash, "$argon2id$") || strings.Contains(hash, "hunter22") {
		t.Fatalf("not hashed: %q", hash)
	}
	if !CheckPassword("hunter22", hash) || CheckPassword("hunter23", hash) || CheckPassword("hunter22", "garbage") {
		t.Error("CheckPassword wrong")
	}
	again, _ := c.ForCreate(map[string]any{"title": "a", "secret": "hunter22"})
	if again.String("secret") == hash {
		t.Error("salt not random")
	}
	pub := c.Public(rec)
	if _, ok := pub["secret"]; ok || pub.String("title") != "a" {
		t.Errorf("public record: %v", pub)
	}
	if _, ok := rec["secret"]; !ok {
		t.Error("Public modified the original")
	}
	upd, err := c.ForUpdate(map[string]any{"secret": "newpass"})
	if err != nil || !strings.HasPrefix(upd.String("secret"), "$argon2id$") {
		t.Errorf("update not hashed: %v %v", upd, err)
	}
}
