package orbit

import "github.com/NikitaBerezhnyj/orbit/internal/schema"

type (
	Fields = schema.Fields
	Field  = schema.Field
)

var (
	String   = schema.String
	Int      = schema.Int
	Float    = schema.Float
	Bool     = schema.Bool
	Time     = schema.Time
	Password = schema.Password
)
