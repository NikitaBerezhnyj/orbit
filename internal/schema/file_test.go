package schema

import (
	"context"
	"testing"

	"github.com/NikitaBerezhnyj/orbit/internal/store"
	"github.com/NikitaBerezhnyj/orbit/internal/store/storetest"
)

func TestFileDeclarationErrors(t *testing.T) {
	for name, f := range map[string]*Field{
		"unique":         File().Unique(),
		"default":        File().Default("x"),
		"negative size":  File().MaxSize(-1),
		"size on string": String().MaxSize(5),
		"types on int":   Int().Types("image/png"),
	} {
		if _, err := New("docs", Fields{"f": f}); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestFilePublicHidesKey(t *testing.T) {
	c, err := New("docs", Fields{"f": File()})
	if err != nil {
		t.Fatal(err)
	}
	m := FileMeta{Key: "docs/1/abc-a.png", Name: "a.png", Size: 3, Type: "image/png"}
	out := c.Public(store.Record{"id": "1", "f": m.Encode()})
	if want := "/api/files/docs/1/f"; out["f"].(map[string]any)["url"] != want || len(out["f"].(map[string]any)) != 4 {
		t.Fatalf("f = %v", out["f"])
	}
	if c.Public(store.Record{"id": "1", "f": nil})["f"] != nil {
		t.Fatal("null file must stay null")
	}
}

func TestFileColumnMigratesLikeText(t *testing.T) {
	storetest.Each(t, func(t *testing.T, s *store.Store) {
		ctx := context.Background()
		text, _ := New("docs", Fields{"f": String()})
		if _, err := Sync(ctx, s, []*Collection{text}); err != nil {
			t.Fatal(err)
		}
		file, _ := New("docs", Fields{"f": File()})
		held, err := Sync(ctx, s, []*Collection{file})
		if err != nil || len(held.Steps()) != 0 {
			t.Fatalf("string to file: %v %v", err, held)
		}
		again, err := Sync(ctx, s, []*Collection{file})
		if err != nil || len(again.Steps()) != 0 {
			t.Fatalf("second sync: %v %v", err, again)
		}
	})
}
