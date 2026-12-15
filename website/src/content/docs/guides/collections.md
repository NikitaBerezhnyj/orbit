---
title: Collections and fields
description: Declare the data model with the builder API.
sidebar:
  order: 1
---

A collection is a named set of records with a fixed schema. It is stored as one SQL table and exposed as REST resources.

```go
app.Collection("posts", orbit.Fields{
	"title":    orbit.String().Required(),
	"body":     orbit.String(),
	"owner_id": orbit.String().Required(),
})
```

`Collection` panics on an invalid or duplicate declaration, like `http.ServeMux` does for a bad pattern. The name `users` is reserved: extend it with `UserFields` (see [Users, roles and auth](/orbit/guides/auth/)).

## Field types

| Constructor        | Go value          | Notes                          |
| ------------------ | ----------------- | ------------------------------ |
| `orbit.String()`   | `string`          |                                |
| `orbit.Int()`      | `int64`           |                                |
| `orbit.Float()`    | `float64`         |                                |
| `orbit.Bool()`     | `bool`            | JSON booleans                  |
| `orbit.Time()`     | `time.Time`       | RFC 3339 strings in JSON       |
| `orbit.Password()` | hashed `string`   | argon2id, never returned by the API |
| `orbit.Relation("name")` | `string` id    | foreign key to another collection, see [Relations](/orbit/guides/relations/) |

## Constraints

- `Required()`: the field must be present.
- `Unique()`: enforced by the table. A violation answers 409.
- `Default(v)`: used when the client omits the field. Defaults are applied by Orbit, not by the SQL schema.

## Generated fields

Every collection gets `id` (text, generated), `created_at` and `updated_at`.

## Records API

For each collection Orbit serves:

| Method and path                                | Purpose            |
| ---------------------------------------------- | ------------------ |
| `GET /api/collections/{name}/records`          | list               |
| `POST /api/collections/{name}/records`         | create             |
| `GET /api/collections/{name}/records/{id}`     | read one           |
| `PATCH /api/collections/{name}/records/{id}`   | update             |
| `DELETE /api/collections/{name}/records/{id}`  | delete             |

List accepts `limit`, `offset` and `sort` (prefix a field with `-` for descending, for example `sort=-created_at`). Any other query key is an equality filter: `?owner_id=abc`. Unknown or password fields answer 400. Every query is combined with the read rule's filter.

Errors are JSON `{"error": "..."}` with status 400 (validation, or a relation to a missing record), 401 (unauthenticated), 403 (denied), 404 (missing or hidden by a rule) or 409 (unique violation, or a delete blocked by a `Restrict` relation).

## Records in code

Hooks receive an `*orbit.Record` with typed getters: `String`, `Int`, `Float`, `Bool` and `Time`, plus `Set(key, value)`.

```go
app.BeforeCreate("posts", func(c *orbit.Ctx, r *orbit.Record) error {
	r.Set("owner_id", c.User.ID)
	return nil
})
```
