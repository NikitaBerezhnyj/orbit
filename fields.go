package orbit

import (
	"github.com/NikitaBerezhnyj/orbit/internal/auth"
	"github.com/NikitaBerezhnyj/orbit/internal/schema"
)

type (
	Fields = schema.Fields
	Field  = schema.Field
	Role   = auth.Role
	User   = auth.User

	Permission = auth.Permission
)

var (
	String   = schema.String
	Int      = schema.Int
	Float    = schema.Float
	Bool     = schema.Bool
	Time     = schema.Time
	Password = schema.Password
	Relation = schema.Relation
	File     = schema.File
)

type OnDelete = schema.OnDelete

const (
	Restrict = schema.Restrict
	Cascade  = schema.Cascade
	SetNull  = schema.SetNull
)
