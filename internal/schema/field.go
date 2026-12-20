package schema

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

type kind int

const (
	kindString kind = iota
	kindInt
	kindFloat
	kindBool
	kindTime
	kindPassword
	kindRelation
	kindFile
)

// OnDelete is what happens to a record when the record its relation points to
// is deleted.
type OnDelete int

const (
	Restrict OnDelete = iota
	Cascade
	SetNull
)

func (o OnDelete) sql() string { return [...]string{"RESTRICT", "CASCADE", "SET NULL"}[o] }

// Field describes one column of a collection. Build it with String, Int, Float,
// Bool, Time or Password and refine it with Required, Unique and Default.
type Field struct {
	kind     kind
	required bool
	unique   bool
	def      any
	target   string
	onDelete OnDelete
	maxSize  int64
	types    []string
}

func String() *Field   { return &Field{kind: kindString} }
func Int() *Field      { return &Field{kind: kindInt} }
func Float() *Field    { return &Field{kind: kindFloat} }
func Bool() *Field     { return &Field{kind: kindBool} }
func Time() *Field     { return &Field{kind: kindTime} }
func Password() *Field { return &Field{kind: kindPassword} }

// File is a field holding one uploaded file. Its column stores JSON metadata.
func File() *Field { return &Field{kind: kindFile} }

// Relation is a field holding the id of a record of the target collection,
// backed by a foreign key.
func Relation(target string) *Field { return &Field{kind: kindRelation, target: target} }

func (f *Field) Required() *Field { f.required = true; return f }
func (f *Field) Unique() *Field   { f.unique = true; return f }

// MaxSize limits a file field to n bytes.
func (f *Field) MaxSize(n int64) *Field { f.maxSize = n; return f }

// Types limits a file field to the given content types, such as "image/png". The type is detected from the bytes.
func (f *Field) Types(types ...string) *Field { f.types = types; return f }

// OnDelete sets what happens when the referenced record is deleted. Restrict is
// the default.
func (f *Field) OnDelete(o OnDelete) *Field { f.onDelete = o; return f }

func (f *Field) ref() *store.Ref {
	if f.kind != kindRelation {
		return nil
	}
	return &store.Ref{Table: f.target, OnDelete: f.onDelete.sql()}
}

// Default sets the value used on create when the input has none. A value of the
// wrong type is reported when the collection is declared.
func (f *Field) Default(v any) *Field { f.def = v; return f }

func (f *Field) columnType() store.ColumnType {
	switch f.kind {
	case kindInt:
		return store.Integer
	case kindBool:
		return store.Bool
	case kindFloat:
		return store.Real
	}
	return store.Text
}

// Kind names the field type: string, int, float, bool, time, password, relation or file.
func (f *Field) Kind() string { return f.typeName() }

// IsRequired reports whether the field was declared Required.
func (f *Field) IsRequired() bool { return f.required }

func (f *Field) typeName() string {
	return [...]string{"string", "int", "float", "bool", "time", "password", "relation", "file"}[f.kind]
}

// coerce converts a decoded JSON (or Go) value to the field's stored type.
func (f *Field) coerce(v any) (any, error) {
	switch f.kind {
	case kindString, kindPassword, kindRelation:
		if s, ok := v.(string); ok {
			return s, nil
		}
	case kindInt:
		switch n := v.(type) {
		case int:
			return int64(n), nil
		case int64:
			return n, nil
		case float64:
			if n == math.Trunc(n) && math.Abs(n) < 1<<53 {
				return int64(n), nil
			}
		}
	case kindFloat:
		switch n := v.(type) {
		case float64:
			return n, nil
		case int:
			return float64(n), nil
		case int64:
			return float64(n), nil
		}
	case kindBool:
		if b, ok := v.(bool); ok {
			return b, nil
		}
	case kindFile:
		if m, ok := v.(FileMeta); ok {
			return m.Encode(), nil
		}
		return nil, errors.New("must be uploaded as multipart/form-data")
	case kindTime:
		switch t := v.(type) {
		case time.Time:
			return formatTime(t), nil
		case string:
			if parsed, err := time.Parse(time.RFC3339Nano, t); err == nil {
				return formatTime(parsed), nil
			}
		}
	}
	return nil, fmt.Errorf("must be a valid %s", f.typeName())
}

func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
