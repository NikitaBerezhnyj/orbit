---
title: Relations
description: Link collections with real foreign keys.
sidebar:
  order: 2
---

`orbit.Relation` declares a field that holds the id of a record in another collection. It is backed by a real `FOREIGN KEY` on both databases.

```go
app.Collection("posts", orbit.Fields{
	"title":    orbit.String().Required(),
	"owner_id": orbit.Relation("users").Required().OnDelete(orbit.Cascade),
})
```

The value in JSON is the referenced record's id, a string. `Required()` works like on other fields.

## On delete

`OnDelete` decides what happens to a record when the record it points to is deleted:

| Value            | Effect                                                    |
| ---------------- | --------------------------------------------------------- |
| `orbit.Restrict` | the delete is refused (the default)                       |
| `orbit.Cascade`  | the pointing records are deleted too                      |
| `orbit.SetNull`  | the field becomes null; do not combine it with `Required()` |

## Errors

- Creating or updating a record that points to a missing record answers 400.
- Deleting a record that a `Restrict` relation still points to answers 409.

## Order and cycles

Orbit creates collections in dependency order. A cycle between collections panics in `Collection` on the declaration that closes it; a collection referencing itself is allowed. A relation to an unknown collection is reported when the schema is synced. `users` can be a target, and `users.role_id` is itself a foreign key to the roles table.

## Expand

Add `expand` to a list or a single-record request to get the referenced records next to the ids. Several relation fields are separated by commas.

```
GET /api/collections/posts/records?expand=owner_id
```

```json
{
  "id": "p1",
  "title": "Hello",
  "owner_id": "u1",
  "expand": { "owner_id": { "id": "u1", "email": "ann@example.com" } }
}
```

- The id in `owner_id` is unchanged; the record is added under `expand`.
- Expansion goes one level deep.
- An unknown field or a field that is not a relation answers 400.
- The read rule of the target collection is applied to each expanded record. A hidden or missing target leaves its key out without an error. `users` has no read rule until you declare one, so declare it to expand to users, as `examples/blog` does for signed-in users.
- Password fields are never returned.
- Reverse relations, such as the posts of a user, are not supported.

## Filters across relations

A field path with a dot follows relations. It works in rules and in the query string, at most two hops deep:

```go
app.ReadRule("posts", func(*orbit.Ctx) orbit.Filter {
	return orbit.Eq("owner_id.verified", true)
})
```

```
GET /api/collections/posts/records?owner_id.role_id=admin
```

Every segment is checked against the schema and values are bound as parameters. The target's own read rule does not apply to a filter path. A record whose relation is null never matches, not even with `Ne`. `sort` and `expand` do not take paths.
