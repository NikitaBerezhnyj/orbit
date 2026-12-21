# TODO

Plan for v0.1 to v0.6. Later versions: docs/ROADMAP.md. Read docs/SPEC.md, docs/GLOSSARY.md and docs/adr/ before starting a task. The check for every Go task is at least `go build ./... && go vet ./... && go test ./...`.

## chore: reset to the library skeleton

- [x] chore: remove the prototype and start a clean module
  - Do: delete `cmd/`, `internal/`, `pkg/`, `docs/docs.go`, `docs/swagger.*`, `test.http`, `Dockerfile`, `docker-compose.yaml`. Keep `docs/*.md`, `docs/adr/`, `assets/`, LICENSE, CONTRIBUTING.md, CODE_OF_CONDUCT.md, SECURITY.md, `.github/`. Add a root `doc.go` with `package orbit`. Reset `go.mod` to `module github.com/NikitaBerezhnyj/orbit`, `go 1.25`, and run `go mod tidy`. Extend `.gitignore` with `.env`, `.vscode`, `*.db`, `*.db-*`, `.orbit/`, `bin/`, `dist/`, `website/node_modules/`, `website/dist/`, `website/.astro/`. Do not read `.env`.
  - Done when: the repository has no prototype code, the module builds.
  - Check: `go build ./... && go vet ./... && go test ./...`

## feat: application core

- [x] feat: add App, configuration and HTTP lifecycle
  - Do: package `orbit` gets `New()`, `App.Handle(pattern, http.Handler or HandlerFunc)`, `App.Handler()`, `App.Run()`. Config comes from `.env` (godotenv) then environment: `PORT` (default 8080), `DB_PATH` (default `./orbit.db`), `JWT_SECRET` (required, min 32 chars, error otherwise), `ENV`. `Run()` dispatches `os.Args[1]` (`serve` is the default); the `migrate` command is added by a later task. Serve with graceful shutdown on SIGINT/SIGTERM, request logging middleware, `GET /health` returning `{"status":"ok"}`. Add `.env.example`.
  - Done when: a test builds an App with a test config and gets 200 from `/health` through `httptest`; missing or short `JWT_SECRET` returns an error.
  - Check: `go build ./... && go vet ./... && go test ./...`

## feat: storage and schema

- [x] feat: add the SQLite store with a query builder and filters
  - Do: `internal/store` opens SQLite with `modernc.org/sqlite` (WAL, foreign keys on, busy timeout). Add `Record` (map with typed getters `String`, `Int`, `Float`, `Bool`, `Time`), a `Filter` tree (`Eq`, `Ne`, `Gt`, `Gte`, `Lt`, `Lte`, `In`, `And`, `Or`, plus match-all and match-none) compiled to parameterised SQL, and Select (filter, sort, limit, offset), Insert, Update, Delete, Count. Identifiers are validated against a strict pattern and never interpolated from input. Re-export `Filter` constructors from package `orbit` (`orbit.Eq`, `orbit.And`, ...).
  - Done when: tests with in-memory SQLite cover every operator, And/Or nesting, sorting, pagination and an injection attempt through a field name and a value.
  - Check: `go test ./internal/store/...`
- [x] feat: add the collection schema builder
  - Do: public `orbit.Fields`, field constructors `String()`, `Int()`, `Float()`, `Bool()`, `Time()`, `Password()` with `.Required()`, `.Unique()`, `.Default(v)`; `App.Collection(name, fields)`. `internal/schema` holds the model, adds `id` (generated text), `created_at`, `updated_at`, validates names, validates and coerces JSON input into a `Record`, and produces `CREATE TABLE` SQL. Password fields store an argon2id hash and are never returned in output.
  - Done when: tests cover required, unique, default, wrong types, unknown fields rejected, and password hashing and omission.
  - Check: `go test ./internal/schema/...`
- [x] feat: add schema migrations with destructive-change protection
  - Do: diff the declared collections against the actual database (`PRAGMA table_info`, index list). Safe changes (new collection, new field, new index) apply automatically on `serve` and `migrate`. Destructive changes (drop collection or field, rename, incompatible type change, unique added to existing data that violates it) are detected and listed, never applied silently. Add the `migrate` command to `App.Run()`: interactive terminal prints the destructive steps and asks confirm/cancel; `--allow-destructive` applies without asking; no terminal and no flag exits non-zero with an error naming the flag and never reads from stdin. `serve` applies safe changes and refuses to start while destructive ones are pending, pointing to `orbit migrate`. Keep a record of applied migrations in an `_orbit_migrations` table. SQLite cannot alter some things in place: rebuild the table (create new, copy, drop, rename) in a transaction.
  - Done when: tests cover safe auto-apply, each destructive kind detected, flag path, non-interactive failure, confirm and cancel paths (inject the prompt as a function), and that data survives a table rebuild.
  - Check: `go test ./internal/schema/...`

## feat: users, roles and auth

- [x] feat: add typed roles and the built-in users collection
  - Do: public `orbit.Role` (a named type), `App.Roles(...)`, `App.DefaultRole(r)`, `App.UserFields(orbit.Fields)` to extend users. Built-in `users` collection (`email` unique, `password` hash, `role_id` referencing a `_orbit_roles` table). Roles are synced from code at startup and validated; an undeclared or missing default role is a startup error; removing a role that users hold is a destructive migration step. `User` exposes `ID`, `Email`, `Role` and `HasRole(r)`.
  - Done when: tests cover role sync, startup errors, destructive detection for removed roles in use, and user field extension.
  - Check: `go test ./internal/auth/...`
- [x] feat: add email and password auth with JWT access and refresh tokens
  - Do: endpoints `POST /api/auth/register`, `/login`, `/refresh`, `/logout`, `GET /api/auth/me`. argon2id passwords; short-lived JWT (`golang-jwt/jwt/v5`, HS256, `JWT_SECRET`); refresh tokens random, stored hashed, rotated on use, reuse of a rotated token revokes the session. Register assigns the default role and ignores any client-supplied role. Login and register do not reveal whether an email exists (same error and comparable timing for unknown email vs wrong password). Auth middleware resolves the `User` and puts it into the request context. Validate email format and minimum password length.
  - Done when: tests cover register, login, wrong password, unknown email, refresh rotation, reuse revocation, expired access token, `me`, and role not settable by the client.
  - Check: `go test ./internal/auth/...`

## feat: rules api and hooks

- [x] feat: add rules for collection operations
  - Do: public `orbit.Ctx` (`User *User`, `Request *http.Request`, `DB`), `orbit.Allow()`, `orbit.Deny()`, `App.Read/Update/Delete(collection, func(*Ctx) Filter)` and `App.Create(collection, func(*Ctx) bool or Decision)`. Missing rule means deny. Rules for unknown collections are a startup error. Evaluate rules in `internal/api` and combine the resulting filter with the request filter using AND.
  - Done when: unit tests cover default deny, allow, anonymous user (`User == nil`) handling, filter combination and unknown-collection error.
  - Check: `go test ./internal/api/...`
- [x] feat: add auto-generated CRUD endpoints
  - Do: `GET/POST /api/collections/{name}/records`, `GET/PATCH/DELETE /api/collections/{name}/records/{id}`. List supports `limit` (default 30, max 200), `offset`, `sort` (`-field` descending) and equality filters from query parameters, always ANDed with the rule filter. Responses `{"items":[...],"total":n}` for lists. JSON errors `{"error":"..."}` with 400, 401, 403, 404, 409. A record hidden by a rule returns 404; an operation denied outright returns 403 (401 if anonymous). Password fields never appear in output.
  - Done when: integration tests over `httptest` with in-memory SQLite show that user A's list excludes user B's records when the rule scopes by owner, pagination and total are correct under the filter, and update/delete outside the filter return 404.
  - Check: `go test ./internal/api/...`
- [x] feat: add lifecycle hooks
  - Do: `App.BeforeCreate/AfterCreate/BeforeUpdate/AfterUpdate/BeforeDelete/AfterDelete(collection, func(*Ctx, *Record) error)`. Multiple hooks per event run in registration order. A before-hook may modify the record; its error aborts with 400 and the message. An after-hook error is logged and does not roll back. Run create/update/delete and their before-hooks in one transaction.
  - Done when: tests cover mutation in BeforeCreate (e.g. setting `owner_id`), abort on error with nothing written, after-hook error not failing the request, and hook order.
  - Check: `go test ./internal/api/...`
- [x] feat: add custom routes with database access
  - Do: `orbit.CtxFrom(r *http.Request) *Ctx` for handlers registered with `App.Handle`, so they get the current user. `Ctx.DB` exposes the store operations (Find, Insert, Update, Delete, Count with Filters) and `Raw() *sql.DB` for raw SQL. Custom routes do not bypass auth resolution but make their own authorization decisions.
  - Done when: a test registers a custom handler that reads the user and queries a collection through `Ctx.DB`.
  - Check: `go build ./... && go vet ./... && go test ./...`

## feat: cli and dev mode

- [x] feat: add the orbit CLI with init, start and migrate
  - Do: `cmd/orbit`. `orbit init <module>` scaffolds a Project in the current or a new directory: `go.mod`, `main.go` with one example collection, rules and hook, `.env` containing a generated random `JWT_SECRET`, `.env.example`, `.gitignore`, a multi-stage `Dockerfile` (CGO off, alpine runtime, ports and volume for the SQLite file) and `docker-compose.yaml`, then runs `go mod tidy`. `orbit start` runs `go build -o .orbit/app .` in the Project and executes it with `serve`; `orbit migrate [flags]` builds and runs it with `migrate` and passes flags and the terminal through. Forward SIGINT to the child. Clear errors when not in a Go module.
  - Done when: a test scaffolds into a temp directory, adds a `replace` to the local checkout, builds the result and gets 200 from `/health` after `orbit start` logic runs on a free port.
  - Check: `go test ./cmd/orbit/...`
- [x] feat: add dev mode with rebuild and restart
  - Do: `internal/dev` plus `orbit dev`. Watch `.go`, `go.mod` and `.env` recursively (fsnotify; add new directories as they appear; ignore `.orbit/`, `.git/`, `node_modules/`, hidden dirs), debounce about 300 ms, rebuild, stop the old process gracefully, start the new one. If the build fails, print the compiler output and keep the previous process running. Print one concise line per event.
  - Done when: tests with a temp Project and a fake build/run function show: change triggers one rebuild after debounce, a failing build keeps the old process, a new subdirectory is watched.
  - Check: `go test ./internal/dev/...`

## test: example project

- [x] test: add a blog example that runs end to end
  - Do: `examples/blog` as a package in this module: users with roles `admin` and `user`, `posts` readable by everyone, writable by owner and admin, a BeforeCreate hook setting `owner_id`. An integration test registers two users and checks the rule behaviour through `httptest`. The docs pages reuse this code.
  - Done when: the test passes and covers the owner/admin/anonymous cases.
  - Check: `go test ./examples/...`

## docs: readme and website

- [x] docs: replace the README with the Orbit overview
  - Do: `README.md` currently describes an unrelated project. Rewrite it for Orbit: what it is, the project shape (docs/adr/0001), a short example from `examples/blog`, install and quickstart, license (MIT, matches LICENSE), links to the website, CONTRIBUTING and SECURITY. Use `assets/icon/icon.png` as the logo. English.
  - Done when: README describes Orbit only and its code sample compiles against the real API.
- [x] docs: create the Astro Starlight site in website
  - Do: `website/` with Astro Starlight, `site: "https://nikitaberezhnyj.github.io"`, `base: "/orbit"`, the logo and favicon from `assets/icon`, sidebar sections matching the pages listed in the next task, an index page. Commit `package-lock.json`.
  - Done when: the site builds.
  - Check: `npm --prefix website install && npm --prefix website run build`
- [x] docs: write the v0.1 documentation pages
  - Do: pages: introduction and philosophy, quickstart (init, dev, first collection), collections and fields, users, roles and auth endpoints, rules and filters, hooks, custom routes and database access, migrations (including destructive changes and `--allow-destructive`), CLI reference, configuration, deployment (binary and Docker), roadmap (from docs/ROADMAP.md). All code samples are taken from or checked against `examples/blog` and the public API. This is the documentation update for v0.1.
  - Done when: every page exists, builds and has no placeholder text.
  - Check: `npm --prefix website run build`

## chore: github workflows

- [x] chore: add the check, build and release workflow
  - Do: `.github/workflows/release.yml`. On push and pull request: `go vet`, `go test ./...`, `go build ./...` with the Go version from `go.mod`. On tags `v*`: build the `orbit` CLI with `CGO_ENABLED=0` for linux, darwin and windows on amd64 and arm64, inject the version with `-ldflags`, name archives `orbit_<version>_<os>_<arch>`, add a checksums file and publish them to a GitHub Release with the `gh` CLI. Least-privilege `permissions`.
  - Done when: the workflow file is valid YAML with the described jobs.
- [x] chore: add the website deployment workflow
  - Do: `.github/workflows/docs.yml`. On push to `main` touching `website/**` or `docs/ROADMAP.md`, and on manual dispatch: install Node, `npm ci` and build in `website/`, upload the Pages artifact and deploy with the official `actions/configure-pages`, `actions/upload-pages-artifact`, `actions/deploy-pages`. Permissions `pages: write`, `id-token: write`, `contents: read`.
  - Done when: the workflow file is valid YAML with the described jobs.

# v0.2

Scope: docs/SPEC.md "Features (v0.2)", decisions: docs/adr/0005. The public API and configuration may change freely (no users yet). PostgreSQL tests are only meaningful with `ORBIT_TEST_PG_URL` and `ORBIT_REQUIRE_PG=1` set (see docs/PROGRESS.md); when a task touches database behaviour, run the affected suites against both databases.

## feat: database dialects and postgresql

- [x] refactor: add the store dialect and the DB_URL setting
  - Do: introduce `store.Dialect` (placeholder rebinding, column types, schema inspection returning neutral structs, SQL for migration steps, error classification as unique, foreign key or other) with the SQLite implementation extracted from the current code (`internal/store`, `internal/schema/migrate.go`, `internal/auth/roles.go`). `Store` owns the dialect and rebinds in its exec and query wrappers only. `store.Open` takes a `DB_URL`: `sqlite:<path>` (including `sqlite::memory:`), `postgres://` and `postgresql://` are recognised, anything else is an error that lists the accepted forms. Replace `INSERT OR IGNORE` with `ON CONFLICT DO NOTHING`. Config: `DB_URL` default `sqlite:./orbit.db`, remove `DB_PATH` everywhere (config.go, `.env.example`, scaffold templates under `cmd/orbit/templates`, `examples/blog` test, README, `website/src/content/docs` pages). The API layer asks the dialect to classify errors instead of matching SQLite text. Behaviour on SQLite must not change. Do not add the PostgreSQL implementation yet.
  - Done when: all existing tests pass unchanged apart from the setting rename; `DB_URL` parsing has table tests including invalid values; no `DB_PATH` remains outside git history.
  - Check: `go build ./... && go vet ./... && go test ./...`
- [x] feat: add the PostgreSQL dialect
  - Do: `internal/store/postgres.go` using `github.com/jackc/pgx/v5/stdlib` (pure Go). Placeholder rebinding that ignores quoted text, types (TEXT, BIGINT, DOUBLE PRECISION, BOOLEAN, time stays RFC3339 UTC TEXT), introspection through `information_schema` and `pg_indexes`, native `ALTER TABLE` for add, drop and type change, auto-increment key for `_orbit_migrations`, error classification via `pgconn.PgError` codes 23505 and 23503. Make `Record.Bool` and the other getters accept what PostgreSQL returns. Add a test helper that yields every available store (SQLite memory, and PostgreSQL when `ORBIT_TEST_PG_URL` is set, each test in its own throwaway schema, dropped afterwards; fail instead of skip when `ORBIT_REQUIRE_PG=1`) and run the store and schema suites through it, including migrations with destructive steps and data surviving them.
  - Done when: the store and schema suites pass on SQLite and on PostgreSQL; a migration test proves a type change and a column drop on PostgreSQL without table rebuild.
  - Check: `go test ./internal/store/... ./internal/schema/...`
- [x] test: run the auth and API suites on both databases
  - Do: switch the tests in `internal/auth`, `internal/api` and `examples/blog` to the same all-stores helper and fix every portability bug it reveals (sorting, booleans, timestamps, transaction behaviour, unique and foreign-key error mapping to 409 and 400).
  - Done when: the suites pass on both databases.
  - Check: `go test ./internal/auth/... ./internal/api/... ./examples/...`

## feat: relations

- [x] feat: add relation fields with foreign keys
  - Do: `orbit.Relation("collection")` with `.Required()` and `.OnDelete(orbit.Cascade | orbit.SetNull | orbit.Restrict)` (default Restrict; `SetNull` on a required relation is a declaration error). Real `FOREIGN KEY` on both dialects, a self-reference is allowed, other cycles are an error at declaration. Migrations create collections in dependency order, treat adding or changing a relation like other schema changes (adding a required relation to a non-empty collection is destructive), and make `users.role_id` a real foreign key to the roles table. CRUD maps a missing target to 400 and a Restrict violation to 409. Convert `posts.owner_id` in `examples/blog` to a relation to `users`. No joins, no expand.
  - Done when: tests cover each delete policy, missing target, order of creation, cycle rejection, migration of an existing table, on both databases.
  - Check: `go test ./internal/schema/... ./internal/api/... ./examples/...`

## feat: mailer password reset and email verification

- [x] feat: add the Mailer interface with SMTP and development delivery
  - Do: `orbit.Mailer` (`Send(ctx, Message) error`, `Message` with To, Subject, Text), SMTP implementation in `internal/mail` over `net/smtp` with STARTTLS from `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASS`, `SMTP_FROM`, log delivery when `ENV=development` and SMTP is unset, `App.Mailer(m)` to replace it. Production without SMTP leaves mail disabled and logs one warning at startup. Add the variables to `.env.example` and the scaffold templates.
  - Done when: tests cover SMTP against a minimal in-test server (message content, auth, failure), the development fallback, and the disabled state.
  - Check: `go test ./internal/mail/... ./...`
- [x] feat: add password reset
  - Do: `_orbit_tokens` table (purpose, sha256 hash, user id, expiry, used) shared with verification; `POST /api/auth/forgot-password` always 200 with the same response for unknown emails; `POST /api/auth/reset-password` (token, new password with the existing validation); tokens are 32 random bytes, single use, 1 hour; success revokes all sessions of the user; endpoints answer 404 when mail is disabled. The email contains a link built from a new `APP_URL` setting (default `http://localhost:<PORT>`), carrying the token.
  - Done when: tests cover the full flow with a fake Mailer, expired and reused tokens, unknown email indistinguishable from a known one, sessions revoked, disabled mail.
  - Check: `go test ./internal/auth/...`
- [x] feat: add email verification
  - Do: `users.verified` bool (default false), `POST /api/auth/request-verification` (authenticated, resends) and `POST /api/auth/verify`, token purpose `verify` valid 24 hours, a verification mail at registration when mail is available, `User.Verified` visible to rules through `Ctx.User`. Clients cannot set `verified` through the CRUD API or registration.
  - Done when: tests cover registration mail, verify, expired and wrong-purpose tokens, `Verified` in a rule, and that clients cannot set the flag.
  - Check: `go test ./internal/auth/... ./internal/api/...`

## feat: auth rate limiting

- [x] feat: add rate limiting for auth endpoints
  - Do: `internal/ratelimit` token bucket keyed by client IP and route, applied to `/api/auth/*`, default 10 requests per minute, `App.RateLimit(n int, per time.Duration)` to change or disable (`n <= 0`), 429 with `Retry-After`, `TRUST_PROXY=true` reads the first `X-Forwarded-For` address, otherwise the connection address. Idle buckets are evicted so memory stays bounded.
  - Done when: tests with a fake clock cover limiting, refill, per-route and per-IP separation, proxy header handling and eviction.
  - Check: `go test ./internal/ratelimit/... ./...`

## chore: postgresql deployment and ci

- [x] chore: add PostgreSQL to the scaffold and to CI
  - Do: the scaffolded `docker-compose.yaml` gets a `postgres` profile (database service with healthcheck and volume, app `DB_URL` example), `.env.example` shows both `DB_URL` forms. `.github/workflows/release.yml` `check` job gets a `postgres:16-alpine` service container and sets `ORBIT_TEST_PG_URL` and `ORBIT_REQUIRE_PG=1`. Make sure the scaffold test still passes.
  - Done when: the scaffold output contains the profile, the workflow runs the suites against PostgreSQL.
  - Check: `go test ./cmd/orbit/...`

## docs: v0.2 documentation and release

- [x] docs: update the website and README for v0.2
  - Do: new or updated pages: databases (DB_URL forms, differences, raw SQL caveat, no data transfer), relations, password reset and email verification with the Mailer and SMTP configuration, rate limiting, configuration reference (`DB_URL`, SMTP_*, APP_URL, TRUST_PROXY), deployment (PostgreSQL profile), migrations (relations), roadmap page from docs/ROADMAP.md. Update README. Every code sample is checked against the real API or `examples/blog`.
  - Done when: the site builds and no page mentions `DB_PATH`.
  - Check: `npm --prefix website install && npm --prefix website run build`
- [x] chore: bump the version to 0.2.0
  - Do: set `VERSION` to `0.2.0`. Make sure docs/ROADMAP.md no longer lists v0.2 as planned work and the SPEC "Current state" says v0.2 is released.
  - Done when: `VERSION` is `0.2.0`.
  - Check: `go build ./... && go vet ./...`

## feat: expand and relation filters

- [x] feat: add the expand query parameter
  - Do: `?expand=a,b` on list and single-record reads in `internal/api/records.go`; one level, relation fields only (unknown or non-relation field gives 400); each expanded record is fetched with the target collection's read rule ANDed in, passwords stripped, in as few queries as possible (one `IN` query per expanded field, not one per record); a hidden or missing target omits the key. Add to `examples/blog` where a post expands its owner.
  - Done when: tests cover list and single read, several fields, a rule hiding the target, a null relation, an unknown field, and run on both databases.
  - Check: `go test ./internal/api/... ./examples/...`
- [x] feat: add filters across relations
  - Do: dotted field paths (`owner_id.verified`) in `Filter` constructors and in query-string filters, compiled to parameterised `EXISTS` subqueries, at most two hops; every segment is validated against the schema (relation fields, then a field of the target); passwords and unknown fields are rejected. The target's read rule is not applied to the path.
  - Done when: tests cover a rule using a path, a query-string path, two hops, a null relation, an invalid segment, an injection attempt in a path, on both databases.
  - Check: `go test ./internal/store/... ./internal/api/... ./examples/...`

## feat: role permissions

- [x] feat: add permissions granted to roles
  - Do: `orbit.Permission` (named type, see docs/adr/0007), `Role.Grant(...)` and `App.Permissions(...)` declaration, `User.Can(p)` available through `Ctx.User`; startup errors for a grant of an undeclared permission or from an undeclared role. No tables, no migrations.
  - Done when: tests cover `Can` true and false, a rule and a hook using it, an anonymous user, and both startup errors.
  - Check: `go test ./...`

## feat: typed records

- [x] feat: add typed views of collections
  - Do: `orbit.Typed[T](app, name)` per docs/adr/0006: `Get`, `List` (filter, sort, limit, offset), `Create`, `Update`, `Delete` taking `*Ctx`/context, mapping through `orbit:"name"` tags or snake_case, going through the same validation, rules-free internal path as `Ctx.DB`; typed hooks for the six events that wrap the existing hook registry. A struct field missing from the collection, or of a wrong type, is a startup error. Use it in `examples/blog`.
  - Done when: tests cover each operation, tag and default naming, typed hooks (mutation and abort), time and bool and relation fields, and the startup mismatch errors, on both databases.
  - Check: `go test ./...`

## feat: openapi

- [x] feat: add typed routes
  - Do: `orbit.Route[In, Out]` as described in docs/SPEC.md (Typed routes): fill `In` from `json:`, `path:`, `query:` and `header:` tags (unknown tag-less fields are ignored, wrong types give 400), write `Out` as JSON, map `orbit.ErrNotFound`, `ErrForbidden`, `ErrUnauthorized` and validation errors to statuses, hide other errors behind a generic 500, `orbit.Summary`, `orbit.RequireAuth`, `orbit.Raw[T]` (bytes and decoded value) and `orbit.Redirect`. Each route is also recorded in the App with its method, path, option values and the Go types of `In` and `Out` for the specification task. Registration problems (a path parameter with no `path:` field, duplicate pattern) are startup errors. Use one route in `examples/blog`.
  - Done when: tests cover each tag source, error mapping, `RequireAuth` for anonymous and signed-in callers, `Raw` with a signature check, `Redirect`, malformed bodies and the registration errors.
  - Check: `go test ./...`
- [x] feat: generate the OpenAPI specification
  - Do: `internal/openapi` builds an OpenAPI 3.1 document from collections (fields, types, required, relations, `expand`, list parameters), the auth endpoints and the recorded typed routes (JSON schemas by reflection over the Go types, `RequireAuth` as a bearer security scheme, redirects as 302). `GET /api/openapi.json`; `app.OpenAPI(bool)`; default on only with `ENV=development`. `app.Handle` and `HandleFunc` accept an optional trailing `orbit.Doc{Summary, Request, Responses}` (content type plus example value per request and per status); routes without it are omitted. No new dependency.
  - Done when: tests cover the collection, auth and typed-route paths and schemas, a documented and an undocumented raw route, and the enabled and disabled defaults per `ENV`.
  - Check: `go test ./internal/openapi/... ./...`
- [x] feat: serve Swagger UI
  - Do: `GET /api/docs` returns one HTML page that loads Swagger UI from a CDN and points at `/api/openapi.json`; the same enable rules as the specification.
  - Done when: tests cover the page, its enabled and disabled states.
  - Check: `go test ./...`

## feat: data transfer

- [x] feat: add the transfer command
  - Do: `transfer --to <DB_URL>` in `App.Run`, plus an `orbit transfer` proxy in `cmd/orbit`. Open the target, refuse and change nothing if any collection there holds rows, apply the schema (safe changes only), copy rows of `users` and the declared collections in dependency order inside one transaction, skip `_orbit_*` tables, print row counts. Source equals target is an error.
  - Done when: tests cover SQLite to SQLite, a populated target refusal, relations and dependency order, a failure rolling back, and (where PostgreSQL is available) SQLite to PostgreSQL and back with equal data.
  - Check: `go test ./...`

## docs: v0.3 documentation and release

- [x] docs: update the website and README for v0.3
  - Do: new or updated pages: relations (expand, filters across relations), roles and permissions, typed records, OpenAPI and Swagger UI, typed routes and documenting raw routes with `Doc`, moving data between databases (update the Databases page that says there is no tool), CLI reference (`transfer`), roadmap page from docs/ROADMAP.md. Update README. Every code sample is checked against the real API or `examples/blog`.
  - Done when: the site builds and no page says data cannot be moved between databases.
  - Check: `npm --prefix website install && npm --prefix website run build`
- [x] chore: bump the version to 0.3.0
  - Do: set `VERSION` to `0.3.0`. Remove v0.3 from docs/ROADMAP.md and make the SPEC "Current state" say v0.3 is released.
  - Done when: `VERSION` is `0.3.0`.
  - Check: `go build ./... && go vet ./...`

## feat: plugins and file storage

- [x] feat: add the plugin mechanism
  - Do: `orbit.Plugin` (`Install(*App) error`) and `App.Use(p)` per docs/adr/0009; plugins are installed in order at startup before the schema is synced, an error stops startup and names the plugin; installing the same plugin twice is a startup error.
  - Done when: tests cover installation order, a plugin registering a collection, a hook and a route, an error stopping startup, and a duplicate.
  - Check: `go test ./...`
- [x] feat: add the Storage interface with local disk
  - Do: `orbit.Storage` (`Put(ctx, key, reader, contentType) error`, `Get(ctx, key) (io.ReadCloser, error)`, `Delete(ctx, key) error`, with a sentinel for a missing key), local disk implementation under `STORAGE_PATH` (default `./orbit-files`; keys are validated and can never leave the directory), `App.Storage(s)` to replace it, `Ctx.Storage` for custom code and hooks. Add `STORAGE_PATH` to `.env.example` and the scaffold templates, a volume for it in the scaffolded `docker-compose.yaml`, and the directory to the scaffolded `.gitignore`.
  - Done when: tests cover put, get, delete, a missing key, a path-traversal attempt in a key and replacing the storage.
  - Check: `go test ./...`
- [x] feat: add the file field
  - Do: `orbit.File()` with `.Required()`, `.MaxSize(n)` and `.Types(...)` as described in docs/SPEC.md (File fields). The column stores JSON metadata, create and PATCH accept `multipart/form-data` (the content type is detected from the bytes), the output shows `name`, `size`, `type` and `url`, never the key. Replacing a file and deleting a record remove the old file after the commit and only log failures. A file sent to a collection without a file field, a JSON body for a collection that requires a file, a file that is too large, of a wrong type or missing is 400. Migrations treat a file column like a text column. Add an avatar to `examples/blog`.
  - Done when: tests cover upload, replacement, deletion cleanup, each 400 case, a rollback leaving no stored file, and run on both databases.
  - Check: `go test ./internal/... ./examples/...`
- [x] feat: serve stored files
  - Do: `GET /api/files/{collection}/{id}/{field}` under the record's read rule (a hidden record or an empty field is 404), streamed from the storage with `Content-Type`, `X-Content-Type-Options: nosniff` and `Content-Disposition: attachment`; `?inline=1` shows the file inline only when its type is neither HTML nor SVG.
  - Done when: tests cover a visible and a hidden record, anonymous access, attachment and inline modes, the HTML and SVG exception and a missing file in the storage.
  - Check: `go test ./...`

## feat: s3 storage plugin

- [x] feat: add the S3 storage plugin
  - Do: `plugins/s3` with `s3.New(s3.Config{Endpoint, Region, Bucket, AccessKey, SecretKey, PathStyle})` implementing `orbit.Storage` and `orbit.Plugin`. Sign requests with AWS Signature V4 written on top of `net/http` (`Put`, `Get`, `Delete`; hash the body, spooling it to a temporary file when it is not seekable, or use the unsigned payload marker only over HTTPS); path-style and virtual-hosted addressing; errors for a missing key map to the storage sentinel; no new dependency. Unit tests check the signature against the documented AWS example values.
  - Done when: signing tests pass against known vectors, tests against a fake S3 server cover the three operations, path-style, a missing key and a failed request.
  - Check: `go test ./plugins/...`
- [x] chore: test the S3 plugin against MinIO in CI
  - Do: add a `minio/minio` service container to the `check` job of `.github/workflows/release.yml`, create a bucket, export `ORBIT_TEST_S3_ENDPOINT`, `ORBIT_TEST_S3_ACCESS_KEY` and `ORBIT_TEST_S3_SECRET_KEY`. The S3 integration test skips when they are unset and fails with `ORBIT_REQUIRE_S3=1`; document the local `docker run` in docs/PROGRESS.md. Run it locally against a MinIO container if Docker is available.
  - Done when: an integration test uploads, reads and deletes a file through a collection's file field on MinIO.
  - Check: `go test ./plugins/...`

## feat: file upload and download in typed routes

- [x] feat: add Upload and Download to typed routes
  - Do: `orbit.Upload` in `In` with `form:"name"` (multipart, `Name`, `Size`, `Type`, `Open()`, text parts via `form:`) and `orbit.Download{Name, ContentType, Reader}` as `Out` per docs/SPEC.md (Upload and Download). Startup errors for `Upload` without `form:` and for `json:` mixed with `form:`. Use both in `examples/blog` (for example a CSV export of posts).
  - Done when: tests cover a multipart request with text and file parts, the startup errors, a download with headers and a closing reader, and a download on a POST route.
  - Check: `go test ./...`
- [x] feat: describe files in the OpenAPI specification
  - Do: file fields as `binary` with the response shape, the files endpoint, `Upload` routes as `multipart/form-data`, `Download` routes as binary responses with their content type.
  - Done when: tests cover each of the four additions.
  - Check: `go test ./internal/openapi/... ./...`

## feat: realtime

- [x] feat: add realtime subscriptions over SSE
  - Do: `internal/realtime` hub and `GET /api/realtime?collections=...` per docs/adr/0008: unknown collections are 400, events `create`, `update`, `delete` emitted after the commit from the CRUD API and `orbit.Typed`, per-subscriber visibility check by one `WHERE id = ? AND <rule filter>` query, a delete decided before the delete inside the transaction and sent with the id only, a keep-alive comment every 25 seconds, slow subscribers dropped instead of blocking writers, subscribers removed when the client disconnects, anonymous subscribers when the rule allows them. The stream closes when the session ends or the access token expires.
  - Done when: tests cover each event type, a rule hiding a record from one of two subscribers, a delete event with only the id, a rolled-back write sending nothing, an anonymous subscriber, a closed session ending the stream, a slow subscriber, on both databases.
  - Check: `go test ./...`
- [x] feat: add realtime tickets
  - Do: `POST /api/realtime/ticket` (authenticated) returns a random ticket valid 30 seconds and usable once, bound to the user's session, kept in memory with expired entries dropped; `GET /api/realtime?ticket=...` accepts it in place of `Authorization`. The ticket never grants more than the user has.
  - Done when: tests cover a valid ticket, reuse, expiry (fake clock), a ticket after logout, an anonymous request for a ticket (401) and bounded memory.
  - Check: `go test ./...`
- [x] feat: describe realtime in the OpenAPI specification
  - Do: add the realtime stream and the ticket endpoint to the generated specification.
  - Done when: tests cover both paths in the document.
  - Check: `go test ./internal/openapi/... ./...`

## docs: v0.4 documentation and release

- [x] docs: update the website and README for v0.4
  - Do: new or updated pages: plugins and `app.Use`, file fields and storage (local disk, `STORAGE_PATH`), the S3 plugin with notes for MinIO, R2, B2 and Spaces, Upload and Download in typed routes, realtime with an `EventSource` example using a ticket and a `fetch` example using the header, configuration reference (`STORAGE_PATH`), deployment (storage volume), OpenAPI additions, roadmap page from docs/ROADMAP.md. Update README. Every code sample is checked against the real API or `examples/blog`.
  - Done when: the site builds and no page says file storage or realtime is missing.
  - Check: `npm --prefix website install && npm --prefix website run build`
- [x] chore: bump the version to 0.4.0
  - Do: set `VERSION` to `0.4.0`. Make sure docs/ROADMAP.md no longer lists v0.4 and the SPEC "Current state" says v0.4 is released.
  - Done when: `VERSION` is `0.4.0`.
  - Check: `go build ./... && go vet ./...`

## feat: passwordless users and auth API for plugins

- [x] feat: allow users without a password
  - Do: a user may exist without a usable password (created by a plugin). Login for such a user fails with the same generic error and the same work as a wrong password; `forgot-password` and `reset-password` work for them and set the first password; `users.password` is no longer required at the storage level, while `POST /api/auth/register` still requires one.
  - Done when: tests cover login of a passwordless user (generic error, no timing branch on existence), setting a password through reset, register still requiring a password, on both databases.
  - Check: `go test ./...`
- [x] feat: expose users and sessions to plugins
  - Do: `app.Auth()` with `FindUser(ctx, field, value)`, `CreateUser(ctx, fields)` (default role, never a client-chosen role), `MarkVerified(ctx, id)` and `IssueSession(ctx, userID)` returning the same access and refresh tokens as login, with the same rotation and revocation rules. It is the only way plugins touch users; no internal types leak.
  - Done when: tests cover each method, a session issued through it refreshing and being revoked on reuse like a normal login, and an undeclared role failing.
  - Check: `go test ./...`

## feat: oauth plugin

- [x] feat: add the OAuth plugin core and the generic OAuth 2.0 provider
  - Do: `plugins/oauth` with `oauth.New(oauth.Config{RedirectURLs, Providers})` as an `orbit.Plugin`, and `oauth.Custom(Name, ClientID, ClientSecret, AuthURL, TokenURL, UserInfoURL, Scopes, Map)` per docs/SPEC.md (OAuth). `GET /api/auth/oauth/{provider}?redirect=<url>&challenge=<S256 challenge>` accepts only a `redirect` that equals an entry of `RedirectURLs` (400 otherwise, never an open redirect) and a challenge; it stores a hashed single-use state (10 minutes, in the database so several instances work) with the provider PKCE verifier and nonce, sets an `HttpOnly`, `Secure` (not on plain-HTTP localhost), `SameSite=Lax` binding cookie and answers 302 to the provider with `state`, `code_challenge` (S256) and `redirect_uri`. `GET /api/auth/oauth/{provider}/callback` rejects a missing, reused, expired or cookie-mismatched state, exchanges the code with the PKCE verifier and the client secret, reads the profile from `UserInfoURL`, and redirects to the stored `redirect` with `?error=<code>` on any provider error. Secrets and tokens are never logged or put in a URL.
  - Done when: tests with a fake provider cover the full redirect, a tampered or reused or expired state, a cookie from another browser, an unlisted redirect, a provider error, and that the PKCE verifier reaches the token endpoint.
  - Check: `go test ./plugins/...`
- [x] feat: link OAuth identities to users and hand sessions over with a one-time code
  - Do: table `_orbit_oauth_identities` (provider, subject, user id, email, profile JSON, timestamps; unique on provider and subject). After the callback: a known identity logs its user in; else an email the provider marks verified that matches an existing user links to it; else a new user is created through `app.Auth()` (`verified` from the provider, `Map(profile)` fills custom user fields such as name and avatar); a provider email that is not verified never links (`?error=email_taken` when the email exists, otherwise a user is created unverified); no email at all is `?error=email_required`. The callback then redirects to `redirect?code=<one-time code>`: 32 random bytes stored hashed, valid 60 seconds, single use, bound to the client's challenge. `POST /api/auth/oauth/exchange {code, verifier}` checks `SHA256(verifier)` against the challenge in constant time and returns the login response (user, access and refresh token) plus `oauth: {provider, isNew, profile}`; every failure is the same 400.
  - Done when: tests cover a new user, a returning user, linking by verified email, an unverified email not linking, a missing email, a reused or expired or wrong-verifier code, the session refreshing like a password login, and the user staying logged in across a refresh, on both databases.
  - Check: `go test ./...`
- [x] feat: add the OnLogin hook and rate limits for OAuth
  - Do: `Config.OnLogin(ctx, user, profile, tokens)` called after a successful exchange with the provider's access token (and refresh token when issued) so custom code can call the provider API; an error from it fails the login. The start, callback and exchange endpoints use the existing auth rate limiter.
  - Done when: tests cover the hook receiving the profile and provider tokens, an error from the hook rejecting the login, and the limiter answering 429.
  - Check: `go test ./...`
- [x] feat: verify OpenID Connect ID tokens
  - Do: a provider with `Issuer` instead of `UserInfoURL` reads the profile from the ID token: signature checked against the provider's JWKS (fetched from discovery, cached, refreshed once on an unknown `kid`), only RS256 and ES256 accepted (never `none` or HS*), `iss`, `aud`, `exp` and the `nonce` of the state checked, `email_verified` honoured. Write it with `golang-jwt/jwt/v5` and `net/http`, no new dependency.
  - Done when: tests cover a valid token, a wrong signature, wrong issuer, audience, expiry and nonce, `alg: none`, an unknown `kid` refreshing the keys once, and a key rotation.
  - Check: `go test ./plugins/...`

## feat: oauth providers

- [x] feat: add the Google, Microsoft, GitLab and Discord providers
  - Do: `oauth.Google`, `oauth.Microsoft`, `oauth.GitLab`, `oauth.Discord` taking `Config{ClientID, ClientSecret}` (Microsoft also an optional tenant, default `common`; GitLab an optional base URL for self-hosted) with the right URLs, scopes and profile mapping (`id`, `email`, `email_verified`, `name`, `avatar`). Discord's email counts only when `verified` is true.
  - Done when: tests with fake endpoints cover the mapping and the verified flag of each, and Microsoft's tenant and GitLab's base URL.
  - Check: `go test ./plugins/...`
- [x] feat: add the GitHub provider
  - Do: `oauth.GitHub` reading `/user` and, because the email can be private, `/user/emails`: only the primary verified address is used, none is `?error=email_required`. Document the GitHub App versus OAuth App difference in docs/PROGRESS.md if it matters.
  - Done when: tests cover a public email, a private email taken from `/user/emails`, an unverified primary email, and no verified email.
  - Check: `go test ./plugins/...`
- [x] feat: add Sign in with Apple
  - Do: `oauth.Apple(Config{ClientID, TeamID, KeyID, PrivateKey})`: the client secret is an ES256 JWT built from the private key and refreshed before it expires (at most 6 months), the profile comes from the ID token (OIDC task), the callback also accepts `POST` with `response_mode=form_post` and the binding cookie uses `SameSite=None; Secure` for that provider, the name sent only on the first login is read from the `user` form field and saved. Apple's private relay email is treated as a normal verified email.
  - Done when: tests cover the generated client secret (header, claims, signature), a form_post callback, the first-login name, and a second login without a name.
  - Check: `go test ./plugins/...`

## feat: oauth account management

- [x] feat: list, link and unlink OAuth identities
  - Do: `GET /api/auth/oauth/identities` (the user's providers, never tokens), linking another provider while logged in through the same start flow with an access token (`?link=1` flow, the identity must not belong to another user: `?error=identity_taken`), and `DELETE /api/auth/oauth/identities/{provider}`, refused with 409 when it is the user's last way to log in (no password and no other identity).
  - Done when: tests cover list, linking, linking an identity owned by someone else, unlinking, and the 409 for the last login method, with a password set and without.
  - Check: `go test ./...`
- [x] feat: describe OAuth in the OpenAPI specification
  - Do: add the start, callback, exchange and identities endpoints (and the redirect and cookie behaviour) to the generated specification when the plugin is installed.
  - Done when: tests cover the paths with and without the plugin.
  - Check: `go test ./internal/openapi/... ./...`
- [x] feat: add OAuth login to examples/blog
  - Do: enable one provider from environment variables in `examples/blog`, with a `.env.example` entry and a tiny HTML page that starts the flow, exchanges the code with a PKCE verifier and shows the logged-in user.
  - Done when: the example builds, starts without OAuth variables set, and `go test ./examples/...` passes.
  - Check: `go build ./... && go test ./examples/...`

## docs: v0.5 documentation and release

- [x] docs: update the website and README for v0.5
  - Do: an OAuth guide (how the flow works, why PKCE, state and the one-time code are used, redirect allowlist, linking rules, frontend example with `fetch`), a page per provider with where to create the app, the callback URL to register and the config (including Apple's key and GitHub's private emails), passwordless users, `app.Auth()`, `OnLogin`, configuration reference, OpenAPI additions, roadmap page from docs/ROADMAP.md. Update README. Every code sample is checked against the real API or `examples/blog`.
  - Done when: the site builds and no page says social login is missing.
  - Check: `npm --prefix website install && npm --prefix website run build`
- [x] chore: bump the version to 0.5.0
  - Do: set `VERSION` to `0.5.0`. Remove v0.5 from docs/ROADMAP.md and make the SPEC "Current state" say v0.5 is released.
  - Done when: `VERSION` is `0.5.0`.
  - Check: `go build ./... && go vet ./...`

## feat: cors

- [x] feat: add optional CORS
  - Do: per docs/SPEC.md (v0.6), a middleware in `internal/api` (or a small `internal/cors`) wrapping everything so preflight is answered before auth and rate limiting. `CORS_ORIGINS` in `Config` and `app.CORS(orbit.CORSConfig{Origins, Credentials})` in package `orbit`; the code setting wins over the environment. Disabled when no origins are set: no header at all. Credentials with `*` is an error from `Start`. Add `CORS_ORIGINS` to `.env.example` in the scaffold as a commented line.
  - Done when: tests cover disabled (no headers), a listed and an unlisted origin, `*`, preflight with requested headers and no auth, `Vary: Origin`, credentials with `*` failing, and headers on an SSE and a file response.
  - Check: `go build ./... && go vet ./... && go test ./...`

## feat: rate limit groups

- [x] feat: replace the auth-only rate limit with named groups
  - Do: `internal/ratelimit` keeps one limiter per group, keyed by client IP and group. A group matches requests with a private `http.ServeMux` built from its patterns, so the syntax is the `net/http` one; a request is counted once per matching group. Package `orbit` gets `app.RateLimit(group string, n int, per time.Duration, patterns ...string)` and `const RateLimitAuth = "auth"`: the auth group exists by default with `/api/auth/` and 10 per minute and takes no patterns; any other group without patterns panics like other invalid declarations. `n <= 0` disables a group. Remove the old `RateLimit(n, per)` form and update its callers, tests and docs.
  - Done when: tests with a fake clock cover the default auth limit, changing and disabling it, a custom group with a method pattern and a subtree pattern, one bucket for different ids in a path, a request matching two groups, a pattern-less custom group panicking, and 429 with `Retry-After`.
  - Check: `go test ./internal/ratelimit/... ./...`
- [x] fix: take the last `X-Forwarded-For` address behind a trusted proxy
  - Do: with `TRUST_PROXY=true` use the last entry of `X-Forwarded-For` instead of the first; fall back to the connection address when the header is empty.
  - Done when: a test sends a forged first entry plus a proxy-added last entry and the limiter keys on the last one.
  - Check: `go test ./internal/ratelimit/...`

## feat: server hardening

- [x] feat: add server timeouts and a readiness endpoint
  - Do: `ReadTimeout` 5 minutes and `IdleTimeout` 2 minutes on the `http.Server` in `App.serve`, no `WriteTimeout`. `GET /ready` pings the database with a 2 second timeout, 200 `{"status":"ok"}` or 503 `{"status":"unavailable"}`, never the error text; add it to OpenAPI next to `/health`.
  - Done when: tests cover `/ready` with a working and a closed store, and the OpenAPI path.
  - Check: `go build ./... && go vet ./... && go test ./...`

## feat: account management

- [x] feat: change password
  - Do: `POST /api/auth/change-password` per docs/SPEC.md (v0.6) in `internal/auth`: requires the access token, verifies `current_password` in constant time (unless the user has no password), applies the same password rules as registration, hashes with argon2id, deletes every session of the user except the current one. Wrong current password is 400 with the same text as a failed login. Describe it in OpenAPI.
  - Done when: tests cover success, wrong current password, weak new password, other sessions and their refresh tokens dying while the current one survives, a passwordless user setting a first password, and 401 without a token.
  - Check: `go test ./internal/auth/... ./internal/openapi/...`
- [x] feat: change email
  - Do: `POST /api/auth/change-email` and `POST /api/auth/confirm-email-change` per docs/SPEC.md (v0.6), using the Mailer, a token purpose `change_email` that carries the new address, 24 hours, single use, stored hashed. The request always answers 200. Confirming sets the address, marks it verified, revokes the other sessions and answers the generic 400 when the address was taken meanwhile. Describe both in OpenAPI.
  - Done when: tests cover success, an address that is already taken (same response as a free one on request, generic 400 on confirm), an expired and a reused token, a wrong purpose token, a wrong password, and sessions after confirmation.
  - Check: `go test ./internal/auth/... ./internal/openapi/...`
- [x] feat: delete own account
  - Do: `DELETE /api/auth/me` per docs/SPEC.md (v0.6): verifies `password` unless the user has none, then deletes the user, sessions, refresh tokens, reset and verification tokens and OAuth identities in one transaction; a `Restrict` relation to the user answers 409 and changes nothing; the file fields of the user's own record are removed from storage after commit. Run no user hooks other than the `users` delete hooks. Describe it in OpenAPI.
  - Done when: tests cover success, wrong password, a passwordless user, a `Restrict` relation (409, user kept), `Cascade` and `SetNull` relations, a `users` BeforeDelete hook that aborts, and that the old access token stops working.
  - Check: `go test ./...`

## chore: ci checks

- [x] chore: run race, staticcheck and govulncheck in CI
  - Do: in `.github/workflows/release.yml`, `go test -race ./...` (its own step; CGO is available on the runner), `staticcheck ./...` and `govulncheck ./...` installed with `go install` at a pinned version. Fix what they report, or suppress a finding only with a comment saying why.
  - Done when: the workflow passes with all three, and the findings fixed are listed in the commit subjects.
  - Check: `go vet ./... && go test -race ./...`

## docs: v0.6 documentation and release

- [x] docs: update the website and README for v0.6
  - Do: pages or sections for CORS, rate limit groups (replace the old rate limiting page content), account management endpoints, readiness and timeouts, the backup note (SQLite `.backup` or `VACUUM INTO`, PostgreSQL `pg_dump`), the configuration reference (`CORS_ORIGINS`), OpenAPI additions, roadmap page from docs/ROADMAP.md (also fix its v1.0 list to match). A short compatibility paragraph in README and on the introduction page: semantic versioning, public API is package `orbit` and `plugins/*`, `internal/` is not covered. Every code sample is checked against the real API or `examples/blog`.
  - Done when: the site builds and no page shows the old `app.RateLimit(n, per)` form.
  - Check: `npm --prefix website install && npm --prefix website run build`
- [x] chore: bump the version to 0.6.0
  - Do: set `VERSION` to `0.6.0`. Mark v0.6 as released in docs/ROADMAP.md and the SPEC "Current state".
  - Done when: `VERSION` is `0.6.0`.
  - Check: `go build ./... && go vet ./...`

## refactor: public api cleanup

Result of the public API audit (decided with the owner, see docs/PROGRESS.md). Each task is a breaking change on purpose: nobody uses 0.x yet. Update every doc, `examples/blog`, `cmd/orbit/templates` and test that uses the old form.

- [x] refactor: keep permission grants in the App instead of a global
  - Do: `app.Grant(role Role, p ...Permission)` replaces `Role.Grant`. The grants table lives in the App's auth service; a `User` built for a request keeps a reference to it, so `c.User.Can(p)` keeps working and an anonymous or nil user still holds nothing. Remove `Role.Grant`, the package-level `grants` and `ResetGrants`. Granting an undeclared permission or to an undeclared role stays a startup error. Update docs/adr/0007 (consequences) and the permissions guide.
  - Done when: a test builds two Apps in one process with different grants and each sees only its own; every old test and the example still pass.
  - Check: `go build ./... && go vet ./... && go test ./...`
- [x] refactor: replace Ctx.DB with a public orbit.DB interface
  - Do: `orbit.DB` is an interface with only what Project code needs: `Select`, `Count`, `Insert`, `Update`, `Delete`, `Exec`, `Rows`, `Raw` and `Tx(ctx, func(DB) error) error`. `Ctx.DB` has that type. `*store.Store` implements it; internal code that needs the rest (`AfterCommit`, `SchemaTx`, `Classify`, `Dialect`, `Close`, `SetPaths`) gets the store through an internal accessor, not through the field. `Close`, `SetPaths`, `SchemaTx`, `Classify` and `Dialect` are not reachable from `orbit`. `Record`, `Filter` and `Query` stay aliases. Update the custom-routes, databases, hooks and typed-records guides.
  - Done when: a Project cannot call the removed methods (checked by a test that compiles a small program or by `go doc orbit.DB`); hooks still get the transaction-bound DB; the example blog and all tests pass.
  - Check: `go build ./... && go vet ./... && go test ./...`
- [x] refactor: rename access rules to CreateRule, ReadRule, UpdateRule and DeleteRule
  - Do: rename `App.Create`, `App.Read`, `App.Update`, `App.Delete` (the rule setters) so they no longer share verbs with `View.Create/Update/Delete`. Keep the signatures. Update the README, website, scaffold templates, `examples/blog`, OpenAPI text, SPEC samples and error messages that name the method.
  - Done when: `grep -rn 'app\.\(Read\|Create\|Update\|Delete\)(' ` finds nothing outside `View`, and the site builds.
  - Check: `go build ./... && go vet ./... && go test ./... && npm --prefix website run build`
- [x] refactor: make the builder and filter helpers real functions
  - Do: `String`, `Int`, `Float`, `Bool`, `Time`, `Password`, `Relation`, `File`, `Allow`, `Deny`, `Eq`, `Ne`, `Gt`, `Gte`, `Lt`, `Lte`, `In`, `And`, `Or` become functions with a one-line doc comment each, so `go doc` shows them as functions and they cannot be reassigned. `ErrFileNotFound` and `ErrUserNotFound` stay variables.
  - Done when: `go doc orbit` lists them under `func`, and nothing else changed for callers.
  - Check: `go build ./... && go vet ./... && go test ./...`
- [x] fix: make App.Use after start fail loudly and document Auth
  - Do: `App.Use` after the app has started panics like `Collection` does (today it is silently ignored). The doc comment of `App.Auth` says its methods work only after `Start` (not inside `Install`) and return an error before that.
  - Done when: a test covers the panic and `Auth()` before `Start`.
  - Check: `go test ./...`

## docs: v0.7 documentation and release

- [x] docs: update the website and README for v0.7
  - Do: guides for the new `app.Grant`, `orbit.DB` and the rule names, the compatibility paragraph says exported methods of aliased types such as `Field` are not all part of the promise (only the documented ones), the roadmap page from docs/ROADMAP.md. Every code sample is checked against the real API or `examples/blog`.
  - Done when: the site builds and no page shows `Role.Grant`, `c.DB` as the store type or the old rule setter names.
  - Check: `npm --prefix website install && npm --prefix website run build`
- [x] chore: bump the version to 0.7.0
  - Do: set `VERSION` to `0.7.0`. Mark v0.7 as released in docs/ROADMAP.md and the SPEC "Current state".
  - Done when: `VERSION` is `0.7.0`.
  - Check: `go build ./... && go vet ./...`

## fix: install and first run

- [ ] fix: stop requiring a patched Go toolchain from every user
  - Do: `go.mod` currently says `go 1.26.12`, so `go install` and every Project that imports Orbit must use Go 1.26.12 or newer (found by installing v0.7.0 from the module proxy), while the docs say Go 1.25. Set the `go` line to the lowest version the dependencies allow (try `go 1.25.0`, then `go mod tidy`), and keep CI on the patched toolchain with a `toolchain go1.26.12` line, which only affects this module's own builds (setup-go reads it). Make the scaffolded `go.mod`, the Dockerfile image tag, `website/.../quickstart.md` and `docs/PROGRESS.md` say the same version.
  - Done when: `go.mod` has a `go` line equal to the documented minimum, `go build ./... && go test ./...` pass on that minimum (`GOTOOLCHAIN=go1.25.x` if available, else say so), and the scaffold output no longer forces 1.26.12.
  - Check: `go build ./... && go vet ./... && go test ./...`
- [ ] fix: show the module version in `orbit version` for `go install` builds
  - Do: when `version` is still `dev`, use the main module version from `debug.ReadBuildInfo`.
  - Done when: a test covers both branches; release binaries keep the ldflags value.
  - Check: `go test ./cmd/orbit/...`

## feat: mail templates and invitations

- [ ] feat: send HTML mail and let Projects replace the auth mail texts
  - Do: per docs/SPEC.md (v1.0). `Message` gets `HTML string`; the SMTP mailer sends `multipart/alternative` when both `Text` and `HTML` are set, HTML only when `Text` is empty, plain text as now; the log mailer prints both. `app.MailTemplate(kind MailKind, t MailTemplate)` with `MailVerify`, `MailReset`, `MailChangeEmail`, `MailInvite` and `MailTemplate{Subject, Text, HTML string}`; Subject and Text are `text/template`, HTML is `html/template`, all with `{{.Email}}`, `{{.Link}}`, `{{.Token}}`, `{{.Expires}}` (for example "24 hours"). A template that fails to parse is a startup error; one that fails to execute is logged and the mail is not sent. The built-in texts stay the default.
  - Done when: tests cover each kind with and without a template, HTML escaping of the email in HTML, a broken template at startup, and the multipart output.
  - Check: `go test ./internal/mail/... ./internal/auth/... ./...`
- [ ] feat: send mail from Project code
  - Do: `app.SendMail(ctx, Message) error` uses the configured mailer (SMTP, the development log or the one set with `app.Mailer`) and returns an error when mail is disabled.
  - Done when: tests cover the log mailer, a custom mailer and the disabled case.
  - Check: `go test ./...`
- [ ] feat: invite a user by email
  - Do: `app.Auth().Invite(ctx, fields map[string]any) (*User, error)` creates a passwordless user from `fields` (email required, other declared users fields such as the role allowed, never `verified`), issues a token with purpose `invite` valid 7 days and mails the `MailInvite` template with a link to `<APP_URL>/accept-invite?token=...`. `POST /api/auth/reset-password` also accepts an invite token: it sets the password, marks the user verified and consumes the token. An address that already exists returns the same error as `CreateUser` and sends nothing. Inviting needs no new HTTP endpoint: Projects expose it from their own route with their own permission check, shown in the docs.
  - Done when: tests cover the invite mail, accepting it, an expired and a reused token, an existing email, a role field, `verified` being refused, and the example route returning 403 for a non-admin.
  - Check: `go test ./internal/auth/... ./...`

## docs: v1.0 documentation and release

- [ ] docs: finish the user documentation for v1.0
  - Do: a guide for mail templates, `SendMail` and invitations with a full admin-invite route sample; a "Going to production" page (ENV=production, strong JWT_SECRET, HTTPS through a reverse proxy, `TRUST_PROXY`, CORS, rate limit groups, backups, health and readiness, Docker and the PostgreSQL profile); an "Auth features" section on the auth guide that lists what is included and what is not (two-factor authentication, magic links, email codes, passkeys, session list, organizations) with the Orbit way to build each or the note that it is not planned; check the quickstart by running it from `go install` to the first request; update the roadmap page and the compatibility paragraph (the promise now starts). Every code sample is checked against the real API or `examples/blog`.
  - Done when: the site builds and a reader can go from install to a deployed container without leaving the site.
  - Check: `npm --prefix website install && npm --prefix website run build`
- [ ] chore: bump the version to 1.0.0
  - Do: set `VERSION` to `1.0.0`. Mark v1.0 as released in docs/ROADMAP.md and the SPEC "Current state", and replace the SPEC sentences that say the API may still change with the compatibility promise. Move the deferred ideas (two-factor authentication, magic links and email codes, session list and revocation, passkeys, TypeScript client generation, gRPC plugin and its prerequisites) under "When there is demand".
  - Done when: `VERSION` is `1.0.0`.
  - Check: `go build ./... && go vet ./...`

