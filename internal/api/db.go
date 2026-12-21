package api

import (
	"context"
	"database/sql"

	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

// DB is the database access Project code gets through Ctx. It skips rules and hooks.
type DB interface {
	Select(ctx context.Context, table string, q store.Query) ([]store.Record, error)
	Count(ctx context.Context, table string, f store.Filter) (int64, error)
	Insert(ctx context.Context, table string, rec store.Record) error
	Update(ctx context.Context, table string, f store.Filter, rec store.Record) (int64, error)
	Delete(ctx context.Context, table string, f store.Filter) (int64, error)
	Exec(ctx context.Context, query string, args ...any) error
	Rows(ctx context.Context, query string, args ...any) ([]store.Record, error)
	Raw() *sql.DB
	// Tx runs fn in a transaction: commit when fn returns nil, roll back otherwise.
	// Inside a transaction it joins the running one.
	Tx(ctx context.Context, fn func(DB) error) error
}

type storeDB struct {
	*store.Store
	inTx bool
}

// NewDB wraps s as a DB.
func NewDB(s *store.Store) DB { return storeDB{Store: s} }

// StoreOf returns the store behind a DB made by NewDB, or nil for any other DB.
func StoreOf(db DB) *store.Store {
	if d, ok := db.(storeDB); ok {
		return d.Store
	}
	return nil
}

func (d storeDB) Tx(ctx context.Context, fn func(DB) error) error {
	if d.inTx {
		return fn(d)
	}
	return d.Store.Tx(ctx, func(tx *store.Tx) error { return fn(storeDB{tx.Store, true}) })
}
