// Package auth holds roles, the built-in users collection and the User type.
package auth

import (
	"context"
	"fmt"
	"strings"

	"github.com/NikitaBerezhnyj/orbit/internal/schema"
	"github.com/NikitaBerezhnyj/orbit/internal/store"
)

// Role is a role declared in code. It is stored by name.
type Role string

// Roles are the roles an app declares and the one new users get.
type Roles struct {
	Declared []Role
	Default  Role
}

// Validate reports an invalid role set: an empty or repeated role, or a
// default that is missing or not declared.
func (r *Roles) Validate() error {
	seen := map[Role]bool{}
	for _, role := range r.Declared {
		switch {
		case role == "" || strings.TrimSpace(string(role)) != string(role):
			return fmt.Errorf("auth: invalid role %q: it must be non-empty without surrounding spaces", role)
		case seen[role]:
			return fmt.Errorf("auth: role %q declared twice", role)
		}
		seen[role] = true
	}
	switch {
	case r.Default == "":
		return fmt.Errorf("auth: no default role: call DefaultRole with a declared role")
	case !seen[r.Default]:
		return fmt.Errorf("auth: default role %q is not declared with Roles", r.Default)
	}
	return nil
}

// Sync stores the declared roles in _orbit_roles and removes roles that are no
// longer declared. Removing a role that users hold is destructive: it is
// returned as pending and deletes those users.
func (r *Roles) Sync(ctx context.Context, s *store.Store) (schema.Pending, error) {
	if err := r.Validate(); err != nil {
		return schema.Pending{}, err
	}
	if err := s.Exec(ctx, `CREATE TABLE IF NOT EXISTS _orbit_roles (id TEXT PRIMARY KEY)`); err != nil {
		return schema.Pending{}, err
	}
	for _, role := range r.Declared {
		if err := s.Exec(ctx, `INSERT INTO _orbit_roles (id) VALUES (?) ON CONFLICT DO NOTHING`, string(role)); err != nil {
			return schema.Pending{}, err
		}
	}
	declared := map[string]bool{}
	for _, role := range r.Declared {
		declared[string(role)] = true
	}
	stored, err := s.Rows(ctx, `SELECT id FROM _orbit_roles ORDER BY id`)
	if err != nil {
		return schema.Pending{}, err
	}
	var held schema.Pending
	for _, row := range stored {
		id := row.String("id")
		if declared[id] {
			continue
		}
		held, err = r.remove(ctx, s, id, held)
		if err != nil {
			return schema.Pending{}, err
		}
	}
	return held, nil
}

func (r *Roles) remove(ctx context.Context, s *store.Store, id string, held schema.Pending) (schema.Pending, error) {
	rows, err := s.Rows(ctx, `SELECT COUNT(*) AS n FROM users WHERE role_id = ?`, id)
	if err != nil {
		return held, err
	}
	n := rows[0].Int("n")
	if n == 0 {
		return held, s.Exec(ctx, `DELETE FROM _orbit_roles WHERE id = ?`, id)
	}
	step := schema.Step{
		Collection:  "users",
		Description: fmt.Sprintf("remove role %q: %d users holding it would be deleted", id, n),
		Destructive: true,
	}
	return held.Merge(schema.RawChange(step, []string{
		`DELETE FROM users WHERE role_id = ?`,
		`DELETE FROM _orbit_roles WHERE id = ?`,
	}, id)), nil
}
