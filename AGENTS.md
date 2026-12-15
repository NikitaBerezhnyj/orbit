# Orbit

Self-hosted backend platform for Go: a library plus a CLI. A user writes a small Go program that declares collections, rules and hooks; Orbit provides HTTP API, SQLite, auth, migrations and hot reload. Product details are in docs/SPEC.md, the plan in docs/TODO.md, later versions in docs/ROADMAP.md, discoveries in docs/PROGRESS.md, terms in docs/GLOSSARY.md, decisions in docs/adr/.

## Commands
- Build/check: `go build ./... && go vet ./... && go test ./...`
- PostgreSQL tests need `ORBIT_TEST_PG_URL` (see docs/PROGRESS.md); they skip when it is unset and fail when `ORBIT_REQUIRE_PG=1`.
- Run the CLI: `go run ./cmd/orbit <command>`
- Website (after the website tasks): `npm --prefix website install && npm --prefix website run build`

## Layout
- `/` (package `orbit`) — the only public API users import: `orbit.New`, collections, rules, hooks, roles. Re-export internal types as aliases, never expose `internal/` types by another name.
- `cmd/orbit/` — the CLI. It builds and runs the user's own binary; it never contains server logic.
- `internal/` — implementation: database and query builder, schema and migrations, auth, rules and filters, REST API, dev watcher. Few deep packages, not many thin ones.
- `website/` — Astro documentation site (GitHub Pages).
- `.github/workflows/` — CI/release and docs deployment.

## Conventions
- `main` is merged only by the user, or when the user asks. Work happens on `type/description` branches cut from `dev` and merged back into `dev`.
- Commit messages are one Conventional Commits subject (`feat: ...`), nothing else: no body, no trailers, no co-author or AI attribution.
- Go 1.25, no CGO (SQLite driver is `modernc.org/sqlite`). Standard library first; a new dependency needs a reason. Allowed for v0.1: `modernc.org/sqlite`, `golang-jwt/jwt/v5`, `golang.org/x/crypto`, `fsnotify`, `godotenv`, and for v0.2 `github.com/jackc/pgx/v5` (stdlib driver only).
- HTTP uses `net/http` with Go 1.22+ method patterns; no router library.
- Tests: standard `testing`, `httptest`, in-memory SQLite. Test behaviour users depend on (rules, auth, migrations), not wiring.
- No comments unless they explain a non-obvious why. No speculative options or extension points.
- Never read, print or commit `.env`. Document config in `.env.example` only.
- Security matters here: auth, rules and SQL building must use parameterised queries, argon2id, constant-time comparison, and never leak whether an email exists.
