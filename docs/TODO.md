# TODO

Plan for v0.1. Later versions: docs/ROADMAP.md. Read docs/SPEC.md, docs/GLOSSARY.md and docs/adr/ before starting a task. The check for every Go task is at least `go build ./... && go vet ./... && go test ./...`.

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

- [ ] chore: add the check, build and release workflow
  - Do: `.github/workflows/release.yml`. On push and pull request: `go vet`, `go test ./...`, `go build ./...` with the Go version from `go.mod`. On tags `v*`: build the `orbit` CLI with `CGO_ENABLED=0` for linux, darwin and windows on amd64 and arm64, inject the version with `-ldflags`, name archives `orbit_<version>_<os>_<arch>`, add a checksums file and publish them to a GitHub Release with the `gh` CLI. Least-privilege `permissions`.
  - Done when: the workflow file is valid YAML with the described jobs.
- [ ] chore: add the website deployment workflow
  - Do: `.github/workflows/docs.yml`. On push to `main` touching `website/**` or `docs/ROADMAP.md`, and on manual dispatch: install Node, `npm ci` and build in `website/`, upload the Pages artifact and deploy with the official `actions/configure-pages`, `actions/upload-pages-artifact`, `actions/deploy-pages`. Permissions `pages: write`, `id-token: write`, `contents: read`.
  - Done when: the workflow file is valid YAML with the described jobs.
