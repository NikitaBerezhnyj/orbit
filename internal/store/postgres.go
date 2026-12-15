package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func openPostgres(url string) (*Store, error) {
	db, err := sql.Open("pgx", url)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db, root: db, dialect: postgresDialect{}}, nil
}

type postgresDialect struct{}

func (postgresDialect) Name() string { return "postgres" }

// Rebind numbers the "?" placeholders and leaves quoted text alone.
func (postgresDialect) Rebind(query string) string {
	var b strings.Builder
	var quote byte
	n := 0
	for i := 0; i < len(query); i++ {
		c := query[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '?':
			n++
			b.WriteString("$" + strconv.Itoa(n))
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

func (postgresDialect) TypeSQL(t ColumnType) string {
	switch t {
	case Integer:
		return "BIGINT"
	case Real:
		return "DOUBLE PRECISION"
	case Bool:
		return "BOOLEAN"
	case AutoKey:
		return "BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY"
	}
	return "TEXT"
}

func (postgresDialect) Tables(ctx context.Context, s *Store) ([]string, error) {
	rows, err := s.Rows(ctx, "SELECT table_name FROM information_schema.tables WHERE table_schema = current_schema() AND table_type = 'BASE TABLE'")
	if err != nil {
		return nil, err
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.String("table_name")
	}
	return out, nil
}

var uniqueIndex = regexp.MustCompile(`^CREATE UNIQUE INDEX \S+ ON \S+ USING \w+ \("?(\w+)"?\)$`)

func (postgresDialect) Columns(ctx context.Context, s *Store, table string) (map[string]Column, error) {
	info, err := s.Rows(ctx, "SELECT column_name, data_type, is_nullable FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = ?", table)
	if err != nil {
		return nil, err
	}
	cols := make(map[string]Column, len(info))
	for _, r := range info {
		t := Text
		switch r.String("data_type") {
		case "bigint", "integer", "smallint":
			t = Integer
		case "double precision", "real", "numeric":
			t = Real
		case "boolean":
			t = Bool
		}
		cols[r.String("column_name")] = Column{Type: t, NotNull: r.String("is_nullable") == "NO"}
	}
	fks, err := s.Rows(ctx, `SELECT a.attname::text AS col, rt.relname::text AS ref_table, c.confdeltype::text AS action
FROM pg_constraint c
JOIN pg_class t ON t.oid = c.conrelid
JOIN pg_namespace n ON n.oid = t.relnamespace
JOIN pg_class rt ON rt.oid = c.confrelid
JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
WHERE c.contype = 'f' AND array_length(c.conkey, 1) = 1 AND n.nspname = current_schema() AND t.relname = ?`, table)
	if err != nil {
		return nil, err
	}
	actions := map[string]string{"c": "CASCADE", "n": "SET NULL", "r": "RESTRICT", "a": "NO ACTION"}
	for _, fk := range fks {
		c := cols[fk.String("col")]
		c.Ref = &Ref{Table: fk.String("ref_table"), OnDelete: actions[fk.String("action")]}
		cols[fk.String("col")] = c
	}
	idx, err := s.Rows(ctx, "SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema() AND tablename = ?", table)
	if err != nil {
		return nil, err
	}
	for _, i := range idx {
		if m := uniqueIndex.FindStringSubmatch(i.String("indexdef")); m != nil {
			c := cols[m[1]]
			c.Unique = true
			cols[m[1]] = c
		}
	}
	return cols, nil
}

func (d postgresDialect) AddColumn(table, column string, t ColumnType) Stmt {
	return Stmt{SQL: fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", quote(table), quote(column), d.TypeSQL(t))}
}

func (d postgresDialect) Alter(table string, ops []AlterOp) ([]Stmt, bool) {
	t := quote(table)
	var out []Stmt
	add := func(format string, args ...any) { out = append(out, Stmt{SQL: fmt.Sprintf(format, args...)}) }
	for _, op := range ops {
		c := quote(op.Column)
		constraint := quote(table + "_" + op.Column + "_key")
		fk := quote(table + "_" + op.Column + "_fkey")
		addRef := func(r *Ref) {
			add("ALTER TABLE %s ADD CONSTRAINT %s FOREIGN KEY (%s) REFERENCES %s (\"id\") ON DELETE %s", t, fk, c, quote(r.Table), r.OnDelete)
		}
		switch op.Kind {
		case AddColumn:
			out = append(out, d.AddColumn(table, op.Column, op.Type))
			if op.Default != nil {
				out = append(out, Stmt{SQL: fmt.Sprintf("UPDATE %s SET %s = ?", t, c), Args: []any{op.Default}})
			}
			if op.Required {
				add("ALTER TABLE %s ALTER COLUMN %s SET NOT NULL", t, c)
			}
			if op.Unique {
				add("ALTER TABLE %s ADD CONSTRAINT %s UNIQUE (%s)", t, constraint, c)
			}
			if op.Ref != nil {
				addRef(op.Ref)
			}
		case AddRef:
			addRef(op.Ref)
		case DropRef:
			add("ALTER TABLE %s DROP CONSTRAINT %s", t, fk)
		case SetType:
			target := d.TypeSQL(op.Type)
			using := fmt.Sprintf("CAST(%s AS %s)", c, target)
			switch {
			case op.Type == Bool && op.From != Text:
				using = c + " <> 0"
			case op.From == Bool:
				using = fmt.Sprintf("CAST(CASE WHEN %s THEN 1 ELSE 0 END AS %s)", c, target)
			}
			add("ALTER TABLE %s ALTER COLUMN %s TYPE %s USING %s", t, c, target, using)
		case SetRequired:
			if op.Default != nil {
				out = append(out, Stmt{SQL: fmt.Sprintf("UPDATE %s SET %s = ? WHERE %s IS NULL", t, c, c), Args: []any{op.Default}})
			}
			add("ALTER TABLE %s ALTER COLUMN %s SET NOT NULL", t, c)
		case SetOptional:
			add("ALTER TABLE %s ALTER COLUMN %s DROP NOT NULL", t, c)
		case AddUnique:
			if op.Dedupe {
				add("DELETE FROM %[1]s WHERE ctid IN (SELECT ctid FROM (SELECT ctid, ROW_NUMBER() OVER (PARTITION BY %[2]s ORDER BY ctid) AS n FROM %[1]s WHERE %[2]s IS NOT NULL) d WHERE n > 1)", t, c)
			}
			add("ALTER TABLE %s ADD CONSTRAINT %s UNIQUE (%s)", t, constraint, c)
		case DropUnique:
			add("ALTER TABLE %s DROP CONSTRAINT %s", t, constraint)
		case DropColumn:
			add("ALTER TABLE %s DROP COLUMN %s", t, c)
		}
	}
	return out, true
}

func (postgresDialect) RebuildTable(Rebuild) []Stmt {
	panic("store: PostgreSQL alters tables in place")
}

func (postgresDialect) Classify(err error) ErrorKind {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "23505":
			return ErrUnique
		case "23503":
			return ErrForeignKey
		}
	}
	return ErrOther
}
