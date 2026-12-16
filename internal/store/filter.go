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
	sql(sc *scope) (string, []any, error)
}

// PathResolver tells the store about the schema so filters can follow relations.
// It reports whether field of table may be filtered on and, for a relation, the table it points to.
type PathResolver func(table, field string) (target string, ok bool)

const maxPathSegments = 3

// scope is the table a filter is compiled for.
type scope struct {
	table string
	paths PathResolver
}

// column compiles a condition on field, which is a column or a dotted path of at most two relations
// followed by a column; build receives the (qualified) column expression.
func (sc *scope) column(field string, build func(col string) (string, []any)) (string, []any, error) {
	if !strings.Contains(field, ".") {
		col, err := ident(field)
		if err != nil {
			return "", nil, err
		}
		cond, args := build(col)
		return cond, args, nil
	}
	segs := strings.Split(field, ".")
	if len(segs) > maxPathSegments {
		return "", nil, fmt.Errorf("store: path %q has more than two relations", field)
	}
	if sc.paths == nil {
		return "", nil, fmt.Errorf("store: filter path %q is not supported here", field)
	}
	outer, err := ident(sc.table)
	if err != nil {
		return "", nil, err
	}
	return sc.walk(field, segs, sc.table, outer, 1, build)
}

func (sc *scope) walk(path string, segs []string, table, outer string, depth int, build func(string) (string, []any)) (string, []any, error) {
	seg := segs[0]
	col, err := ident(seg)
	if err != nil {
		return "", nil, err
	}
	target, ok := sc.paths(table, seg)
	if !ok {
		return "", nil, fmt.Errorf("store: invalid filter path %q", path)
	}
	if len(segs) == 1 {
		return "", nil, fmt.Errorf("store: filter path %q must end in a field", path)
	}
	if target == "" {
		return "", nil, fmt.Errorf("store: %q in %q is not a relation", seg, path)
	}
	tbl, err := ident(target)
	if err != nil {
		return "", nil, err
	}
	alias := fmt.Sprintf(`"t%d"`, depth)
	var inner string
	var args []any
	if len(segs) == 2 {
		last := segs[1]
		if _, ok := sc.paths(target, last); !ok {
			return "", nil, fmt.Errorf("store: invalid filter path %q", path)
		}
		lc, err := ident(last)
		if err != nil {
			return "", nil, err
		}
		inner, args = build(alias + "." + lc)
	} else {
		inner, args, err = sc.walk(path, segs[1:], target, alias, depth+1, build)
		if err != nil {
			return "", nil, err
		}
	}
	return "EXISTS (SELECT 1 FROM " + tbl + " " + alias + " WHERE " + alias + `."id" = ` + outer + "." + col + " AND " + inner + ")", args, nil
}

type matchFilter bool

func (m matchFilter) sql(sc *scope) (string, []any, error) {
	if m {
		return "1=1", nil, nil
	}
	return "0=1", nil, nil
}

type cmpFilter struct {
	field, op string
	value     any
}

func (c cmpFilter) sql(sc *scope) (string, []any, error) {
	return sc.column(c.field, func(col string) (string, []any) {
		if c.value == nil {
			switch c.op {
			case "=":
				return col + " IS NULL", nil
			case "<>":
				return col + " IS NOT NULL", nil
			}
		}
		return col + " " + c.op + " ?", []any{c.value}
	})
}

type inFilter struct {
	field  string
	values []any
}

func (f inFilter) sql(sc *scope) (string, []any, error) {
	if len(f.values) == 0 {
		return "0=1", nil, nil
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(f.values)), ",")
	return sc.column(f.field, func(col string) (string, []any) {
		return col + " IN (" + marks + ")", f.values
	})
}

type groupFilter struct {
	join    string
	empty   bool
	filters []Filter
}

func (g groupFilter) sql(sc *scope) (string, []any, error) {
	if len(g.filters) == 0 {
		return matchFilter(g.empty).sql(sc)
	}
	parts := make([]string, len(g.filters))
	var args []any
	for i, f := range g.filters {
		if f == nil {
			f = All()
		}
		s, a, err := f.sql(sc)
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

func (s *Store) where(table string, f Filter) (string, []any, error) {
	if f == nil {
		f = All()
	}
	cond, args, err := f.sql(&scope{table: table, paths: s.paths})
	if err != nil {
		return "", nil, err
	}
	return " WHERE " + cond, args, nil
}
