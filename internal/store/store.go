package store

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"sort"
	"strings"
)

type conn interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type Store struct {
	db      conn
	root    *sql.DB
	dialect Dialect
	paths   PathResolver
	commits *[]func()
}

// AfterCommit runs fn once the surrounding transaction has committed, and never if it rolls back.
// Outside a transaction fn runs at once.
func (s *Store) AfterCommit(fn func()) {
	if s.commits == nil {
		fn()
		return
	}
	*s.commits = append(*s.commits, fn)
}

// SetPaths enables dotted relation paths in filters. Call it before the store is used concurrently.
func (s *Store) SetPaths(r PathResolver) { s.paths = r }

func (s *Store) Close() error { return s.root.Close() }

func (s *Store) Ping(ctx context.Context) error { return s.root.PingContext(ctx) }

// Raw returns the underlying connection pool for raw SQL.
func (s *Store) Raw() *sql.DB { return s.root }

func (s *Store) Exec(ctx context.Context, query string, args ...any) error {
	_, err := s.db.ExecContext(ctx, s.dialect.Rebind(query), args...)
	return err
}

type Query struct {
	Filter Filter
	// Sort lists field names; a leading "-" sorts descending.
	Sort   []string
	Limit  int
	Offset int
}

func (s *Store) Select(ctx context.Context, table string, q Query) ([]Record, error) {
	tbl, err := ident(table)
	if err != nil {
		return nil, err
	}
	cond, args, err := s.where(table, q.Filter)
	if err != nil {
		return nil, err
	}
	query := "SELECT * FROM " + tbl + cond
	if len(q.Sort) > 0 {
		terms := make([]string, len(q.Sort))
		for i, field := range q.Sort {
			dir := " ASC"
			if rest, ok := strings.CutPrefix(field, "-"); ok {
				field, dir = rest, " DESC"
			}
			col, err := ident(field)
			if err != nil {
				return nil, err
			}
			terms[i] = col + dir
		}
		query += " ORDER BY " + strings.Join(terms, ", ")
	}
	if q.Limit > 0 || q.Offset > 0 {
		limit := q.Limit
		if limit <= 0 {
			limit = math.MaxInt64
		}
		query += " LIMIT ? OFFSET ?"
		args = append(args, limit, max(q.Offset, 0))
	}
	return s.Rows(ctx, query, args...)
}

// Rows runs a raw read query and returns every row as a Record.
func (s *Store) Rows(ctx context.Context, query string, args ...any) ([]Record, error) {
	rows, err := s.db.QueryContext(ctx, s.dialect.Rebind(query), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out []Record
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		rec := make(Record, len(cols))
		for i, c := range cols {
			rec[c] = vals[i]
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// Tx is a transaction handed to the function given to Store.Tx. Its embedded
// Store runs every statement inside the transaction.
type Tx struct{ *Store }

// Tx runs fn in a transaction: commit when fn returns nil, roll back otherwise.
func (s *Store) Tx(ctx context.Context, fn func(*Tx) error) error {
	tx, err := s.root.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	var commits []func()
	if err := fn(&Tx{&Store{db: tx, root: s.root, dialect: s.dialect, paths: s.paths, commits: &commits}}); err != nil {
		tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, f := range commits {
		f()
	}
	return nil
}

// SchemaTx is Tx for schema changes. SQLite rebuilds a table by dropping the
// old one, which would fire foreign key actions on rows that reference it, so
// enforcement is off inside the transaction and checked before it commits.
func (s *Store) SchemaTx(ctx context.Context, fn func(*Tx) error) error {
	if s.dialect.Name() != "sqlite" {
		return s.Tx(ctx, fn)
	}
	c, err := s.root.Conn(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	if _, err := c.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return err
	}
	defer c.ExecContext(context.WithoutCancel(ctx), "PRAGMA foreign_keys = ON")
	tx, err := c.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	err = fn(&Tx{&Store{db: tx, root: s.root, dialect: s.dialect, paths: s.paths}})
	if err == nil {
		err = foreignKeyCheck(ctx, tx)
	}
	if err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func foreignKeyCheck(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		return fmt.Errorf("store: the change leaves records pointing at missing records")
	}
	return rows.Err()
}

func (s *Store) Count(ctx context.Context, table string, f Filter) (int64, error) {
	tbl, err := ident(table)
	if err != nil {
		return 0, err
	}
	cond, args, err := s.where(table, f)
	if err != nil {
		return 0, err
	}
	var n int64
	err = s.db.QueryRowContext(ctx, s.dialect.Rebind("SELECT COUNT(*) FROM "+tbl+cond), args...).Scan(&n)
	return n, err
}

func (s *Store) Insert(ctx context.Context, table string, rec Record) error {
	tbl, err := ident(table)
	if err != nil {
		return err
	}
	keys, err := sortedKeys(rec)
	if err != nil {
		return err
	}
	if len(keys) == 0 {
		_, err = s.db.ExecContext(ctx, s.dialect.Rebind("INSERT INTO "+tbl+" DEFAULT VALUES"))
		return err
	}
	cols := make([]string, len(keys))
	args := make([]any, len(keys))
	for i, k := range keys {
		cols[i], _ = ident(k)
		args[i] = rec[k]
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(keys)), ",")
	_, err = s.db.ExecContext(ctx, s.dialect.Rebind("INSERT INTO "+tbl+" ("+strings.Join(cols, ", ")+") VALUES ("+marks+")"), args...)
	return err
}

// Update sets the fields of rec on every row matching f and returns the number of rows changed.
func (s *Store) Update(ctx context.Context, table string, f Filter, rec Record) (int64, error) {
	tbl, err := ident(table)
	if err != nil {
		return 0, err
	}
	keys, err := sortedKeys(rec)
	if err != nil {
		return 0, err
	}
	if len(keys) == 0 {
		return 0, fmt.Errorf("store: update without fields")
	}
	cond, condArgs, err := s.where(table, f)
	if err != nil {
		return 0, err
	}
	sets := make([]string, len(keys))
	args := make([]any, 0, len(keys)+len(condArgs))
	for i, k := range keys {
		col, _ := ident(k)
		sets[i] = col + " = ?"
		args = append(args, rec[k])
	}
	res, err := s.db.ExecContext(ctx, s.dialect.Rebind("UPDATE "+tbl+" SET "+strings.Join(sets, ", ")+cond), append(args, condArgs...)...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) Delete(ctx context.Context, table string, f Filter) (int64, error) {
	tbl, err := ident(table)
	if err != nil {
		return 0, err
	}
	cond, args, err := s.where(table, f)
	if err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, s.dialect.Rebind("DELETE FROM "+tbl+cond), args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func sortedKeys(rec Record) ([]string, error) {
	keys := make([]string, 0, len(rec))
	for k := range rec {
		if _, err := ident(k); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys, nil
}
