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

## Limits

There are no joins and no `expand` yet, and rule filters do not follow relations. Fetch related records with a second request or filter by the id field: `?owner_id=abc`.
