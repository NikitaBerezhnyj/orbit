---
title: Typed records
description: Read and write collections through Go structs.
sidebar:
  order: 13
---

`orbit.Typed` gives a typed view of a collection that you declared with the builder. The builder stays the source of the schema; the struct is how your Go code sees a record.

```go
type Post struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Body    string `json:"body"`
	OwnerID string `json:"owner_id"`
}

posts := orbit.Typed[Post](app, "posts")
```

Struct fields map to collection fields by an `orbit:"name"` tag, or else by the snake_case of the field name (`OwnerID` is `owner_id`). A field the collection does not have, or one of the wrong type, stops startup with an error. A view used before the app has started returns an error.

## Operations

All operations take the `*orbit.Ctx` and use `c.DB` (an `orbit.DB`), so inside a hook they join its transaction. They validate input like the REST API but skip rules and hooks, like `c.DB`.

```go
p, err := posts.Get(c, id)
list, err := posts.List(c, orbit.Query{Filter: orbit.Eq("owner_id", c.User.ID), Limit: 10})
err = posts.Create(c, &Post{Title: "Hello", OwnerID: c.User.ID})
err = posts.Update(c, id, &post)
err = posts.Delete(c, id)
```

- `Get` and `Delete` return `orbit.ErrNotFound` for a missing record.
- `Query` names collection fields, not struct fields. A zero `Limit` means no limit.
- `Create` and `Update` fill the struct with the stored record (id, timestamps, defaults). `Update` writes every field of the struct, so load the record first. An empty password field is left unchanged.

## Typed hooks

```go
posts.BeforeCreate(func(c *orbit.Ctx, p *Post) error {
	p.OwnerID = c.User.ID
	return nil
})
```

`BeforeCreate`, `AfterCreate`, `BeforeUpdate`, `AfterUpdate`, `BeforeDelete` and `AfterDelete` work like [hooks](/orbit/guides/hooks/). In a before-hook the struct holds the stored record, with id, timestamps and hashed passwords; changes you make to it are stored. After-hook errors are logged.
