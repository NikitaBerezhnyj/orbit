<p align="center">
  <img src="./assets/icon/icon.png" alt="Orbit logo" width="200"/>
</p>

# Orbit

Orbit is a self-hosted backend platform for Go. You write a small Go program that declares collections, rules and hooks. Orbit provides the HTTP API, SQLite or PostgreSQL storage, relations, auth with password reset and email verification, rate limiting, migrations and hot reload.

## How it works

Orbit is a library plus a CLI, not a prebuilt server. Rules, hooks and schemas are Go code, and Go cannot safely load user code into a running binary. So your project imports Orbit and compiles into its own single binary. The `orbit` CLI builds it, runs it and restarts it on change in dev mode. See [ADR 0001](docs/adr/0001-library-not-runtime.md).

- Pure Go, no CGO (SQLite through `modernc.org/sqlite`, PostgreSQL through pgx).
- Rules return filters that are applied to every query, so access control lives in one place.
- Roles are typed and declared in code.
- Schema changes are applied by migrations; destructive ones need confirmation.

## Example

From [`examples/blog`](examples/blog): users with roles, and posts that everyone can read but only the owner or an admin can change.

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

	ownerOrAdmin := func(c *orbit.Ctx) orbit.Filter {
		switch {
		case c.User == nil:
			return nil
		case c.User.Role == admin:
			return orbit.Allow()
		}
		return orbit.Eq("owner_id", c.User.ID)
	}

	app.Read("posts", func(*orbit.Ctx) orbit.Filter { return orbit.Allow() })
	app.Create("posts", func(c *orbit.Ctx) bool { return c.User != nil })
	app.Update("posts", ownerOrAdmin)
	app.Delete("posts", ownerOrAdmin)

	app.BeforeCreate("posts", func(c *orbit.Ctx, r *orbit.Record) error {
		r.Set("owner_id", c.User.ID)
		return nil
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
```

## Install and quickstart

Requires Go 1.25 or newer.

```sh
go install github.com/NikitaBerezhnyj/orbit/cmd/orbit@latest

orbit init example.com/myapp myapp
cd myapp
orbit dev
```

Configuration comes from the environment (see `.env.example` in the generated project): `PORT`, `DB_URL` (`sqlite:./orbit.db` or `postgres://...`), `JWT_SECRET` (at least 32 characters), `ENV`, `APP_URL`, `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASS`, `SMTP_FROM` and `TRUST_PROXY`. See the [configuration reference](https://nikitaberezhnyj.github.io/orbit/reference/configuration/).

| Command | What it does |
| --- | --- |
| `orbit init <module> [dir]` | scaffold a new project |
| `orbit dev` | rebuild and restart the project on change |
| `orbit start` | build and run the project |
| `orbit migrate [flags]` | build the project and run its migrations |

## Links

- Documentation: https://nikitaberezhnyj.github.io/orbit
- [Contributing](CONTRIBUTING.md)
- [Security policy](SECURITY.md)

## License

[MIT](LICENSE)
