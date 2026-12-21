# Roadmap

Versions after v0.6 (v0.1 to v0.6 are released). Every version ends with a documentation update on the website and a tagged release. Scope of a later version is decided when it is planned; this file only keeps deferred work from being forgotten.

## v1.0: stability
- Hot reload that keeps the database connection warm, or faster incremental rebuilds, if restart time hurts.
- Freeze the public API after the v0.6 audit and state the compatibility promise (a short note, no migration guide).
- Generated client SDKs (TypeScript first) from the OpenAPI spec.
- Evaluate dynamic plugins only if compile-time plugins prove too limiting.
- Docs update.

## When there is demand
- WebSocket as a plugin, for clients that stream data to the server (games, collaborative editing). It needs a third-party library.
- Several files per field, a sweeper for orphaned files, presigned S3 URLs, a ticket-less browser flow for realtime.
- Reverse relations in `expand`.
- A gRPC plugin (`plugins/grpc`) for service-to-service calls, only if there is demand. It first needs optional plugin start and stop interfaces, `app.Ctx(ctx, user)` for use outside an HTTP request and `Auth().Authenticate(ctx, accessToken)`, all additive. It would add `grpc-go` as a dependency of that plugin only.
- CORS groups with different policies per route pattern.

## Deliberately not planned
Multi-tenancy, sandboxing untrusted code, distributed or autoscaling features, caching and message brokers (solved outside Orbit).
