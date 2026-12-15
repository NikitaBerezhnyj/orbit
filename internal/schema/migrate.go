package schema

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

// Step is one human-readable change a migration makes.
type Step struct {
	Collection  string
	Description string
	Destructive bool
}

// ErrCancelled is returned by Migrate when the user declines destructive steps.
var ErrCancelled = errors.New("migration cancelled")

// change is everything needed for one collection. It is applied atomically, so
// one destructive step holds back the whole collection.
type change struct {
	steps       []Step
	stmts       []store.Stmt
	destructive bool
}

// Pending is the set of changes not yet applied.
type Pending struct{ changes []change }

// Steps lists the pending steps.
func (p Pending) Steps() []Step {
	var out []Step
	for _, ch := range p.changes {
		out = append(out, ch.steps...)
	}
	return out
}

// Apply runs all pending changes, each collection in its own transaction.
func (p Pending) Apply(ctx context.Context, s *store.Store) error {
	for _, ch := range p.changes {
		err := s.SchemaTx(ctx, func(tx *store.Tx) error {
			d := s.Dialect()
			err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS _orbit_migrations (
  id `+d.TypeSQL(store.AutoKey)+`,
  applied_at TEXT NOT NULL,
  collection TEXT NOT NULL,
  description TEXT NOT NULL,
  destructive `+d.TypeSQL(store.Bool)+` NOT NULL
)`)
			for _, st := range ch.stmts {
				if err != nil {
					break
				}
				err = tx.Exec(ctx, st.SQL, st.Args...)
			}
			for _, step := range ch.steps {
				if err != nil {
					break
				}
				err = tx.Exec(ctx, `INSERT INTO _orbit_migrations (applied_at, collection, description, destructive) VALUES (?, ?, ?, ?)`,
					formatTime(time.Now()), step.Collection, step.Description, step.Destructive)
			}
			return err
		})
		if err != nil {
			return fmt.Errorf("schema: migrating %q: %w", ch.steps[0].Collection, err)
		}
	}
	return nil
}

// Sync applies every safe change and returns the destructive ones, which are
// left untouched.
func Sync(ctx context.Context, s *store.Store, cols []*Collection) (Pending, error) {
	all, err := diff(ctx, s, cols)
	if err != nil {
		return Pending{}, err
	}
	var safe, held Pending
	for _, ch := range all.changes {
		if ch.destructive {
			held.changes = append(held.changes, ch)
		} else {
			safe.changes = append(safe.changes, ch)
		}
	}
	return held, safe.Apply(ctx, s)
}

// Options controls how Migrate treats destructive steps.
type Options struct {
	AllowDestructive bool
	// Confirm asks the user about destructive steps. Nil means there is no
	// terminal to ask on.
	Confirm func([]Step) (bool, error)
}

// Migrate applies safe changes, then destructive ones if allowed or confirmed.
func Migrate(ctx context.Context, s *store.Store, cols []*Collection, o Options) error {
	held, err := Sync(ctx, s, cols)
	if err != nil {
		return err
	}
	return Resolve(ctx, s, held, o)
}

// Resolve applies held destructive changes if allowed or confirmed.
func Resolve(ctx context.Context, s *store.Store, held Pending, o Options) error {
	steps := held.Steps()
	if len(steps) == 0 {
		return nil
	}
	if !o.AllowDestructive {
		if o.Confirm == nil {
			return fmt.Errorf("destructive migrations are pending and there is no terminal to confirm them; rerun with --allow-destructive to apply them:\n%s", FormatSteps(steps))
		}
		ok, err := o.Confirm(steps)
		if err != nil {
			return err
		}
		if !ok {
			return ErrCancelled
		}
	}
	return held.Apply(ctx, s)
}

// RawChange builds a pending change from SQL queries run in one transaction.
// Every query receives the same args.
func RawChange(step Step, queries []string, args ...any) Pending {
	ch := change{steps: []Step{step}, destructive: step.Destructive}
	for _, q := range queries {
		ch.stmts = append(ch.stmts, store.Stmt{SQL: q, Args: args})
	}
	return Pending{changes: []change{ch}}
}

// Merge returns the changes of both p and o.
func (p Pending) Merge(o Pending) Pending {
	return Pending{changes: append(append([]change(nil), p.changes...), o.changes...)}
}

// FormatSteps renders steps one per line.
func FormatSteps(steps []Step) string {
	lines := make([]string, len(steps))
	for i, st := range steps {
		lines[i] = "  - " + st.Description
	}
	return strings.Join(lines, "\n")
}

func quote(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

func diff(ctx context.Context, s *store.Store, cols []*Collection) (Pending, error) {
	tables, err := s.Dialect().Tables(ctx, s)
	if err != nil {
		return Pending{}, err
	}
	existing := map[string]bool{}
	all := map[string]bool{}
	for _, n := range tables {
		all[n] = true
		if !strings.HasPrefix(n, "_") {
			existing[n] = true
		}
	}
	declared := map[string]bool{}
	for _, c := range cols {
		declared[c.Name] = true
	}
	for _, c := range cols {
		for _, n := range c.names {
			if f := c.Fields[n]; f.kind == kindRelation && !declared[f.target] && !all[f.target] {
				return Pending{}, fmt.Errorf("schema: relation %s.%s points to unknown collection %q", c.Name, n, f.target)
			}
		}
	}
	if cols, err = Order(cols); err != nil {
		return Pending{}, err
	}
	var p Pending
	for _, c := range cols {
		if !existing[c.Name] {
			p.changes = append(p.changes, change{
				steps: []Step{{Collection: c.Name, Description: fmt.Sprintf("create collection %q", c.Name)}},
				stmts: []store.Stmt{{SQL: c.CreateSQL(s.Dialect())}},
			})
			continue
		}
		ch, err := diffCollection(ctx, s, c, all)
		if err != nil {
			return Pending{}, err
		}
		if len(ch.steps) > 0 {
			p.changes = append(p.changes, ch)
		}
	}
	for _, c := range cols {
		delete(existing, c.Name)
	}
	for name := range existing {
		p.changes = append(p.changes, change{
			steps:       []Step{{Collection: name, Description: fmt.Sprintf("drop collection %q and all its data", name), Destructive: true}},
			stmts:       []store.Stmt{{SQL: "DROP TABLE " + quote(name)}},
			destructive: true,
		})
	}
	return p, nil
}

func diffCollection(ctx context.Context, s *store.Store, c *Collection, tables map[string]bool) (change, error) {
	have, err := s.Dialect().Columns(ctx, s, c.Name)
	if err != nil {
		return change{}, err
	}
	rows, err := s.Count(ctx, c.Name, nil)
	if err != nil {
		return change{}, err
	}
	var (
		ch      change
		rebuild bool
		added   []string
		selects []string
		args    []any
		dedupe  []string
		ops     []store.AlterOp
		pre     []store.Stmt
	)
	step := func(destructive bool, format string, a ...any) {
		ch.steps = append(ch.steps, Step{Collection: c.Name, Description: fmt.Sprintf(format, a...), Destructive: destructive})
		ch.destructive = ch.destructive || destructive
	}
	count := func(q string) (int64, error) {
		r, err := s.Rows(ctx, q)
		if err != nil || len(r) == 0 {
			return 0, err
		}
		for _, v := range r[0] {
			if n, ok := v.(int64); ok {
				return n, nil
			}
		}
		return 0, nil
	}
	for _, n := range c.names {
		f := c.Fields[n]
		qn := quote(n)
		h, ok := have[n]
		if !ok {
			relation := f.kind == kindRelation
			if f.required && f.def == nil && rows > 0 && !relation {
				return change{}, fmt.Errorf("schema: cannot add required field %q to %q: the table has rows and the field has no default", n, c.Name)
			}
			if f.required && relation && rows > 0 {
				step(true, "add required relation %s.%s: the %d existing rows have no target and would be deleted", c.Name, n, rows)
				pre = append(pre, store.Stmt{SQL: "DELETE FROM " + quote(c.Name)})
			} else {
				step(false, "add field %s.%s", c.Name, n)
			}
			ops = append(ops, store.AlterOp{Kind: store.AddColumn, Column: n, Type: f.columnType(), Default: f.def, Required: f.required, Unique: f.unique, Ref: f.ref()})
			if f.required || f.unique || relation {
				rebuild = true
			} else {
				added = append(added, n)
			}
			if f.def != nil {
				selects, args = append(selects, "?"), append(args, f.def)
			} else {
				selects = append(selects, "NULL")
			}
			continue
		}
		expr := qn
		if want := f.columnType(); s.Dialect().TypeSQL(h.Type) != s.Dialect().TypeSQL(want) {
			expr = fmt.Sprintf("CAST(%s AS %s)", qn, s.Dialect().TypeSQL(want))
			compatible := (h.Type == store.Integer && want == store.Real) || want == store.Text
			step(!compatible, "change type of %s.%s from %s to %s", c.Name, n, h.Type, want)
			rebuild = true
			ops = append(ops, store.AlterOp{Kind: store.SetType, Column: n, Type: want, From: h.Type})
		}
		if f.required && !h.NotNull {
			nulls, err := count(fmt.Sprintf("SELECT COUNT(*) FROM %s WHERE %s IS NULL", quote(c.Name), qn))
			if err != nil {
				return change{}, err
			}
			if nulls > 0 && f.def == nil {
				return change{}, fmt.Errorf("schema: cannot make %s.%s required: %d rows have no value and the field has no default", c.Name, n, nulls)
			}
			if f.def != nil {
				expr = fmt.Sprintf("COALESCE(%s, ?)", expr)
				args = append(args, f.def)
			}
			step(false, "make %s.%s required", c.Name, n)
			ops = append(ops, store.AlterOp{Kind: store.SetRequired, Column: n, Default: f.def})
			rebuild = true
		}
		if !f.required && h.NotNull {
			step(false, "make %s.%s optional", c.Name, n)
			ops = append(ops, store.AlterOp{Kind: store.SetOptional, Column: n})
			rebuild = true
		}
		if f.unique && !h.Unique {
			dupes, err := count(fmt.Sprintf("SELECT COUNT(%s) - COUNT(DISTINCT %s) FROM %s", qn, qn, quote(c.Name)))
			if err != nil {
				return change{}, err
			}
			if dupes > 0 {
				step(true, "add unique to %s.%s: %d rows with duplicate values would be deleted", c.Name, n, dupes)
				dedupe = append(dedupe, qn)
			} else {
				step(false, "add unique to %s.%s", c.Name, n)
			}
			rebuild = true
			ops = append(ops, store.AlterOp{Kind: store.AddUnique, Column: n, Dedupe: dupes > 0})
		}
		if !f.unique && h.Unique {
			step(false, "remove unique from %s.%s", c.Name, n)
			ops = append(ops, store.AlterOp{Kind: store.DropUnique, Column: n})
			rebuild = true
		}
		if want := f.ref(); !sameRef(want, h.Ref) {
			switch {
			case want == nil:
				step(false, "remove relation from %s.%s", c.Name, n)
			default:
				orphans, err := orphanCount(c.Name, n, want.Table, tables, count)
				if err != nil {
					return change{}, err
				}
				if orphans > 0 {
					step(true, "change relation of %s.%s to %s: %d rows without a matching target would be deleted", c.Name, n, want.Table, orphans)
					pre = append(pre, orphanDelete(c.Name, n, want.Table, tables))
				} else {
					step(false, "change relation of %s.%s to %s", c.Name, n, want.Table)
				}
			}
			if h.Ref != nil {
				ops = append(ops, store.AlterOp{Kind: store.DropRef, Column: n})
			}
			if want != nil {
				ops = append(ops, store.AlterOp{Kind: store.AddRef, Column: n, Ref: want})
			}
			rebuild = true
		}
		selects = append(selects, expr)
	}
	for n := range have {
		if c.Fields[n] == nil && !reserved[n] {
			step(true, "drop field %s.%s and its data", c.Name, n)
			ops = append(ops, store.AlterOp{Kind: store.DropColumn, Column: n})
			rebuild = true
		}
	}
	inPlace, native := s.Dialect().Alter(c.Name, ops)
	switch {
	case len(ch.steps) == 0:
	case native:
		ch.stmts = inPlace
	case !rebuild:
		for _, n := range added {
			ch.stmts = append(ch.stmts, s.Dialect().AddColumn(c.Name, n, c.Fields[n].columnType()))
		}
	default:
		names := []string{`"id"`}
		for _, n := range c.names {
			names = append(names, quote(n))
		}
		names = append(names, `"created_at"`, `"updated_at"`)
		sel := append(append([]string{`"id"`}, selects...), `"created_at"`, `"updated_at"`)
		ch.stmts = s.Dialect().RebuildTable(store.Rebuild{
			Table:   c.Name,
			Create:  func(table string) string { return c.createSQL(s.Dialect(), table) },
			Columns: names,
			Select:  sel,
			Args:    args,
			Dedupe:  dedupe,
		})
	}
	ch.stmts = append(pre, ch.stmts...)
	return ch, nil
}

func sameRef(a, b *store.Ref) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// orphanDelete deletes the rows whose value points at no record of target. A
// target that does not exist yet is empty, so every value is an orphan.
func orphanDelete(table, column, target string, tables map[string]bool) store.Stmt {
	q := fmt.Sprintf("DELETE FROM %s WHERE %s IS NOT NULL", quote(table), quote(column))
	if tables[target] {
		q += fmt.Sprintf(" AND %s NOT IN (SELECT \"id\" FROM %s)", quote(column), quote(target))
	}
	return store.Stmt{SQL: q}
}

func orphanCount(table, column, target string, tables map[string]bool, count func(string) (int64, error)) (int64, error) {
	q := orphanDelete(table, column, target, tables).SQL
	return count("SELECT COUNT(*)" + strings.TrimPrefix(q, "DELETE"))
}
