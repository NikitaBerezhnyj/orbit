# Roadmap

Versions after v1.0 (v0.1 to v1.0 are released). Every version ends with a documentation update on the website and a tagged release. Scope of a later version is decided when it is planned; this file only keeps deferred work from being forgotten.

## v1.0: released
The public API is frozen under the compatibility promise: semantic versioning, the public API is package `orbit` and `plugins/*`, `internal/` is not covered. It added mail templates, `app.SendMail`, the production guide and a checked quickstart.

## When there is demand
- Two-factor authentication, magic links and email codes, passkeys, a session list with revocation, invitations. All are additive.
- TypeScript client generation from the OpenAPI spec.
- Faster hot reload (a warm database connection or incremental rebuilds), if restart time hurts.
- Dynamic plugins, only if compile-time plugins prove too limiting.
- WebSocket as a plugin, for clients that stream data to the server (games, collaborative editing). It needs a third-party library.
- Several files per field, a sweeper for orphaned files, presigned S3 URLs, a ticket-less browser flow for realtime.
- Reverse relations in `expand`.
- A gRPC plugin (`plugins/grpc`) for service-to-service calls. It first needs optional plugin start and stop interfaces, `app.Ctx(ctx, user)` for use outside an HTTP request and `Auth().Authenticate(ctx, accessToken)`, all additive. It would add `grpc-go` as a dependency of that plugin only.
- CORS groups with different policies per route pattern.

## Deliberately not planned
Multi-tenancy, sandboxing untrusted code, distributed or autoscaling features, caching and message brokers (solved outside Orbit).
