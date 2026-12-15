package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ColumnType is the neutral storage type of a column.
type ColumnType string

const (
	Integer ColumnType = "INTEGER"
	Real    ColumnType = "REAL"
	Text    ColumnType = "TEXT"
)

// ErrorKind classifies a database error.
type ErrorKind int

const (
	ErrOther ErrorKind = iota
	ErrUnique
	ErrForeignKey
)

// Column describes an existing column as found in the database.
type Column struct {
	Type    ColumnType
	NotNull bool
	Unique  bool
}

// Stmt is one SQL statement with its arguments, written with "?" placeholders.
type Stmt struct {
	SQL  string
	Args []any
}

// Rebuild describes copying a table into a new shape. Select has one
// expression per entry of Columns and takes Args; Dedupe lists quoted columns
// that become unique and whose duplicate rows are dropped, keeping the first.
type Rebuild struct {
	Table     string
	Create    func(table string) string
	Columns   []string
	Select    []string
	Args      []any
	Dedupe    []string
}

// Dialect hides what differs between databases.
type Dialect interface {
	// Rebind turns "?" placeholders into the database's own.
	Rebind(query string) string
	TypeSQL(ColumnType) string
	Tables(ctx context.Context, s *Store) ([]string, error)
	Columns(ctx context.Context, s *Store, table string) (map[string]Column, error)
	AddColumn(table, column string, t ColumnType) Stmt
	RebuildTable(Rebuild) []Stmt
	Classify(err error) ErrorKind
}

// Classify reports what kind of constraint error err is.
func (s *Store) Classify(err error) ErrorKind { return s.dialect.Classify(err) }

// Dialect returns the store's dialect.
func (s *Store) Dialect() Dialect { return s.dialect }

// Open opens the database named by a DB_URL: "sqlite:<path>" (or
// "sqlite::memory:"), "postgres://..." or "postgresql://...".
func Open(url string) (*Store, error) {
	switch {
	case strings.HasPrefix(url, "sqlite:"):
		return openSQLite(strings.TrimPrefix(url, "sqlite:"))
	case strings.HasPrefix(url, "postgres://"), strings.HasPrefix(url, "postgresql://"):
		return nil, fmt.Errorf("store: PostgreSQL is not supported yet")
	}
	return nil, errors.New("store: unsupported DB_URL: use sqlite:<path>, sqlite::memory:, postgres://... or postgresql://...")
}
