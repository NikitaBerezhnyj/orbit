package store

import (
	"fmt"
	"regexp"
	"strings"
)

var identPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)

// ident validates name and returns it quoted; names are never taken from anywhere unchecked.
func ident(name string) (string, error) {
	if !identPattern.MatchString(name) {
		return "", fmt.Errorf("store: invalid identifier %q", name)
	}
	return `"` + name + `"`, nil
}

// Filter is a condition tree compiled to parameterised SQL.
type Filter interface {
	sql() (string, []any, error)
}

type matchFilter bool

func (m matchFilter) sql() (string, []any, error) {
	if m {
		return "1=1", nil, nil
	}
	return "0=1", nil, nil
}

type cmpFilter struct {
	field, op string
	value     any
}

func (c cmpFilter) sql() (string, []any, error) {
	col, err := ident(c.field)
	if err != nil {
		return "", nil, err
	}
	if c.value == nil {
		switch c.op {
		case "=":
			return col + " IS NULL", nil, nil
		case "<>":
			return col + " IS NOT NULL", nil, nil
		}
	}
	return col + " " + c.op + " ?", []any{c.value}, nil
}

type inFilter struct {
	field  string
	values []any
}

func (f inFilter) sql() (string, []any, error) {
	col, err := ident(f.field)
	if err != nil {
		return "", nil, err
	}
	if len(f.values) == 0 {
		return "0=1", nil, nil
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(f.values)), ",")
	return col + " IN (" + marks + ")", f.values, nil
}

type groupFilter struct {
	join    string
	empty   bool
	filters []Filter
}

func (g groupFilter) sql() (string, []any, error) {
	if len(g.filters) == 0 {
		return matchFilter(g.empty).sql()
	}
	parts := make([]string, len(g.filters))
	var args []any
	for i, f := range g.filters {
		if f == nil {
			f = All()
		}
		s, a, err := f.sql()
		if err != nil {
			return "", nil, err
		}
		parts[i] = s
		args = append(args, a...)
	}
	return "(" + strings.Join(parts, " "+g.join+" ") + ")", args, nil
}

func All() Filter  { return matchFilter(true) }
func None() Filter { return matchFilter(false) }

func Eq(field string, value any) Filter  { return cmpFilter{field, "=", value} }
func Ne(field string, value any) Filter  { return cmpFilter{field, "<>", value} }
func Gt(field string, value any) Filter  { return cmpFilter{field, ">", value} }
func Gte(field string, value any) Filter { return cmpFilter{field, ">=", value} }
func Lt(field string, value any) Filter  { return cmpFilter{field, "<", value} }
func Lte(field string, value any) Filter { return cmpFilter{field, "<=", value} }

func In(field string, values ...any) Filter { return inFilter{field, values} }

// And of no filters matches everything; Or of no filters matches nothing.
func And(filters ...Filter) Filter { return groupFilter{"AND", true, filters} }
func Or(filters ...Filter) Filter  { return groupFilter{"OR", false, filters} }

func where(f Filter) (string, []any, error) {
	if f == nil {
		f = All()
	}
	s, args, err := f.sql()
	if err != nil {
		return "", nil, err
	}
	return " WHERE " + s, args, nil
}
