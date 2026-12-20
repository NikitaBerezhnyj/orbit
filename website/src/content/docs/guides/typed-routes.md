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

Problems with a route, such as a missing `path` field or an unsupported type, are reported when the app starts.

## Upload

A field of type `orbit.Upload` with a `form` tag makes the route read `multipart/form-data`. Other fields tagged `form` are its text parts. `Upload` has `Name`, `Size`, `Type` (detected from the content) and `Open()`. A missing part leaves a zero `Upload` whose `Open()` fails, so the handler decides whether the file is required. The body is limited to 32 MiB. Mixing `json` and `form` fields in one input is a startup error.

```go
type importIn struct {
	File orbit.Upload `form:"file"`
}
type importOut struct {
	Created int `json:"created"`
}

orbit.Route(app, "POST /api/posts/import", func(c *orbit.Ctx, in importIn) (importOut, error) {
	f, err := in.File.Open()
	if err != nil {
		return importOut{}, orbit.ValidationError{"file": "required"}
	}
	defer f.Close()
	// read f ...
	return importOut{}, nil
}, orbit.RequireAuth())
```

## Download

Returning `orbit.Download` as the output sends the bytes as they are, with `Content-Type`, `Content-Disposition: attachment` and `nosniff`. `Reader` is closed afterwards when it is an `io.Closer`. It works with any method, and an error returned by the handler still produces a normal error response.

```go
orbit.Route(app, "GET /api/posts/export", func(c *orbit.Ctx, _ struct{}) (orbit.Download, error) {
	return orbit.Download{Name: "posts.csv", ContentType: "text/csv", Reader: csvReader}, nil
}, orbit.RequireAuth())
```

`examples/blog` has a complete CSV export and import.
