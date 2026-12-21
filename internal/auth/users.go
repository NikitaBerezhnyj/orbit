package auth

import (
	"fmt"

	"github.com/NikitaBerezhnyj/orbit/internal/schema"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

// UsersCollection is the name of the built-in users collection.
const UsersCollection = "users"

// RolesTable is the table of declared roles, the target of users.role_id.
const RolesTable = "_orbit_roles"

var builtinFields = []string{"email", "password", "role_id", "verified"}

// Users builds the built-in users collection extended with extra fields.
func Users(extra schema.Fields) (*schema.Collection, error) {
	fields := schema.Fields{
		"email":    schema.String().Required().Unique(),
		"password": schema.Password(),
		"role_id":  schema.Relation(RolesTable).Required(),
		"verified": schema.Bool().Default(false),
	}
	for n, f := range extra {
		for _, b := range builtinFields {
			if n == b {
				return nil, fmt.Errorf("auth: user field %q is built in and cannot be redefined", n)
			}
		}
		fields[n] = f
	}
	return schema.New(UsersCollection, fields)
}

// User is the authenticated user of a request.
type User struct {
	ID       string
	Email    string
	Role     Role
	Verified bool

	grants *Grants
}

// UserFromRecord builds a User from a users row.
func UserFromRecord(rec store.Record) User {
	return User{ID: rec.String("id"), Email: rec.String("email"), Role: Role(rec.String("role_id")), Verified: rec.Bool("verified")}
}

// HasRole reports whether the user holds role r.
func (u User) HasRole(r Role) bool { return u.Role == r }
