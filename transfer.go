package orbit

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/NikitaBerezhnyj/orbit/internal/auth"
	"github.com/NikitaBerezhnyj/orbit/internal/schema"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

// transfer copies the rows of users and the declared collections from the
// configured database to an empty one, in a single transaction on the target.
func (a *App) transfer(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("transfer", flag.ContinueOnError)
	to := fs.String("to", "", "DB_URL of the target database")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *to == "" {
		return errors.New("orbit: usage: transfer --to <DB_URL>")
	}
	if sameDatabase(a.cfg.DBURL, *to) {
		return errors.New("orbit: the target is the same database as the source")
	}
	if err := a.installPlugins(); err != nil {
		return err
	}
	users, err := auth.Users(a.userFields)
	if err != nil {
		return err
	}
	cols, err := schema.Order(append([]*schema.Collection{users}, a.collections...))
	if err != nil {
		return err
	}
	if err := a.openStore(); err != nil {
		return err
	}
	defer a.store.Close()
	target, err := store.Open(*to)
	if err != nil {
		return err
	}
	defer target.Close()

	if err := requireEmpty(ctx, target, cols); err != nil {
		return err
	}
	held, err := a.syncTo(ctx, target)
	if err != nil {
		return err
	}
	if steps := held.Steps(); len(steps) > 0 {
		return fmt.Errorf("orbit: the target needs destructive changes:\n%s", schema.FormatSteps(steps))
	}
	counts := make([]int, len(cols))
	err = target.Tx(ctx, func(tx *store.Tx) error {
		for i, c := range cols {
			n, err := copyCollection(ctx, a.store, tx.Store, target.Dialect(), c)
			if err != nil {
				return fmt.Errorf("orbit: copying %s: %w", c.Name, err)
			}
			counts[i] = n
		}
		return nil
	})
	if err != nil {
		return err
	}
	for i, c := range cols {
		fmt.Fprintf(out, "%s: %d\n", c.Name, counts[i])
	}
	return nil
}

func sameDatabase(a, b string) bool {
	norm := func(u string) string {
		if p, ok := strings.CutPrefix(u, "sqlite:"); ok && !strings.HasPrefix(p, ":") {
			if abs, err := filepath.Abs(p); err == nil {
				return "sqlite:" + abs
			}
		}
		return u
	}
	return norm(a) == norm(b)
}

func requireEmpty(ctx context.Context, s *store.Store, cols []*schema.Collection) error {
	tables, err := s.Dialect().Tables(ctx, s)
	if err != nil {
		return err
	}
	var full []string
	for _, c := range cols {
		if !slices.Contains(tables, c.Name) {
			continue
		}
		n, err := s.Count(ctx, c.Name, nil)
		if err != nil {
			return err
		}
		if n > 0 {
			full = append(full, c.Name)
		}
	}
	if len(full) > 0 {
		return fmt.Errorf("orbit: the target already holds data (%s); nothing was changed", strings.Join(full, ", "))
	}
	return nil
}

func copyCollection(ctx context.Context, from, to *store.Store, d store.Dialect, c *schema.Collection) (int, error) {
	rows, err := from.Select(ctx, c.Name, store.Query{Sort: []string{"created_at", "id"}})
	if err != nil {
		return 0, err
	}
	names := []string{"id", "created_at", "updated_at"}
	var selfRefs []string
	for n := range c.Fields {
		names = append(names, n)
		if t, ok := c.RelationTarget(n); ok && t == c.Name {
			selfRefs = append(selfRefs, n)
		}
	}
	inserted := map[string]bool{}
	for len(rows) > 0 {
		var later []store.Record
		for _, row := range rows {
			if !refsInserted(row, selfRefs, inserted) {
				later = append(later, row)
				continue
			}
			rec := make(store.Record, len(names))
			for _, n := range names {
				v := row[n]
				if f, ok := c.Fields[n]; ok && f.Kind() == "bool" && v != nil {
					v = row.Bool(n)
				}
				rec[n] = v
			}
			if err := to.Insert(ctx, c.Name, rec); err != nil {
				return 0, err
			}
			inserted[row.String("id")] = true
		}
		if len(later) == len(rows) {
			return 0, errors.New("records reference each other in a loop")
		}
		rows = later
	}
	return len(inserted), nil
}

func refsInserted(row store.Record, refs []string, inserted map[string]bool) bool {
	for _, n := range refs {
		if row[n] != nil && !inserted[row.String(n)] {
			return false
		}
	}
	return true
}
