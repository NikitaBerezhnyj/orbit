---
title: OpenAPI and Swagger UI
description: A generated API specification and an interactive page for it.
sidebar:
  order: 15
---

Orbit generates an OpenAPI document from your code:

- `GET /api/openapi.json` is the specification.
- `GET /api/docs` is a Swagger UI page for it. It loads its assets from a CDN, so the browser needs internet access.

The document lists the collections (fields, types, required, relations, `expand`), the auth endpoints and every [typed route](/orbit/guides/typed-routes/), with schemas taken from the Go types. Collections with [file fields](/orbit/guides/files/) get a `multipart/form-data` body next to the JSON one (files as `binary`), and `GET /api/files/{collection}/{id}/{field}` is listed. `Upload` routes are described as multipart forms and `Download` routes as binary responses. The [account management](/orbit/guides/auth/#account-management) endpoints (`change-password`, `change-email`, `confirm-email-change`, `DELETE /api/auth/me`) and the `/health` and `/ready` probes are listed. The [OAuth](/orbit/guides/oauth/) routes are listed when the plugin is installed. The [realtime](/orbit/guides/realtime/) stream and ticket endpoints are always listed. Rules are not described. The document is built at startup, so routes added after start are not in it.

## When it is on

Both endpoints are on only when `ENV=development`. Change that in code:

```go
app.OpenAPI(true)  // also in production
app.OpenAPI(false) // never
```

## Documenting a raw route

A route registered with `Handle` or `HandleFunc` is not in the specification. Pass an `orbit.Doc` to add it:

```go
type stats struct {
	Posts int64 `json:"posts"`
}

app.HandleFunc("GET /api/stats", statsHandler, orbit.Doc{
	Summary: "Post count",
	Responses: map[int]orbit.DocBody{
		200: {ContentType: "application/json", Example: stats{Posts: 3}},
	},
})
```

`Doc` also has a request body (`Request`, a `*orbit.DocBody`). For JSON, the Go type of `Example` gives the schema. Routes whose pattern has no method are skipped.
