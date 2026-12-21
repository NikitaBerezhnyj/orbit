package store

import (
	"context"
	"errors"
	"strings"
)

// ColumnType is the neutral storage type of a column.
type ColumnType string

const (
	Integer ColumnType = "INTEGER"
	Real    ColumnType = "REAL"
	Text    ColumnType = "TEXT"
	Bool    ColumnType = "BOOLEAN"
	// AutoKey is an auto-incrementing integer primary key.
	AutoKey ColumnType = "AUTOKEY"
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
	Ref     *Ref
}

// Ref is a foreign key to the id of Table. OnDelete is the SQL action:
// "CASCADE", "SET NULL" or "RESTRICT".
type Ref struct{ Table, OnDelete string }

// Stmt is one SQL statement with its arguments, written with "?" placeholders.
type Stmt struct {
	SQL  string
	Args []any
}

// Rebuild describes copying a table into a new shape. Select has one
// expression per entry of Columns and takes Args; Dedupe lists quoted columns
// that become unique and whose duplicate rows are dropped, keeping the first.
type Rebuild struct {
	Table   string
	Create  func(table string) string
	Columns []string
	Select  []string
	Args    []any
	Dedupe  []string
}

// AlterKind is the kind of an AlterOp.
type AlterKind int

const (
	AddColumn AlterKind = iota
	SetType
	SetRequired
	SetOptional
	AddUnique
	DropUnique
	DropColumn
	AddRef
	DropRef
)

// AlterOp is one in-place change to a column. Type is the target type and From
// the current one (SetType); Default fills existing rows (AddColumn,
// SetRequired); Required and Unique are the constraints of an added column;
// Dedupe deletes later rows with duplicate values before AddUnique. Ref is the
// foreign key of an added column or of AddRef.
type AlterOp struct {
	Kind             AlterKind
	Column           string
	Type, From       ColumnType
	Default          any
	Required, Unique bool
	Dedupe           bool
	Ref              *Ref
}

// Dialect hides what differs between databases.
type Dialect interface {
	Name() string
	// Rebind turns "?" placeholders into the database's own.
	Rebind(query string) string
	TypeSQL(ColumnType) string
	Tables(ctx context.Context, s *Store) ([]string, error)
	Columns(ctx context.Context, s *Store, table string) (map[string]Column, error)
	AddColumn(table, column string, t ColumnType) Stmt
	// Alter returns statements applying ops to table in place, or false when the
	// database cannot and the table must be rebuilt.
	Alter(table string, ops []AlterOp) ([]Stmt, bool)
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
		return openPostgres(url)
	}
	return nil, errors.New("store: unsupported DB_URL: use sqlite:<path>, sqlite::memory:, postgres://<url> or postgresql://<url>")
}
