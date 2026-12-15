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

type stmt struct {
	sql  string
	args []any
}

// change is everything needed for one collection. It is applied atomically, so
// one destructive step holds back the whole collection.
type change struct {
	steps       []Step
	stmts       []stmt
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
		err := s.Tx(ctx, func(tx *store.Tx) error {
			err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS _orbit_migrations (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  applied_at TEXT NOT NULL,
  collection TEXT NOT NULL,
  description TEXT NOT NULL,
  destructive INTEGER NOT NULL
)`)
			for _, st := range ch.stmts {
				if err != nil {
					break
				}
				err = tx.Exec(ctx, st.sql, st.args...)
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
		ch.stmts = append(ch.stmts, stmt{sql: q, args: args})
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

type column struct {
	typ     string
	notNull bool
	unique  bool
}

func quote(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

func inspect(ctx context.Context, s *store.Store, table string) (map[string]column, error) {
	info, err := s.Rows(ctx, "PRAGMA table_info("+quote(table)+")")
	if err != nil {
		return nil, err
	}
	cols := make(map[string]column, len(info))
	for _, r := range info {
		cols[r.String("name")] = column{typ: strings.ToUpper(r.String("type")), notNull: r.Int("notnull") != 0}
	}
	idx, err := s.Rows(ctx, "PRAGMA index_list("+quote(table)+")")
	if err != nil {
		return nil, err
	}
	for _, i := range idx {
		if i.Int("unique") == 0 {
			continue
		}
		members, err := s.Rows(ctx, "PRAGMA index_info("+quote(i.String("name"))+")")
		if err != nil {
			return nil, err
		}
		if len(members) == 1 {
			c := cols[members[0].String("name")]
			c.unique = true
			cols[members[0].String("name")] = c
		}
	}
	return cols, nil
}

func diff(ctx context.Context, s *store.Store, cols []*Collection) (Pending, error) {
	tables, err := s.Rows(ctx, "SELECT name FROM sqlite_master WHERE type = 'table'")
	if err != nil {
		return Pending{}, err
	}
	existing := map[string]bool{}
	for _, t := range tables {
		if n := t.String("name"); !strings.HasPrefix(n, "_") && !strings.HasPrefix(n, "sqlite_") {
			existing[n] = true
		}
	}
	var p Pending
	for _, c := range cols {
		if !existing[c.Name] {
			p.changes = append(p.changes, change{
				steps: []Step{{Collection: c.Name, Description: fmt.Sprintf("create collection %q", c.Name)}},
				stmts: []stmt{{sql: c.CreateSQL()}},
			})
			continue
		}
		ch, err := diffCollection(ctx, s, c)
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
			stmts:       []stmt{{sql: "DROP TABLE " + quote(name)}},
			destructive: true,
		})
	}
	return p, nil
}

func diffCollection(ctx context.Context, s *store.Store, c *Collection) (change, error) {
	have, err := inspect(ctx, s, c.Name)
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
			if f.required && f.def == nil && rows > 0 {
				return change{}, fmt.Errorf("schema: cannot add required field %q to %q: the table has rows and the field has no default", n, c.Name)
			}
			step(false, "add field %s.%s", c.Name, n)
			if f.required || f.unique {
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
		if want := f.sqlType(); h.typ != want {
			expr = fmt.Sprintf("CAST(%s AS %s)", qn, want)
			compatible := (h.typ == "INTEGER" && want == "REAL") || want == "TEXT"
			step(!compatible, "change type of %s.%s from %s to %s", c.Name, n, h.typ, want)
			rebuild = true
		}
		if f.required && !h.notNull {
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
			rebuild = true
		}
		if !f.required && h.notNull {
			step(false, "make %s.%s optional", c.Name, n)
			rebuild = true
		}
		if f.unique && !h.unique {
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
		}
		if !f.unique && h.unique {
			step(false, "remove unique from %s.%s", c.Name, n)
			rebuild = true
		}
		selects = append(selects, expr)
	}
	for n := range have {
		if c.Fields[n] == nil && !reserved[n] {
			step(true, "drop field %s.%s and its data", c.Name, n)
			rebuild = true
		}
	}
	switch {
	case len(ch.steps) == 0:
	case !rebuild:
		for _, n := range added {
			ch.stmts = append(ch.stmts, stmt{sql: fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", quote(c.Name), quote(n), c.Fields[n].sqlType())})
		}
	default:
		tmp := c.Name + "__new"
		names := []string{`"id"`}
		for _, n := range c.names {
			names = append(names, quote(n))
		}
		names = append(names, `"created_at"`, `"updated_at"`)
		sel := append(append([]string{`"id"`}, selects...), `"created_at"`, `"updated_at"`)
		insert := fmt.Sprintf("INSERT INTO %s (%s) SELECT %s FROM %s", quote(tmp), strings.Join(names, ", "), strings.Join(sel, ", "), quote(c.Name))
		if len(dedupe) > 0 {
			conds := make([]string, len(dedupe))
			for i, col := range dedupe {
				conds[i] = fmt.Sprintf("(%[1]s IS NULL OR rowid IN (SELECT MIN(rowid) FROM %[2]s WHERE %[1]s IS NOT NULL GROUP BY %[1]s))", col, quote(c.Name))
			}
			insert += " WHERE " + strings.Join(conds, " AND ")
		}
		ch.stmts = []stmt{
			{sql: "DROP TABLE IF EXISTS " + quote(tmp)},
			{sql: c.createSQL(tmp)},
			{sql: insert, args: args},
			{sql: "DROP TABLE " + quote(c.Name)},
			{sql: fmt.Sprintf("ALTER TABLE %s RENAME TO %s", quote(tmp), quote(c.Name))},
		}
	}
	return ch, nil
}
