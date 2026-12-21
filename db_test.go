package orbit

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
)

func TestDBExposesOnlyProjectMethods(t *testing.T) {
	typ := reflect.TypeFor[DB]()
	var got []string
	for i := range typ.NumMethod() {
		got = append(got, typ.Method(i).Name)
	}
	want := []string{"Count", "Delete", "Exec", "Insert", "Raw", "Rows", "Select", "Tx", "Update"}
	if !slices.Equal(got, want) {
		t.Fatalf("DB methods = %v, want %v", got, want)
	}
}

func TestDBTxRollsBackAndNests(t *testing.T) {
	c := start(t, typedApp(t, "sqlite::memory:"))
	ctx := context.Background()
	boom := errors.New("boom")
	err := c.DB.Tx(ctx, func(tx DB) error {
		if err := tx.Insert(ctx, "categories", Record{"id": "a", "name": "a", "created_at": "t", "updated_at": "t"}); err != nil {
			return err
		}
		if err := tx.Tx(ctx, func(in DB) error { return in.Insert(ctx, "categories", Record{"id": "b", "name": "b", "created_at": "t", "updated_at": "t"}) }); err != nil {
			return err
		}
		return boom
	})
	if err != boom {
		t.Fatalf("err = %v", err)
	}
	if n, _ := c.DB.Count(ctx, "categories", nil); n != 0 {
		t.Fatalf("rows after rollback = %d", n)
	}
}
