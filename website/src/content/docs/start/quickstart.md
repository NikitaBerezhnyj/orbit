---
title: Quickstart
description: Create a project, run it in dev mode and add your first collection.
sidebar:
  order: 2
---

You need Go 1.25 or newer.

## Install the CLI

```sh
go install github.com/NikitaBerezhnyj/orbit/cmd/orbit@latest
```

## Create a project

```sh
orbit init example.com/myapp myapp
cd myapp
```

`orbit init <module> [dir]` creates `go.mod`, `main.go`, a `.env` with a generated `JWT_SECRET`, `.env.example`, `.gitignore`, a `Dockerfile` and a `docker-compose.yaml`. Never commit `.env`.

## Run in dev mode

```sh
orbit dev
```

Dev mode watches `.go` files, `go.mod` and `.env`, rebuilds on change and restarts your project. If a build fails, the compiler output is printed and the previous process keeps running. The server listens on `http://localhost:8080`; check it with `GET /health`.

## The first collection

The generated `main.go` already declares a `posts` collection:

```go
package main

import (
	"log"

	"github.com/NikitaBerezhnyj/orbit"
)

func main() {
	app, err := orbit.New()
	if err != nil {
		log.Fatal(err)
	}

	admin, user := orbit.Role("admin"), orbit.Role("user")
	app.Roles(admin, user)
	app.DefaultRole(user)

	app.Collection("posts", orbit.Fields{
		"title":    orbit.String().Required(),
		"body":     orbit.String(),
		"owner_id": orbit.Relation("users").Required().OnDelete(orbit.Cascade),
	})
	app.ReadRule("posts", func(c *orbit.Ctx) orbit.Filter { return orbit.Allow() })
	app.CreateRule("posts", func(c *orbit.Ctx) bool { return c.User != nil })
	app.UpdateRule("posts", func(c *orbit.Ctx) orbit.Filter {
		if c.User == nil {
			return nil
		}
		return orbit.Eq("owner_id", c.User.ID)
	})
	app.DeleteRule("posts", func(c *orbit.Ctx) orbit.Filter {
		if c.User == nil {
			return nil
		}
		return orbit.Eq("owner_id", c.User.ID)
	})
	app.BeforeCreate("posts", func(c *orbit.Ctx, r *orbit.Record) error {
		r.Set("owner_id", c.User.ID)
		return nil
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
```

Edit a field, save, and dev mode applies safe schema changes on restart.

## Try the API

Register, which also signs you in, then create and list posts:

```sh
curl -X POST localhost:8080/api/auth/register \
  -H 'Content-Type: application/json' \
  -d '{"email":"me@example.com","password":"correct horse battery"}'

curl -X POST localhost:8080/api/collections/posts/records \
  -H 'Authorization: Bearer <access_token>' \
  -H 'Content-Type: application/json' \
  -d '{"title":"Hello"}'

curl localhost:8080/api/collections/posts/records
```

The list answers `{"items": [...], "total": N}`. The server sets `owner_id` in a hook, so the client does not send it.

## Next

- [Collections and fields](/orbit/guides/collections/)
- [Rules and filters](/orbit/guides/rules/)
- [Mail templates and SendMail](/orbit/guides/mail-templates/)
- [Going to production](/orbit/guides/production/)
