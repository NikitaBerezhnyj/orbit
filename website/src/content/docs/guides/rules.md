---
title: Rules and filters
description: Control who can read, create, update and delete records.
sidebar:
  order: 4
---

A rule decides what the caller may do with a collection. Rules are declared per collection and operation. Without a rule, the operation is denied.

```go
app.ReadRule("posts", func(*orbit.Ctx) orbit.Filter { return orbit.Allow() })
app.CreateRule("posts", func(c *orbit.Ctx) bool { return c.User != nil })
app.UpdateRule("posts", ownerOrAdmin)
app.DeleteRule("posts", ownerOrAdmin)
```

## Filters

Read, update and delete rules return an `orbit.Filter`. Orbit adds it to the SQL with AND, so a list contains only permitted records and a single record outside the filter answers 404.

```go
ownerOrAdmin := func(c *orbit.Ctx) orbit.Filter {
	switch {
	case c.User == nil:
		return nil
	case c.User.Role == Admin:
		return orbit.Allow()
	}
	return orbit.Eq("owner_id", c.User.ID)
}
```

- Returning `nil` denies the whole operation (401 for anonymous callers, 403 otherwise).
- `orbit.Deny()` returns a filter that matches nothing, so the records look missing.
- `orbit.Allow()` matches everything.

Available filters: `Eq`, `Ne`, `Gt`, `Gte`, `Lt`, `Lte`, `In`, `And` and `Or`.

```go
orbit.Or(
	orbit.Eq("owner_id", c.User.ID),
	orbit.Eq("published", true),
)
```

## Create rules

A create rule returns a `bool`, because there is no existing record to filter:

```go
app.CreateRule("posts", func(c *orbit.Ctx) bool { return c.User != nil })
```

## Ctx

Rules and hooks receive an `*orbit.Ctx`:

- `c.User`: `*orbit.User` with `ID`, `Email` and `Role`, or nil for anonymous requests.
- `c.Request`: the `*http.Request`.
- `c.DB`: database access, see [custom routes and database access](/orbit/guides/custom-routes/).

## Validation

Rules and hooks that name an unknown collection make startup fail. `users` counts as known.
