---
title: Typed routes
description: Custom routes with typed input and output.
sidebar:
  order: 14
---

`orbit.Route` registers a handler whose input and output are Go types. It is a package function, because methods cannot have type parameters.

```go
type myPostsIn struct {
	Limit int `query:"limit"`
}

orbit.Route(app, "GET /api/my/posts", func(c *orbit.Ctx, in myPostsIn) ([]Post, error) {
	return posts.List(c, orbit.Query{Filter: orbit.Eq("owner_id", c.User.ID), Limit: in.Limit})
}, orbit.Summary("Posts of the signed-in user"), orbit.RequireAuth())
```

The pattern uses the Go 1.22 method syntax. The returned value is written as JSON.

## Input

Fields of the input struct are filled by tag:

| Tag      | Source                |
| -------- | --------------------- |
| `json`   | the JSON body         |
| `path`   | a `{name}` in the pattern |
| `query`  | the query string      |
| `header` | a request header      |

Every `{name}` in the pattern needs a `path` field. Path, query and header fields are strings, numbers or booleans. A field of type `orbit.Raw[T]` is the whole body: `.Bytes` holds the unread bytes (for signature checks) and `.Value` the decoded JSON.

## Errors

| Returned error            | Status |
| ------------------------- | ------ |
| `orbit.ErrUnauthorized`   | 401    |
| `orbit.ErrForbidden`      | 403    |
| `orbit.ErrNotFound`       | 404    |
| `orbit.ValidationError`   | 400    |
| anything else             | 500, with a generic message |

`orbit.Redirect(url)` returned as the error answers 302.

## Options

- `orbit.Summary(text)` sets the description in the [OpenAPI](/orbit/guides/openapi/) specification.
- `orbit.RequireAuth()` answers 401 to anonymous callers and marks the route as secured.

Problems with a route, such as a missing `path` field or an unsupported type, are reported when the app starts. File upload and file downloads are planned for v0.4; until then use `app.Handle` with a `Doc`.
