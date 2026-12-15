package schema

import (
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
)

// Field describes one column of a collection. Build it with String, Int, Float,
// Bool, Time or Password and refine it with Required, Unique and Default.
type Field struct {
	kind     kind
	required bool
	unique   bool
	def      any
}

func String() *Field   { return &Field{kind: kindString} }
func Int() *Field      { return &Field{kind: kindInt} }
func Float() *Field    { return &Field{kind: kindFloat} }
func Bool() *Field     { return &Field{kind: kindBool} }
func Time() *Field     { return &Field{kind: kindTime} }
func Password() *Field { return &Field{kind: kindPassword} }

func (f *Field) Required() *Field { f.required = true; return f }
func (f *Field) Unique() *Field   { f.unique = true; return f }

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

func (f *Field) typeName() string {
	return [...]string{"string", "int", "float", "bool", "time", "password"}[f.kind]
}

// coerce converts a decoded JSON (or Go) value to the field's stored type.
func (f *Field) coerce(v any) (any, error) {
	switch f.kind {
	case kindString, kindPassword:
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
