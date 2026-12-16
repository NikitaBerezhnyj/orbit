package auth

import (
	"errors"
	"fmt"
	"slices"
	"sync"
)

// Permission is a named capability declared in code and granted to roles.
type Permission string

var grants = struct {
	sync.RWMutex
	byRole map[Role][]Permission
}{byRole: map[Role][]Permission{}}

// Grant gives the role the permissions. Grants are process-wide because a
// Role is a plain value; App checks them at startup.
func (r Role) Grant(p ...Permission) {
	grants.Lock()
	defer grants.Unlock()
	grants.byRole[r] = append(grants.byRole[r], p...)
}

// ResetGrants removes every grant. It exists for tests.
func ResetGrants() {
	grants.Lock()
	defer grants.Unlock()
	grants.byRole = map[Role][]Permission{}
}

// Can reports whether the user's role holds p. A nil (anonymous) user holds nothing.
func (u *User) Can(p Permission) bool {
	if u == nil {
		return false
	}
	grants.RLock()
	defer grants.RUnlock()
	return slices.Contains(grants.byRole[u.Role], p)
}

// ValidatePermissions reports grants of undeclared permissions and grants
// made by undeclared roles.
func ValidatePermissions(roles []Role, declared []Permission) error {
	grants.RLock()
	defer grants.RUnlock()
	var errs []error
	for role, ps := range grants.byRole {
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
