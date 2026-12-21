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

// String declares a text field.
func String() *Field { return schema.String() }

// Int declares an integer field.
func Int() *Field { return schema.Int() }

// Float declares a floating-point field.
func Float() *Field { return schema.Float() }

// Bool declares a boolean field.
func Bool() *Field { return schema.Bool() }

// Time declares a timestamp field.
func Time() *Field { return schema.Time() }

// Password declares a field stored as an argon2id hash.
func Password() *Field { return schema.Password() }

// Relation declares a reference to a record of the target collection.
func Relation(target string) *Field { return schema.Relation(target) }

// File declares a file attachment field.
func File() *Field { return schema.File() }

type OnDelete = schema.OnDelete

const (
	Restrict = schema.Restrict
	Cascade  = schema.Cascade
	SetNull  = schema.SetNull
)
