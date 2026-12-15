# Roadmap

Versions after v0.1 (v0.1 is the task list in docs/TODO.md). Every version ends with a documentation update on the website and a tagged release. Scope of a later version is decided when it is planned; this file only keeps deferred work from being forgotten.

## v0.2: production readiness
Planned task by task in docs/TODO.md; scope in docs/SPEC.md (PostgreSQL, relations, mailer with password reset and email verification, rate limiting, documentation).

## v0.3: developer experience
- Relation-aware queries: `expand` and joins, and rule filters that follow relations (deferred from v0.2).
- A tool to copy data between SQLite and PostgreSQL (deferred from v0.2).
- Typed records: generics over Go structs (`orbit.Collection[Post]`) on top of the builder schema, without breaking the builder API.
- OpenAPI specification generated from collections, with a served Swagger UI.
- Roles with permissions (a role grants named permissions that rules can check), building on the typed `Role`.
- Hot reload that keeps the database connection warm, or faster incremental rebuilds, if restart time hurts.
- Docs update.

## v0.4: realtime and extensions
- Realtime subscriptions (SSE or WebSocket) that respect rules.
- Compile-time plugins (`import _ "github.com/.../orbit/plugins/..."`), first plugin file storage with local disk and S3.
- Docs update.

## v1.0: stability
- Freeze the public API, document the compatibility promise, migration guide from 0.x.
- Generated client SDKs (TypeScript first) from the OpenAPI spec.
- Evaluate dynamic plugins only if compile-time plugins prove too limiting.
- Docs update.

## Deliberately not planned
Multi-tenancy, sandboxing untrusted code, distributed or autoscaling features, caching and message brokers (solved outside Orbit).
