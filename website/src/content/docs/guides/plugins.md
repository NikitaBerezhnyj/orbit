---
title: Plugins
description: Extend an app with compile-time plugins.
sidebar:
  order: 16
---

A plugin is a Go value with one method. It uses the public API of `orbit.App`: collections, rules, hooks, routes and `app.Storage`.

```go
type Plugin interface {
	Install(*orbit.App) error
}
```

Register it with `app.Use`:

```go
app.Use(s3.New(s3.Config{ /* ... */ }))
```

Plugins are installed in order when the app starts, before the schema is synced, so a collection declared by a plugin is migrated with yours. An error from `Install` stops startup. Using two plugins of the same Go type is a startup error. `Use` called after startup has begun is ignored.

There is no `init()` registration and no global state: a plugin only exists when your `main.go` imports and registers it. Plugins that ship with Orbit live in `plugins/<name>` of the same module and cost nothing unless imported. The first one is [S3 storage](/orbit/guides/s3/).

A plugin of your own:

```go
type audit struct{}

func (audit) Install(app *orbit.App) error {
	app.HandleFunc("GET /api/audit/ping", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	})
	return nil
}

app.Use(audit{})
```
