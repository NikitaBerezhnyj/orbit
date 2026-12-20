# Roadmap

Versions after v0.3 (v0.1, v0.2 and v0.3 are released; v0.4 and v0.5 are planned in docs/SPEC.md and docs/TODO.md). Every version ends with a documentation update on the website and a tagged release. Scope of a later version is decided when it is planned; this file only keeps deferred work from being forgotten.

## v1.0: stability
- Hot reload that keeps the database connection warm, or faster incremental rebuilds, if restart time hurts.
- Freeze the public API, document the compatibility promise, migration guide from 0.x.
- Generated client SDKs (TypeScript first) from the OpenAPI spec.
- Evaluate dynamic plugins only if compile-time plugins prove too limiting.
- Docs update.

## When there is demand
- WebSocket as a plugin, for clients that stream data to the server (games, collaborative editing). It needs a third-party library.
- Several files per field, a sweeper for orphaned files, presigned S3 URLs, a ticket-less browser flow for realtime.
- Reverse relations in `expand`.

## Deliberately not planned
Multi-tenancy, sandboxing untrusted code, distributed or autoscaling features, caching and message brokers (solved outside Orbit).
