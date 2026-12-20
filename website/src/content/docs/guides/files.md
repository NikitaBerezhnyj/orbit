---
title: File fields and storage
description: Upload files into records and keep them on disk.
sidebar:
  order: 17
---

## File fields

`orbit.File()` declares a field that holds one uploaded file:

```go
app.Collection("posts", orbit.Fields{
	"title": orbit.String().Required(),
	"cover": orbit.File().MaxSize(2 << 20).Types("image/png", "image/jpeg"),
})
```

| Method          | Meaning |
| --------------- | ------- |
| `Required()`    | the record must have a file |
| `MaxSize(n)`    | largest file in bytes; without it the limit is 10 MiB |
| `Types(...)`    | allowed content types, checked against the detected type, not the client's header |

User fields can be files too: `app.UserFields(orbit.Fields{"avatar": orbit.File()})`, as in `examples/blog`.

A file cannot travel in JSON. Send `multipart/form-data` on create and on `PATCH`, with text fields as form values:

```sh
curl -X POST http://localhost:8080/api/posts \
  -H "Authorization: Bearer $TOKEN" \
  -F title="Hello" -F cover=@cover.png
```

The record shows the file as `{"name", "size", "type", "url"}`; the storage key is never exposed. A file that is too large, of a wrong type or missing while required answers 400, and so does a file sent to a collection without a file field. File fields cannot be used in filters or `sort`.

Replacing a file or deleting its record deletes the old file after the commit. A failed deletion is logged and not retried, and files left behind by a relation cascade are not swept.

## Serving files

`url` points to `GET /api/files/{collection}/{id}/{field}`. It answers under the record's read rule, so a hidden record is 404. Responses carry `X-Content-Type-Options: nosniff` and `Content-Disposition: attachment`. With `?inline=1` a file is shown in the browser unless its type is HTML or SVG.

## Storage

Files go to the local disk under `STORAGE_PATH` (default `./orbit-files`), see [Configuration](/orbit/reference/configuration/). Keys look like `<collection>/<id>/<random>-<name>`.

`orbit.Storage` has three methods, `Put`, `Get` and `Delete`. Replace the default before the app starts with `app.Storage(s)` or a plugin such as [S3](/orbit/guides/s3/). Custom handlers and hooks reach the same store through `c.Storage`:

```go
err := c.Storage.Put(c.Request.Context(), "exports/report.txt", strings.NewReader("hello"), "text/plain")
```

`Get` and `Delete` of a missing key return `orbit.ErrFileNotFound`. Local disk ignores the content type. Back up the storage directory together with the database; see [Deployment](/orbit/guides/deployment/).
