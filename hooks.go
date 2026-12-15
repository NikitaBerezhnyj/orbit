package orbit

import "github.com/NikitaBerezhnyj/orbit/internal/api"

// Hook runs around a record create, update or delete.
type Hook = func(*Ctx, *Record) error

// BeforeCreate runs hooks before a record is inserted. A hook may modify the record; its error aborts with 400.
func (a *App) BeforeCreate(collection string, h Hook) { a.hooks.Add(api.BeforeCreate, collection, h) }

// AfterCreate runs hooks after a record was created. Errors are logged and do not undo the create.
func (a *App) AfterCreate(collection string, h Hook) { a.hooks.Add(api.AfterCreate, collection, h) }

// BeforeUpdate runs hooks with the record as it will be stored. A hook may modify it; its error aborts with 400.
func (a *App) BeforeUpdate(collection string, h Hook) { a.hooks.Add(api.BeforeUpdate, collection, h) }

// AfterUpdate runs hooks after a record was updated. Errors are logged and do not undo the update.
func (a *App) AfterUpdate(collection string, h Hook) { a.hooks.Add(api.AfterUpdate, collection, h) }

// BeforeDelete runs hooks with the record about to be deleted. A hook's error aborts with 400.
func (a *App) BeforeDelete(collection string, h Hook) { a.hooks.Add(api.BeforeDelete, collection, h) }

// AfterDelete runs hooks after a record was deleted. Errors are logged and do not undo the delete.
func (a *App) AfterDelete(collection string, h Hook) { a.hooks.Add(api.AfterDelete, collection, h) }
