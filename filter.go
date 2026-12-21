package orbit

import "github.com/NikitaBerezhnyj/orbit/internal/store"

type (
	Filter = store.Filter
	Record = store.Record
)

// Allow matches every record.
func Allow() Filter { return store.All() }

// Deny matches no record.
func Deny() Filter { return store.None() }

// Eq matches records whose field equals value.
func Eq(field string, value any) Filter { return store.Eq(field, value) }

// Ne matches records whose field differs from value.
func Ne(field string, value any) Filter { return store.Ne(field, value) }

// Gt matches records whose field is greater than value.
func Gt(field string, value any) Filter { return store.Gt(field, value) }

// Gte matches records whose field is greater than or equal to value.
func Gte(field string, value any) Filter { return store.Gte(field, value) }

// Lt matches records whose field is less than value.
func Lt(field string, value any) Filter { return store.Lt(field, value) }

// Lte matches records whose field is less than or equal to value.
func Lte(field string, value any) Filter { return store.Lte(field, value) }

// In matches records whose field equals any of values.
func In(field string, values ...any) Filter { return store.In(field, values...) }

// And matches records that satisfy every filter.
func And(filters ...Filter) Filter { return store.And(filters...) }

// Or matches records that satisfy any filter.
func Or(filters ...Filter) Filter { return store.Or(filters...) }
