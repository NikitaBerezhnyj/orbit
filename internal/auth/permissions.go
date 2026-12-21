package auth

import (
	"errors"
	"fmt"
	"slices"
	"sync"
)

// Permission is a named capability declared in code and granted to roles.
type Permission string

// Grants is the table of permissions held by each role. The zero value is empty and ready to use.
type Grants struct {
	mu     sync.RWMutex
	byRole map[Role][]Permission
}

// Grant gives the role the permissions.
func (g *Grants) Grant(r Role, p ...Permission) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.byRole == nil {
		g.byRole = map[Role][]Permission{}
	}
	g.byRole[r] = append(g.byRole[r], p...)
}

// Bind returns u tied to g, so that u.Can consults g.
func (g *Grants) Bind(u User) *User {
	u.grants = g
	return &u
}

// Can reports whether the user's role holds p. A nil (anonymous) user holds nothing.
func (u *User) Can(p Permission) bool {
	if u == nil || u.grants == nil {
		return false
	}
	u.grants.mu.RLock()
	defer u.grants.mu.RUnlock()
	return slices.Contains(u.grants.byRole[u.Role], p)
}

// ValidatePermissions reports grants of undeclared permissions and grants
// made by undeclared roles.
func (g *Grants) Validate(roles []Role, declared []Permission) error {
	g.mu.RLock()
	defer g.mu.RUnlock()
	var errs []error
	for role, ps := range g.byRole {
		if !slices.Contains(roles, role) {
			errs = append(errs, fmt.Errorf("auth: permissions granted to role %q, which is not declared with Roles", role))
		}
		for _, p := range ps {
			if !slices.Contains(declared, p) {
				errs = append(errs, fmt.Errorf("auth: role %q is granted permission %q, which is not declared with Permissions", role, p))
			}
		}
	}
	return errors.Join(errs...)
}
