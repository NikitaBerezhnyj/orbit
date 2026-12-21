package orbit

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"
	"unicode"

	"github.com/NikitaBerezhnyj/orbit/internal/api"
	"github.com/NikitaBerezhnyj/orbit/internal/auth"
	"github.com/NikitaBerezhnyj/orbit/internal/schema"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

// Query selects records of a typed view. Field names are collection field names, not struct field names.
// A zero Limit means no limit.
type Query = store.Query

// ErrNotFound is returned when a record does not exist.
var ErrNotFound = errors.New("orbit: record not found")

// View is a typed view of a collection declared with the builder (docs/adr/0006).
// Its operations skip rules and hooks, like Ctx.DB, but validate input like the REST API.
type View[T any] struct {
	app    *App
	name   string
	fields []typedField
	err    error
	col    *schema.Collection
}

type typedField struct {
	index  int
	column string
}

// Typed returns a typed view of the collection name. Every exported field of T maps to the
// collection field named by its `orbit:"name"` tag, or else the snake_case of its name. A field
// the collection does not have, or of a wrong type, makes Start fail.
func Typed[T any](a *App, name string) *View[T] {
	v := &View[T]{app: a, name: name}
	t := reflect.TypeFor[T]()
	if t.Kind() != reflect.Struct {
		v.err = fmt.Errorf("orbit: Typed[%s] needs a struct", t)
	} else {
		for i := range t.NumField() {
			f := t.Field(i)
			if f.IsExported() {
				col := f.Tag.Get("orbit")
				if col == "" {
					col = snakeCase(f.Name)
				}
				v.fields = append(v.fields, typedField{i, col})
			}
		}
	}
	a.typed = append(a.typed, func(cols map[string]*schema.Collection) error {
		c := cols[name]
		if c == nil {
			return fmt.Errorf("orbit: Typed[%s] for unknown collection %q", t, name)
		}
		if v.err != nil {
			return v.err
		}
		var errs []error
		for _, f := range v.fields {
			if err := c.CheckGoType(f.column, t.Field(f.index).Type); err != nil {
				errs = append(errs, fmt.Errorf("orbit: Typed[%s]: %w", t, err))
			}
		}
		v.col = c
		return errors.Join(errs...)
	})
	return v
}

func snakeCase(s string) string {
	rs := []rune(s)
	var b strings.Builder
	for i, r := range rs {
		if unicode.IsUpper(r) && i > 0 && (unicode.IsLower(rs[i-1]) || unicode.IsDigit(rs[i-1]) ||
			unicode.IsUpper(rs[i-1]) && i+1 < len(rs) && unicode.IsLower(rs[i+1])) {
			b.WriteByte('_')
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

func ctxContext(c *Ctx) context.Context {
	if c.Request != nil {
		return c.Request.Context()
	}
	return context.Background()
}

// Get returns the record with the given id, or ErrNotFound.
func (v *View[T]) Get(c *Ctx, id string) (*T, error) {
	rec, err := v.find(c, id)
	if err != nil {
		return nil, err
	}
	return v.decode(rec), nil
}

// List returns the records matching q. Results are ordered by q.Sort, then by id.
func (v *View[T]) List(c *Ctx, q Query) ([]T, error) {
	if v.col == nil {
		return nil, errNotStarted
	}
	q.Sort = append(q.Sort[:len(q.Sort):len(q.Sort)], "id")
	rows, err := c.DB.Select(ctxContext(c), v.name, q)
	if err != nil {
		return nil, err
	}
	out := make([]T, len(rows))
	for i, row := range rows {
		out[i] = *v.decode(row)
	}
	return out, nil
}

// Create validates and inserts *r, then fills it with the stored record (id, timestamps, defaults).
func (v *View[T]) Create(c *Ctx, r *T) error {
	if v.col == nil {
		return errNotStarted
	}
	rec, err := v.col.ForCreate(v.encode(r, true))
	if err != nil {
		return err
	}
	if err := c.DB.Insert(ctxContext(c), v.name, rec); err != nil {
		return err
	}
	public := v.col.Public(rec)
	v.publish(c, "create", public)
	*r = *v.decode(public)
	return nil
}

// Update validates and writes every field of *r except the id and timestamps to the record id,
// then fills *r with the stored record. An empty password field is left unchanged.
func (v *View[T]) Update(c *Ctx, id string, r *T) error {
	if v.col == nil {
		return errNotStarted
	}
	rec, err := v.col.ForUpdate(v.encode(r, false))
	if err != nil {
		return err
	}
	n, err := c.DB.Update(ctxContext(c), v.name, store.Eq("id", id), rec)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	row, err := v.find(c, id)
	if err != nil {
		return err
	}
	v.publish(c, "update", row)
	*r = *v.decode(row)
	return nil
}

// Delete removes the record with the given id, or returns ErrNotFound.
func (v *View[T]) Delete(c *Ctx, id string) error {
	if v.col == nil {
		return errNotStarted
	}
	ctx := ctxContext(c)
	watchers := v.app.hub.Visible(ctx, api.StoreOf(c.DB), v.name, id)
	n, err := c.DB.Delete(ctx, v.name, store.Eq("id", id))
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	api.StoreOf(c.DB).AfterCommit(func() { v.app.hub.PublishDelete(watchers, v.name, id) })
	return nil
}

// publish sends a realtime event once the write is committed: at once, or when the transaction of
// a hook that called the view commits.
func (v *View[T]) publish(c *Ctx, action string, public store.Record) {
	ctx := ctxContext(c)
	api.StoreOf(c.DB).AfterCommit(func() { v.app.hub.Publish(ctx, action, v.name, public) })
}

var errNotStarted = errors.New("orbit: typed view used before App.Start")

func (v *View[T]) find(c *Ctx, id string) (store.Record, error) {
	if v.col == nil {
		return nil, errNotStarted
	}
	rows, err := c.DB.Select(ctxContext(c), v.name, store.Query{Filter: store.Eq("id", id), Limit: 1})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	return v.col.Public(rows[0]), nil
}

// encode returns the declared fields of *r as input for validation.
func (v *View[T]) encode(r *T, create bool) map[string]any {
	in := map[string]any{}
	rv := reflect.ValueOf(r).Elem()
	for _, f := range v.fields {
		if f.column == "id" || f.column == "created_at" || f.column == "updated_at" {
			continue
		}
		val := encodeValue(rv.Field(f.index))
		if s, ok := val.(string); ok && s == "" && (v.col.IsRelation(f.column) || !create && v.col.IsPassword(f.column)) {
			val = nil
			if !create {
				continue
			}
		}
		in[f.column] = val
	}
	return in
}

func encodeValue(fv reflect.Value) any {
	if fv.Kind() == reflect.Pointer {
		if fv.IsNil() {
			return nil
		}
		fv = fv.Elem()
	}
	switch fv.Kind() {
	case reflect.String:
		return fv.String()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return fv.Int()
	case reflect.Float32, reflect.Float64:
		return fv.Float()
	case reflect.Bool:
		return fv.Bool()
	}
	return fv.Interface().(time.Time).UTC().Format(time.RFC3339Nano)
}

func (v *View[T]) decode(rec store.Record) *T {
	out := new(T)
	rv := reflect.ValueOf(out).Elem()
	for _, f := range v.fields {
		fv := rv.Field(f.index)
		if fv.Kind() == reflect.Pointer {
			if rec[f.column] == nil {
				continue
			}
			fv.Set(reflect.New(fv.Type().Elem()))
			fv = fv.Elem()
		}
		switch fv.Kind() {
		case reflect.String:
			fv.SetString(rec.String(f.column))
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			fv.SetInt(rec.Int(f.column))
		case reflect.Float32, reflect.Float64:
			fv.SetFloat(rec.Float(f.column))
		case reflect.Bool:
			fv.SetBool(rec.Bool(f.column))
		default:
			fv.Set(reflect.ValueOf(rec.Time(f.column)))
		}
	}
	return out
}

func (v *View[T]) wrap(h func(*Ctx, *T) error, mutates bool) Hook {
	return func(c *Ctx, rec *Record) error {
		if v.fields == nil {
			return nil
		}
		r := v.decode(*rec)
		before := *r
		if err := h(c, r); err != nil || !mutates {
			return err
		}
		bv, rv := reflect.ValueOf(&before).Elem(), reflect.ValueOf(r).Elem()
		for _, f := range v.fields {
			if !reflect.DeepEqual(bv.Field(f.index).Interface(), rv.Field(f.index).Interface()) {
				rec.Set(f.column, encodeValue(rv.Field(f.index)))
			}
		}
		return nil
	}
}

// BeforeCreate runs h before a record is inserted; changes h makes to the struct are stored.
// An error aborts the create. The struct holds the storage-level record: id, timestamps and
// hashed passwords included.
func (v *View[T]) BeforeCreate(h func(*Ctx, *T) error) {
	v.app.hooks.Add(api.BeforeCreate, v.name, v.wrap(h, true))
}

// AfterCreate runs h after a record was created. Errors are logged.
func (v *View[T]) AfterCreate(h func(*Ctx, *T) error) {
	v.app.hooks.Add(api.AfterCreate, v.name, v.wrap(h, false))
}

// BeforeUpdate runs h with the record as it will be stored; changes h makes to the struct are stored.
// An error aborts the update.
func (v *View[T]) BeforeUpdate(h func(*Ctx, *T) error) {
	v.app.hooks.Add(api.BeforeUpdate, v.name, v.wrap(h, true))
}

// AfterUpdate runs h after a record was updated. Errors are logged.
func (v *View[T]) AfterUpdate(h func(*Ctx, *T) error) {
	v.app.hooks.Add(api.AfterUpdate, v.name, v.wrap(h, false))
}

// BeforeDelete runs h with the record about to be deleted. An error aborts the delete.
func (v *View[T]) BeforeDelete(h func(*Ctx, *T) error) {
	v.app.hooks.Add(api.BeforeDelete, v.name, v.wrap(h, false))
}

// AfterDelete runs h after a record was deleted. Errors are logged.
func (v *View[T]) AfterDelete(h func(*Ctx, *T) error) {
	v.app.hooks.Add(api.AfterDelete, v.name, v.wrap(h, false))
}

func (a *App) checkTyped() error {
	users, err := auth.Users(a.userFields)
	if err != nil {
		return err
	}
	cols := map[string]*schema.Collection{users.Name: users}
	for _, c := range a.collections {
		cols[c.Name] = c
	}
	var errs []error
	for _, check := range a.typed {
		errs = append(errs, check(cols))
	}
	return errors.Join(errs...)
}
