---
title: Custom routes and database access
description: Add your own HTTP handlers and query the database.
sidebar:
  order: 6
---

## Routes

`Handle` and `HandleFunc` register a plain `net/http` handler. Patterns use the Go 1.22 method syntax.

```go
app.HandleFunc("GET /api/stats", func(w http.ResponseWriter, r *http.Request) {
	c := orbit.CtxFrom(r)
	if c.User == nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	n, err := c.DB.Count(r.Context(), "posts", orbit.Eq("owner_id", c.User.ID))
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(map[string]int64{"posts": n})
})
```

`orbit.CtxFrom(r)` returns the current `*orbit.Ctx`. Orbit resolves the token but does not enforce it: your handler decides who may do what. A request with an invalid token still answers 401 before reaching your handler.

## Typed routes

For handlers that read input and return JSON, see [typed routes](/orbit/guides/typed-routes/). A plain handler is not in the OpenAPI specification unless you pass a `Doc`, see [OpenAPI](/orbit/guides/openapi/).

## Database access

`c.DB` is an `orbit.DB`, a query builder with parameterised SQL. It has only the methods below; connection management and schema changes belong to Orbit.

- `Select(ctx, table, orbit.Query{...})`, `Count(ctx, table, filter)`
- `Insert(ctx, table, record)`, `Update(ctx, table, filter, record)`, `Delete(ctx, table, filter)`
- `Exec(ctx, sql, args...)` and `Rows(ctx, sql, args...)` for raw SQL with placeholders
- `Tx(ctx, func(orbit.DB) error)` for transactions; inside a hook it joins the hook's transaction
- `Raw()` returns the underlying `*sql.DB`

Always pass values as arguments, never build SQL by concatenating input.

Inside a hook, `c.DB` is bound to the write transaction. Do not use `Raw()` there: it uses the pool and can block.
