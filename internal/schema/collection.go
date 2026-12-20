package schema

import (
	"crypto/rand"
	"encoding/base32"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

// Fields maps field names to their definitions.
type Fields map[string]*Field

var (
	namePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)
	reserved    = map[string]bool{"id": true, "created_at": true, "updated_at": true}
	idEncoding  = base32.StdEncoding.WithPadding(base32.NoPadding)
)

// Collection is a validated collection declaration. Orbit adds id, created_at
// and updated_at to the declared fields.
type Collection struct {
	Name   string
	Fields Fields
	names  []string
}

// ValidationError maps field names to what is wrong with their input.
type ValidationError map[string]string

func (e ValidationError) Error() string {
	keys := make([]string, 0, len(e))
	for k := range e {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + " " + e[k]
	}
	return strings.Join(parts, "; ")
}

// New validates a collection declaration.
func New(name string, fields Fields) (*Collection, error) {
	if !namePattern.MatchString(name) {
		return nil, fmt.Errorf("schema: invalid collection name %q: use lowercase letters, digits and underscores, starting with a letter", name)
	}
	c := &Collection{Name: name, Fields: fields}
	for n, f := range fields {
		switch {
		case f == nil:
			return nil, fmt.Errorf("schema: field %q of %q is nil", n, name)
		case !namePattern.MatchString(n):
			return nil, fmt.Errorf("schema: invalid field name %q in %q: use lowercase letters, digits and underscores, starting with a letter", n, name)
		case reserved[n]:
			return nil, fmt.Errorf("schema: field name %q in %q is reserved", n, name)
		}
		switch {
		case f.kind == kindRelation && f.target == "":
			return nil, fmt.Errorf("schema: relation %q of %q needs a target collection", n, name)
		case f.kind == kindRelation && f.required && f.onDelete == SetNull:
			return nil, fmt.Errorf("schema: required relation %q of %q cannot use SetNull", n, name)
		case f.kind == kindRelation && f.def != nil:
			return nil, fmt.Errorf("schema: relation %q of %q cannot have a default", n, name)
		case f.kind != kindRelation && f.onDelete != Restrict:
			return nil, fmt.Errorf("schema: only a relation can have OnDelete, not %q of %q", n, name)
		}
		switch {
		case f.kind != kindFile && (f.maxSize != 0 || f.types != nil):
			return nil, fmt.Errorf("schema: only a file can have MaxSize or Types, not %q of %q", n, name)
		case f.kind == kindFile && (f.unique || f.def != nil):
			return nil, fmt.Errorf("schema: file field %q of %q cannot be unique or have a default", n, name)
		case f.maxSize < 0:
			return nil, fmt.Errorf("schema: MaxSize of %q in %q cannot be negative", n, name)
		}
		for i, t := range f.types {
			f.types[i] = strings.ToLower(t)
		}
		if f.def != nil {
			if f.kind == kindPassword {
				return nil, fmt.Errorf("schema: password field %q of %q cannot have a default", n, name)
			}
			d, err := f.coerce(f.def)
			if err != nil {
				return nil, fmt.Errorf("schema: default of %q in %q %v", n, name, err)
			}
			f.def = d
		}
		c.names = append(c.names, n)
	}
	sort.Strings(c.names)
	return c, nil
}

// CreateSQL returns the CREATE TABLE statement for the collection.
func (c *Collection) CreateSQL(d store.Dialect) string { return c.createSQL(d, c.Name) }

func (c *Collection) createSQL(d store.Dialect, table string) string {
	cols := []string{`"id" TEXT PRIMARY KEY`}
	for _, n := range c.names {
		f := c.Fields[n]
		col := `"` + n + `" ` + d.TypeSQL(f.columnType())
		if f.required {
			col += " NOT NULL"
		}
		if f.unique {
			col += " UNIQUE"
		}
		if r := f.ref(); r != nil {
			col += fmt.Sprintf(" REFERENCES %s (\"id\") ON DELETE %s", quote(r.Table), r.OnDelete)
		}
		cols = append(cols, col)
	}
	cols = append(cols, `"created_at" TEXT NOT NULL`, `"updated_at" TEXT NOT NULL`)
	return fmt.Sprintf("CREATE TABLE %q (\n  %s\n)", table, strings.Join(cols, ",\n  "))
}

// ForCreate validates input for a new record: defaults are applied, required
// fields are checked, passwords are hashed, and id and timestamps are generated.
func (c *Collection) ForCreate(in map[string]any) (store.Record, error) {
	rec, err := c.build(in, true)
	if err != nil {
		return nil, err
	}
	id := make([]byte, 10)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	now := formatTime(time.Now())
	rec["id"] = strings.ToLower(idEncoding.EncodeToString(id))
	rec["created_at"] = now
	rec["updated_at"] = now
	return rec, nil
}

// ForUpdate validates a partial change: only the given fields are returned,
// plus a fresh updated_at.
func (c *Collection) ForUpdate(in map[string]any) (store.Record, error) {
	rec, err := c.build(in, false)
	if err != nil {
		return nil, err
	}
	rec["updated_at"] = formatTime(time.Now())
	return rec, nil
}

func (c *Collection) build(in map[string]any, create bool) (store.Record, error) {
	errs := ValidationError{}
	for k := range in {
		if c.Fields[k] == nil {
			errs[k] = "is not a known field"
		}
	}
	rec := store.Record{}
	for _, n := range c.names {
		f := c.Fields[n]
		v, given := in[n]
		if v == nil {
			given = false
		}
		if !given {
			switch {
			case create && f.def != nil:
				rec[n] = f.def
			case create && f.required:
				errs[n] = "is required"
			case create:
				rec[n] = nil
			case in[n] == nil && has(in, n):
				if f.required {
					errs[n] = "is required"
				} else {
					rec[n] = nil
				}
			}
			continue
		}
		cv, err := f.coerce(v)
		if err != nil {
			errs[n] = err.Error()
			continue
		}
		if s, ok := cv.(string); ok && s == "" && f.required {
			errs[n] = "is required"
			continue
		}
		if f.kind == kindPassword {
			if cv, err = HashPassword(cv.(string)); err != nil {
				return nil, err
			}
		}
		rec[n] = cv
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return rec, nil
}

func has(m map[string]any, k string) bool { _, ok := m[k]; return ok }

// Public returns a copy of rec without password fields, for API output. Bool
// columns come back from the database as integers and are turned into booleans.
func (c *Collection) Public(rec store.Record) store.Record {
	out := make(store.Record, len(rec))
	for k, v := range rec {
		f := c.Fields[k]
		switch {
		case f == nil:
			out[k] = v
		case f.kind == kindPassword:
		case f.kind == kindFile:
			if m, ok := ParseFile(v); ok {
				out[k] = map[string]any{"name": m.Name, "size": m.Size, "type": m.Type, "url": "/api/files/" + c.Name + "/" + rec.String("id") + "/" + k}
			} else {
				out[k] = nil
			}
		case f.kind == kindBool:
			if n, ok := v.(int64); ok {
				v = n != 0
			}
			out[k] = v
		default:
			out[k] = v
		}
	}
	return out
}

// RelationTarget returns the collection that the relation field name points to.
func (c *Collection) RelationTarget(name string) (string, bool) {
	f := c.Fields[name]
	if f == nil || f.kind != kindRelation {
		return "", false
	}
	return f.target, true
}

// Sortable reports whether name may be used to sort or filter: any column except passwords.
func (c *Collection) Sortable(name string) bool {
	if reserved[name] {
		return true
	}
	f := c.Fields[name]
	return f != nil && f.kind != kindPassword && f.kind != kindFile
}

// ParseQuery converts a query string value to the stored type of the field name.
func (c *Collection) ParseQuery(name, s string) (any, error) {
	if !c.Sortable(name) {
		return nil, fmt.Errorf("%s is not a field that can be filtered", name)
	}
	f := c.Fields[name]
	if f == nil {
		return s, nil
	}
	var v any
	var err error
	switch f.kind {
	case kindInt:
		v, err = strconv.ParseInt(s, 10, 64)
	case kindFloat:
		v, err = strconv.ParseFloat(s, 64)
	case kindBool:
		v, err = strconv.ParseBool(s)
	case kindTime:
		v, err = f.coerce(s)
	default:
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s must be a valid %s", name, f.typeName())
	}
	return v, nil
}

// ParseForm converts a multipart form value to the type of the field name. Unknown names are left for the
// validation of the record to report.
func (c *Collection) ParseForm(name, s string) (any, error) {
	if f := c.Fields[name]; f == nil || f.kind == kindPassword || f.kind == kindFile {
		return s, nil
	}
	return c.ParseQuery(name, s)
}

// Order returns cols so that every collection comes after the collections its
// relations point to. A relation to itself is fine; any other cycle is an
// error. Targets that are not in cols are ignored.
func Order(cols []*Collection) ([]*Collection, error) {
	byName := make(map[string]*Collection, len(cols))
	for _, c := range cols {
		byName[c.Name] = c
	}
	var out []*Collection
	state := map[string]int{}
	var path []string
	var visit func(c *Collection) error
	visit = func(c *Collection) error {
		switch state[c.Name] {
		case 1:
			return fmt.Errorf("schema: relations form a cycle: %s -> %s", strings.Join(path, " -> "), c.Name)
		case 2:
			return nil
		}
		state[c.Name] = 1
		path = append(path, c.Name)
		for _, n := range c.names {
			t := byName[c.Fields[n].target]
			if c.Fields[n].kind == kindRelation && t != nil && t != c {
				if err := visit(t); err != nil {
					return err
				}
			}
		}
		path = path[:len(path)-1]
		state[c.Name] = 2
		out = append(out, c)
		return nil
	}
	for _, c := range cols {
		if err := visit(c); err != nil {
			return nil, err
		}
	}
	return out, nil
}

var timeType = reflect.TypeFor[time.Time]()

// CheckGoType reports whether a Go value of type t can hold the field name,
// which may also be id, created_at or updated_at. A pointer holds a null.
func (c *Collection) CheckGoType(name string, t reflect.Type) error {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	var ok bool
	var want string
	switch f := c.Fields[name]; {
	case name == "id":
		ok, want = t.Kind() == reflect.String, "string"
	case reserved[name]:
		ok, want = t == timeType, "time.Time"
	case f == nil:
		return fmt.Errorf("collection %q has no field %q", c.Name, name)
	default:
		switch f.kind {
		case kindString, kindPassword, kindRelation, kindFile:
			ok, want = t.Kind() == reflect.String, "string"
		case kindInt:
			ok, want = t.Kind() >= reflect.Int && t.Kind() <= reflect.Int64, "signed integer"
		case kindFloat:
			ok, want = t.Kind() == reflect.Float32 || t.Kind() == reflect.Float64, "float"
		case kindBool:
			ok, want = t.Kind() == reflect.Bool, "bool"
		case kindTime:
			ok, want = t == timeType, "time.Time"
		}
	}
	if !ok {
		return fmt.Errorf("field %q of collection %q needs a %s, not %s", name, c.Name, want, t)
	}
	return nil
}

// IsPassword reports whether name is a password field.
func (c *Collection) IsPassword(name string) bool {
	f := c.Fields[name]
	return f != nil && f.kind == kindPassword
}

// IsRelation reports whether name is a relation field.
func (c *Collection) IsRelation(name string) bool {
	_, ok := c.RelationTarget(name)
	return ok
}
