package orbit

import (
	"errors"

	"github.com/NikitaBerezhnyj/orbit/internal/api"
	"github.com/NikitaBerezhnyj/orbit/internal/auth"
)

// Ctx describes the current request for rules and hooks. User is nil when the request is anonymous.
type Ctx = api.Ctx

// DB is the database access of a Ctx. It skips rules and hooks.
type DB = api.DB

// ReadRule sets the read rule of a collection. Only records matching the returned filter are visible.
func (a *App) ReadRule(collection string, rule func(*Ctx) Filter) {
	a.rules.Set(api.Read, collection, rule)
}

// UpdateRule sets the update rule of a collection. Only records matching the returned filter can be changed.
func (a *App) UpdateRule(collection string, rule func(*Ctx) Filter) {
	a.rules.Set(api.Update, collection, rule)
}

// DeleteRule sets the delete rule of a collection. Only records matching the returned filter can be deleted.
func (a *App) DeleteRule(collection string, rule func(*Ctx) Filter) {
	a.rules.Set(api.Delete, collection, rule)
}

// CreateRule sets the create rule of a collection. Without a rule every operation is denied.
func (a *App) CreateRule(collection string, rule func(*Ctx) bool) {
	a.rules.SetCreate(collection, rule)
}

func (a *App) validateRules() error {
	names := []string{auth.UsersCollection}
	for _, c := range a.collections {
		names = append(names, c.Name)
	}
	return errors.Join(a.rules.Validate(names), a.hooks.Validate(names), a.grants.Validate(a.roles.Declared, a.permissions))
}
