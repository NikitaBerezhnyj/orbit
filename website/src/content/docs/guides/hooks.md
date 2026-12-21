---
title: Hooks
description: Run code before and after records change.
sidebar:
  order: 5
---

Hooks run around create, update and delete. A hook has the signature `func(*orbit.Ctx, *orbit.Record) error`.

| Method                         | When                                   |
| ------------------------------ | -------------------------------------- |
| `app.BeforeCreate(name, hook)` | before insert                          |
| `app.AfterCreate(name, hook)`  | after the create was committed         |
| `app.BeforeUpdate(name, hook)` | before update                          |
| `app.AfterUpdate(name, hook)`  | after the update was committed         |
| `app.BeforeDelete(name, hook)` | before delete                          |
| `app.AfterDelete(name, hook)`  | after the delete was committed         |

## Before hooks

A before hook may change the record or return an error. An error aborts the operation and answers 400. The hook runs inside the write transaction.

```go
app.BeforeCreate("posts", func(c *orbit.Ctx, r *orbit.Record) error {
	r.Set("owner_id", c.User.ID)
	return nil
})
```

What the record contains:

- BeforeCreate: the record as it will be stored, including `id`, timestamps and hashed passwords.
- BeforeUpdate: the existing row merged with the patch. Only changed columns are written, and `id` never is.
- BeforeDelete: the existing row.

`c.DB` inside a before hook is an `orbit.DB` bound to the transaction, so queries in the hook are part of it, and `c.DB.Tx` joins it.

## After hooks

After hooks run once the transaction has committed. An error is logged and does not undo the operation.
