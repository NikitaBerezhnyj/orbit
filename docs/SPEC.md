# Orbit

## Goal
Orbit is a self-hosted backend platform for Go developers: a library plus a CLI. The developer writes a small Go program (a **Project**) that declares collections, rules, hooks and roles. Orbit supplies the HTTP API, SQLite storage, migrations, email/password auth with JWT, and a dev mode that rebuilds and restarts on change. The result is one process and one static binary that the developer fully controls.

Audience: solo developers, startups, pet projects, internal services. It is a public open-source project (MIT), so the public Go API must stay small and stable from v0.1.

"Finished" for this round (v0.1): the owner can build a real small app on Orbit in a few evenings: declare collections, get a working authenticated REST API with rules and hooks, change code and see it reload, deploy one binary or a Docker image, and read the documentation on a GitHub Pages site. Later versions are in docs/ROADMAP.md.

Round v0.3 (developer experience): relation-aware queries (`expand` and filters across relations), role permissions, typed records, a generated OpenAPI specification with Swagger UI, and a tool that copies data between SQLite and PostgreSQL. The public API may still change freely; compatibility promises start at v1.0.

Round v0.2 (production readiness): PostgreSQL next to SQLite, relations between collections, a mailer with password reset and email verification, and rate limiting on auth endpoints. v0.1 is released; nobody depends on the API yet, so v0.2 may change the public API and configuration freely (for example `DB_PATH` is removed). Compatibility promises start at v1.0.

## Product shape
Orbit is a library, not a prebuilt server (docs/adr/0001). A Project looks like:

```go
func main() {
    app := orbit.New()
    admin, user := orbit.Role("admin"), orbit.Role("user")
    app.Roles(admin, user)
    app.DefaultRole(user)

    app.Collection("posts", orbit.Fields{
        "title":    orbit.String().Required(),
        "body":     orbit.String(),
        "owner_id": orbit.String().Required(),
    })
    app.Read("posts", func(c *orbit.Ctx) orbit.Filter { return orbit.Allow() })
    app.Update("posts", func(c *orbit.Ctx) orbit.Filter { return orbit.Eq("owner_id", c.User.ID) })
    app.BeforeCreate("posts", func(c *orbit.Ctx, r *orbit.Record) error { r.Set("owner_id", c.User.ID); return nil })
    app.Run()
}
```

The exact signatures are decided while implementing; the shape (builder schema, `Record` with typed getters, rules returning `Filter`, hooks receiving `*Record`, `Ctx` with `User`) is fixed. Relations between collections are out of v0.1, so `owner_id` is a plain field holding a user id.

`app.Run()` reads `os.Args` and supports `serve` (default) and `migrate`. The `orbit` CLI builds the Project and calls its binary: `orbit dev`, `orbit start`, `orbit migrate`, `orbit init`.

## Features (v0.1)
- **App and config**: `orbit.New()` loads `.env` and environment: `PORT` (default 8080), `DB_URL` (default `sqlite:./orbit.db`; see v0.2 for the format), `JWT_SECRET` (required), `ENV` (`development` or `production`). Graceful shutdown on SIGINT/SIGTERM. `GET /health` returns 200.
- **Storage**: SQLite through `modernc.org/sqlite` (no CGO). Internal query builder with parameterised SQL and a `Filter` type.
- **Collections and fields**: builder API; field types string, int, float, bool, time, password; constraints required, unique, default. Orbit adds `id` (text, generated), `created_at`, `updated_at` to every collection.
- **Migrations**: on `serve` and `migrate`, Orbit diffs the declared schema against the database. Safe changes are applied automatically. A destructive change is never applied silently: `orbit migrate` in an interactive terminal prints the destructive steps and asks to confirm or cancel; `orbit migrate --allow-destructive` applies without asking; with no terminal (CI, Docker) and no flag it exits non-zero with a message naming the flag and never waits for input. `serve` applies only safe changes and refuses to start when destructive changes are pending, pointing to `orbit migrate`.
- **Users and roles**: built-in `users` collection (`email` unique, `password` argon2id hash, role). Developers may add fields to it. Roles are declared in code as typed `orbit.Role` values (docs/adr/0003), stored in a roles table, assigned to users by reference. Using an undeclared role fails at startup. Removing a declared role that users still hold is a destructive change.
- **Auth API**: `POST /api/auth/register`, `/login`, `/refresh`, `/logout`, `GET /api/auth/me`. Short-lived JWT access token plus rotating refresh token stored hashed in the database; reuse of a rotated refresh token revokes the session. Login errors do not reveal whether an email exists. New users get the default role; a client can never choose its own role at registration.
- **Rules** (docs/adr/0002): per collection and operation (read, create, update, delete). Read, update and delete rules return a `Filter` that Orbit ANDs into the SQL, so lists only contain permitted records. A create rule returns allow or deny. Default is deny when no rule is declared. `Allow()` and `Deny()` shortcuts exist; `Filter` supports `Eq`, `Ne`, `In`, `And`, `Or` and comparison operators over fields.
- **Auto CRUD**: for each collection, `GET/POST /api/collections/{name}/records`, `GET/PATCH/DELETE /api/collections/{name}/records/{id}`. List supports `limit`, `offset`, `sort`, and simple equality filters from the query string, always combined with the rule filter. Validation follows the schema; errors are JSON `{"error": "..."}` with proper status codes (400 validation, 401 unauthenticated, 403 denied, 404 missing, 409 unique violation). A record the rule hides returns 404, not 403.
- **Hooks**: BeforeCreate, AfterCreate, BeforeUpdate, AfterUpdate, BeforeDelete, AfterDelete per collection. A before-hook may mutate the record or return an error that aborts the operation with 400. An error in an after-hook is logged and does not undo the operation.
- **Custom routes**: `app.Handle("GET /api/x", handler)` registers a plain `net/http` handler; `orbit.CtxFrom(r)` gives the current user and database access.
- **CLI**: `orbit init <module>` scaffolds a Project (go.mod, main.go, `.env` with a generated `JWT_SECRET`, `.env.example`, `.gitignore`); `orbit start` builds and runs; `orbit migrate`; `orbit dev` watches `.go` files recursively, debounces, rebuilds, restarts the Project's process, and on a build error prints it and keeps the previous process running.
- **Deployment**: single binary; `orbit init` also scaffolds a Dockerfile (multi-stage, CGO off, alpine runtime) and a `docker-compose.yaml` with a volume for the SQLite file into the Project. The Orbit repository itself ships no Docker files.
- **Documentation site**: Astro (Starlight) in `website/`, deployed to GitHub Pages; covers quickstart, collections, auth, rules, hooks, migrations, CLI, deployment, roadmap.
- **CI/CD**: one workflow checks, builds and publishes CLI binaries to GitHub Releases on a version tag; another deploys the website to GitHub Pages.

## Features (v0.2)
- **One database setting**: `DB_URL` is the only database setting; its scheme declares the driver, nothing is guessed from the shape of a path. `sqlite:./orbit.db`, `sqlite::memory:` select SQLite; `postgres://...` or `postgresql://...` select PostgreSQL. Any other value, or a bare path without a scheme, is a startup error naming the accepted forms. Default `sqlite:./orbit.db`. `DB_PATH` is removed.
- **Dialects** (docs/adr/0005): the store holds a `Dialect` that hides placeholders, column types, schema introspection, `ALTER` strategy and constraint-error recognition. Everything above the store (filters, rules, CRUD, hooks, auth, migration diffing and its destructive-change protection) is the same for both databases. On PostgreSQL migrations use native `ALTER TABLE`; on SQLite they keep rebuilding the table. Time values stay RFC3339 UTC text in both databases. `Ctx.DB.Raw()` is the plain `*sql.DB`, so raw SQL follows the active database's syntax (`?` for SQLite, `$1` for PostgreSQL). No tool moves data between the two databases.
- **Relations**: `orbit.Relation("users")` field type with `.OnDelete(orbit.Cascade | orbit.SetNull | orbit.Restrict)`, `Restrict` by default, `.Required()` like other fields. The value is the referenced record's id, backed by a real `FOREIGN KEY` on both databases. Referencing a missing record returns 400; deleting a record that a `Restrict` relation still points to returns 409. Migrations create collections in dependency order and reject cycles other than self-references. `users.role_id` becomes a real foreign key to the roles table. There are no joins and no `expand` in v0.2.
- **Mailer** (`orbit.Mailer`, `Send(ctx, Message) error`): default SMTP over `net/smtp` with STARTTLS from `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASS`, `SMTP_FROM`; replaceable with `app.Mailer(m)`. With `ENV=development` and no SMTP configured, messages are printed to the log. In production without SMTP, mail endpoints answer 404 and startup logs a warning.
- **Password reset**: `POST /api/auth/forgot-password` always answers 200 and never reveals whether the email exists; `POST /api/auth/reset-password` takes the token and a new password. Tokens are 32 random bytes, stored hashed, single-use, valid for 1 hour; a successful reset revokes every session of the user.
- **Email verification**: `users.verified` (bool, false at registration), `POST /api/auth/request-verification` and `POST /api/auth/verify`; a verification mail is sent at registration when mail is available; tokens valid 24 hours. Login does not require verification; rules read `ctx.User.Verified`.
- **Rate limiting**: in-memory token bucket per client IP and route for `/api/auth/*` only, default 10 requests per minute, `app.RateLimit(n, per)` to change it, answers 429 with `Retry-After`. `TRUST_PROXY=true` makes the client IP come from `X-Forwarded-For`. Stale buckets are dropped so memory stays bounded.
- **Deployment**: the scaffolded `docker-compose.yaml` gains a `postgres` profile; CI runs the test suites against a PostgreSQL service container.
- **Documentation and release**: website pages for all of the above, then `VERSION` becomes `0.2.0`.

## Features (v0.3)
- **`expand`**: `GET .../records?expand=owner_id,team_id` (list and single record) adds `"expand": {"owner_id": {...}}` next to the unchanged id. One level, several relation fields separated by commas, an unknown or non-relation field is 400. The target collection's read rule is applied to each expanded record; a hidden or missing target leaves that key out without an error. Password fields are stripped as everywhere. Reverse relations (the posts of a user) are not part of v0.3.
- **Filters across relations**: a field path with a dot, `orbit.Eq("owner_id.verified", true)` in rules and `?owner_id.role_id=admin` in the query string, compiled to a parameterised `EXISTS` subquery. At most two hops. Every segment is validated against the schema (relation fields, then a field of the target collection); a path is never interpolated from input. The target's own read rule does not apply to a filter path.
- **Permissions** (docs/adr/0007): `orbit.Permission("posts.publish")`, `role.Grant(p, ...)`, `c.User.Can(p)` in rules, hooks and custom routes. Declared in code only, kept in memory, no table and no migration. Granting an undeclared permission, or a permission to an undeclared role, fails at startup.
- **Typed records** (docs/adr/0006): `orbit.Typed[Post](app, "posts")` returns a typed view of an existing collection with `Get`, `List`, `Create`, `Update`, `Delete` and typed hooks `BeforeCreate(func(*Ctx, *Post) error)` and the other five. Struct fields map to collection fields through `orbit:"name"` tags, otherwise the snake_case of the field name. The collection stays declared with the builder; a struct that does not match the declared fields (missing or wrongly typed field) is a startup error. The `*Record` API stays.
- **Typed routes**: `orbit.Route[In, Out](app, "POST /api/posts/{id}/publish", func(c *orbit.Ctx, in In) (Out, error), opts...)`, a package function because methods cannot have type parameters. `In` fields are filled from the JSON body (`json:`), the path (`path:`), the query string (`query:`) and headers (`header:`); `Out` is written as JSON. Errors map to statuses: `orbit.ErrNotFound` 404, `orbit.ErrForbidden` 403, `orbit.ErrUnauthorized` 401, a validation error 400, anything else 500 with a generic message. Options: `orbit.Summary(text)` and `orbit.RequireAuth()` (answers 401 for anonymous callers and marks the route as secured in the specification). Two special types: `orbit.Raw[T]` as the body field gives both the unread bytes (`.Bytes`, for signature checks) and the decoded value (`.Value`); returning `orbit.Redirect(url)` answers 302. File upload (`orbit.File`) and file or stream responses (`orbit.Download`) are deferred to v0.4 together with webhooks (docs/ROADMAP.md); until then such routes use `app.Handle` with `orbit.Doc`.
- **OpenAPI**: `GET /api/openapi.json` is generated from the declared collections (fields, types, required, relations, `expand`), the auth endpoints and every `Route`, whose schemas come from the Go types of `In` and `Out`; rules are not described. `GET /api/docs` serves Swagger UI with assets from a CDN, so there is no new Go dependency. Both exist by default only with `ENV=development`; `app.OpenAPI(true)` enables them in production and `app.OpenAPI(false)` disables them. A plain `app.Handle(pattern, h)` is not in the specification; `app.Handle(pattern, h, orbit.Doc{...})` adds it, where `Doc` holds `Summary`, the request content type and example value, and responses by status with content type and example value, whose Go types give the JSON schema.
- **Data transfer**: `transfer --to <DB_URL>` in the Project binary, with `orbit transfer` as a proxy. The source is the current `DB_URL`. The target must hold no collections with data (otherwise the command refuses and changes nothing); Orbit applies the schema to the target and copies rows of the built-in `users` and the declared collections in dependency order inside one transaction, then prints row counts per table. Orbit's internal `_orbit_*` tables (sessions, tokens) are not copied; roles come from code.
- **Documentation and release**: website pages for all of the above, then `VERSION` becomes `0.3.0`.

## Out of scope (v0.1 to v0.3)
Reverse relations, realtime (WebSocket/SSE), compile-time plugins, file storage, admin UI, faster hot reload (v1.0), multi-tenancy, sandboxing untrusted code, distributed features, autoscaling. Where each goes is in docs/ROADMAP.md.

## Technical decisions
- Library, not runtime: Go cannot load user code safely at runtime, and "everything is code" means the Project is compiled with Orbit (docs/adr/0001).
- Rules return filters, not booleans, so list endpoints stay correct and paginated (docs/adr/0002).
- Typed roles from the start, because turning `string` into a type later would break every user's code (docs/adr/0003).
- `modernc.org/sqlite`: pure Go keeps one static binary, easy cross-compilation and a CGO-free Docker build (docs/adr/0004).
- Two databases through a small `Dialect` interface instead of an ORM or a migration library; one extra dependency, the pure-Go driver `github.com/jackc/pgx/v5/stdlib` (docs/adr/0005).
- HTTP on `net/http` only; JWT with `golang-jwt/jwt/v5`; passwords with argon2id from `golang.org/x/crypto`.
- Public API lives only in the root package `orbit`; everything else is under `internal/`.
- Config comes from environment and `.env`; schema, rules and hooks come from code.
- Releases: the version lives in the root `VERSION` file (`X.Y.Z`). A push to `main` whose version has no GitHub Release yet builds `orbit` CLI binaries for linux, darwin and windows (amd64, arm64) with plain `go build` (pure Go, no GoReleaser) and creates the release, which also creates the git tag `vX.Y.Z` that Go module users fetch. To release, bump `VERSION` and merge to `main`.
- Typed records and permissions add no storage: structs map onto the builder schema, permissions live in code (docs/adr/0006, 0007).
- Website: Astro Starlight, `site` and `base` set for `https://nikitaberezhnyj.github.io/orbit`.

## Current state
v0.1, v0.2 and v0.3 are released (tags v0.1.0, v0.2.0, v0.3.0): library, CLI, dev mode, SQLite, auth, rules, CRUD, hooks, example project, Astro website and release workflows all work, plus everything described under v0.2: PostgreSQL, relations, mailer with password reset and email verification, rate limiting; and under v0.3: `expand` and relation-aware filters, role permissions, typed records, generated OpenAPI with Swagger UI, the `transfer` command.
