# Orbit

<p align="center">
  <img src="./assets/icon/icon.png" alt="Orbit logo" width="200"/>
</p>

Orbit is a library plus a CLI for building a backend as one Go program. You declare collections, rules and hooks in Go; Orbit provides the HTTP API, storage, auth, migrations and a dev mode. Your project compiles into a single binary that you fully control: one process, no cloud provider, no admin UI, no hidden settings.

Orbit is a library and not a prebuilt server, because rules, hooks and schemas are Go code and Go cannot safely load user code into a running binary ([ADR 0001](docs/adr/0001-library-not-runtime.md)). The `orbit` CLI builds your project, runs it and restarts it on change.

User documentation lives on the website: https://nikitaberezhnyj.github.io/orbit. This file is for people who want to work on Orbit itself.

## Features

- HTTP API generated from collections: list, get, create, update and delete with pagination, sorting and validation.
- Rules that return filters, applied to every query, so access control lives in one place ([ADR 0002](docs/adr/0002-rules-return-filters.md)).
- Hooks before and after create, update and delete.
- Email and password auth with JWT access tokens, rotating refresh tokens and typed roles.
- Password reset and email verification through a replaceable mailer, plus rate limit groups, optional CORS, account management (change password and email, delete account) and `/health` and `/ready` probes.
- SQLite and PostgreSQL behind one `DB_URL` setting, with relations backed by foreign keys.
- Relations with `expand` and filters across relations, roles with permissions, and typed records over Go structs.
- Typed routes, a generated OpenAPI specification with Swagger UI, and `orbit transfer` to move data between SQLite and PostgreSQL.
- File fields with local disk or S3 storage, `Upload` and `Download` in typed routes, and compile-time plugins.
- Social login as a plugin: Google, GitHub, Microsoft, GitLab, Discord, Apple and custom providers, with PKCE, linking by verified email and `OnLogin`.
- Realtime subscriptions over SSE that respect read rules.
- Migrations from code; destructive changes need confirmation.
- Dev mode that rebuilds and restarts your project when files change.

## Compatibility

Orbit follows semantic versioning. The public API is package `orbit` and the packages under `plugins/`; `internal/` is not covered. Types such as `Field` are aliases of internal types and show all their exported methods, but only the methods the documentation describes are part of the promise. While the version is 0.x the API may still change between minor versions.

## Technologies Used

- [Go](https://go.dev/) 1.25, standard `net/http` and `database/sql`, no CGO.
- [modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite) and [pgx](https://github.com/jackc/pgx) for SQLite and PostgreSQL.
- [golang-jwt](https://github.com/golang-jwt/jwt) and `golang.org/x/crypto` (argon2id) for auth.
- [fsnotify](https://github.com/fsnotify/fsnotify) for dev mode.
- [Astro Starlight](https://starlight.astro.build/) for the documentation site, GitHub Actions for CI, releases and Pages.

## Getting Started

To get started with Orbit development, follow these steps:

1. Install Go 1.25 or newer. Install Node.js 22 only if you work on the website, and Docker only if you want to run the PostgreSQL tests.

2. Clone the repository:

```bash
git clone https://github.com/NikitaBerezhnyj/orbit.git
cd orbit
```

3. Build and run the tests:

```bash
go build ./... && go vet ./... && go test ./...
```

4. Optional: run the PostgreSQL tests. Without the variable they are skipped.

```bash
docker run --rm -d --name orbit-pg -p 5432:5432 -e POSTGRES_PASSWORD=orbit -e POSTGRES_DB=orbit_test postgres:16-alpine
export ORBIT_TEST_PG_URL="postgres://postgres:orbit@localhost:5432/orbit_test?sslmode=disable"
go test ./...
```

5. Optional: build the website.

```bash
npm --prefix website install
npm --prefix website run dev
```

Project layout:

| Path             | What it holds                                                                            |
| ---------------- | ---------------------------------------------------------------------------------------- |
| `/`              | the public API, package `orbit`                                                          |
| `cmd/orbit/`     | the CLI                                                                                  |
| `internal/`      | store and dialects, schema and migrations, auth, mail, rate limiting, REST API, storage, realtime, OpenAPI, dev mode |
| `plugins/`       | first-party plugins, such as `plugins/s3`                                                |
| `examples/blog/` | a complete example project, also used by the tests                                       |
| `website/`       | the documentation site                                                                   |
| `docs/`          | spec, plan, roadmap, glossary and architecture decisions                                 |

Start with [docs/SPEC.md](docs/SPEC.md), [docs/GLOSSARY.md](docs/GLOSSARY.md) and [docs/adr/](docs/adr/). Planned work is in [docs/ROADMAP.md](docs/ROADMAP.md). The version is in [`VERSION`](VERSION): changing it on `main` publishes a release.

## Usage

Once Orbit builds, you can try it on a new project:

1. Install the CLI from your checkout:

```bash
go install ./cmd/orbit
```

2. Scaffold a project and start it in dev mode:

```bash
orbit init example.com/myapp myapp
cd myapp
orbit dev
```

3. Open `http://localhost:8080/health`, then follow the [quickstart](https://nikitaberezhnyj.github.io/orbit/start/quickstart/) to add collections, rules and hooks.

For the CLI commands, configuration and guides, see the [documentation](https://nikitaberezhnyj.github.io/orbit). A full working project is in [`examples/blog`](examples/blog).

## License & Community Guidelines

- [License](LICENSE) — project license (MIT).
- [Code of Conduct](CODE_OF_CONDUCT.md) — expected behavior for contributors.
- [Contributing Guide](CONTRIBUTING.md) — how to help the project.
- [Security Policy](SECURITY.md) — reporting security issues.
