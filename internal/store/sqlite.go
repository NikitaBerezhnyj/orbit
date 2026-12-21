package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	_ "modernc.org/sqlite"
)

func openSQLite(path string) (*Store, error) {
	if path == "" {
		return nil, errors.New("store: DB_URL sqlite: needs a path or the name :memory")
	}
	const pragmas = "_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	memory := path == ":memory:"
	dsn := "file:" + path + "?" + pragmas
	if memory {
		dsn = "file::memory:?" + pragmas
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if memory {
		db.SetMaxOpenConns(1)
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db, root: db, dialect: sqliteDialect{}}, nil
}

type sqliteDialect struct{}

func quote(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

func (sqliteDialect) Rebind(query string) string { return query }

func (sqliteDialect) Name() string { return "sqlite" }

func (sqliteDialect) TypeSQL(t ColumnType) string {
	switch t {
	case Bool:
		return "INTEGER"
	case AutoKey:
		return "INTEGER PRIMARY KEY AUTOINCREMENT"
	}
	return string(t)
}

func (sqliteDialect) Alter(string, []AlterOp) ([]Stmt, bool) { return nil, false }

func (sqliteDialect) Tables(ctx context.Context, s *Store) ([]string, error) {
	rows, err := s.Rows(ctx, "SELECT name FROM sqlite_master WHERE type = 'table'")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range rows {
		if n := r.String("name"); !strings.HasPrefix(n, "sqlite_") {
			out = append(out, n)
		}
	}
	return out, nil
}

func (sqliteDialect) Columns(ctx context.Context, s *Store, table string) (map[string]Column, error) {
	info, err := s.Rows(ctx, "PRAGMA table_info("+quote(table)+")")
	if err != nil {
		return nil, err
	}
	cols := make(map[string]Column, len(info))
	for _, r := range info {
		cols[r.String("name")] = Column{Type: ColumnType(strings.ToUpper(r.String("type"))), NotNull: r.Int("notnull") != 0}
	}
	fks, err := s.Rows(ctx, "PRAGMA foreign_key_list("+quote(table)+")")
	if err != nil {
		return nil, err
	}
	for _, fk := range fks {
		c := cols[fk.String("from")]
		c.Ref = &Ref{Table: fk.String("table"), OnDelete: strings.ToUpper(fk.String("on_delete"))}
		cols[fk.String("from")] = c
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
			c.Unique = true
			cols[members[0].String("name")] = c
		}
	}
	return cols, nil
}

func (d sqliteDialect) AddColumn(table, column string, t ColumnType) Stmt {
	return Stmt{SQL: fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", quote(table), quote(column), d.TypeSQL(t))}
}

// RebuildTable copies into a new table and renames it, since SQLite cannot
// alter a column in place.
func (sqliteDialect) RebuildTable(r Rebuild) []Stmt {
	tmp := r.Table + "__new"
	insert := fmt.Sprintf("INSERT INTO %s (%s) SELECT %s FROM %s", quote(tmp), strings.Join(r.Columns, ", "), strings.Join(r.Select, ", "), quote(r.Table))
	if len(r.Dedupe) > 0 {
		conds := make([]string, len(r.Dedupe))
		for i, col := range r.Dedupe {
			conds[i] = fmt.Sprintf("(%[1]s IS NULL OR rowid IN (SELECT MIN(rowid) FROM %[2]s WHERE %[1]s IS NOT NULL GROUP BY %[1]s))", col, quote(r.Table))
		}
		insert += " WHERE " + strings.Join(conds, " AND ")
	}
	return []Stmt{
		{SQL: "DROP TABLE IF EXISTS " + quote(tmp)},
		{SQL: r.Create(tmp)},
		{SQL: insert, Args: r.Args},
		{SQL: "DROP TABLE " + quote(r.Table)},
		{SQL: fmt.Sprintf("ALTER TABLE %s RENAME TO %s", quote(tmp), quote(r.Table))},
	}
}

func (sqliteDialect) Classify(err error) ErrorKind {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "UNIQUE constraint failed"):
		return ErrUnique
	case strings.Contains(msg, "FOREIGN KEY constraint failed"):
		return ErrForeignKey
	}
	return ErrOther
}
