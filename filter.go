package orbit

import "github.com/NikitaBerezhnyj/orbit/internal/store"

type (
	Filter = store.Filter
	Record = store.Record
)

var (
	Allow = store.All
	Deny  = store.None
	Eq    = store.Eq
	Ne    = store.Ne
	Gt    = store.Gt
	Gte   = store.Gte
	Lt    = store.Lt
	Lte   = store.Lte
	In    = store.In
	And   = store.And
	Or    = store.Or
)
