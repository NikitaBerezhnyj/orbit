# Roadmap

Versions after v0.3 (v0.1, v0.2 and v0.3 are released). Every version ends with a documentation update on the website and a tagged release. Scope of a later version is decided when it is planned; this file only keeps deferred work from being forgotten.

## v0.4: realtime and extensions
- Realtime subscriptions (SSE or WebSocket) that respect rules.
- Webhook support, including `orbit.File` (multipart upload) and `orbit.Download` (file and stream responses) for typed routes, designed against real webhook and upload cases (deferred from v0.3).
- Compile-time plugins (`import _ "github.com/.../orbit/plugins/..."`), first plugin file storage with local disk and S3.
- Docs update.

## v1.0: stability
- Hot reload that keeps the database connection warm, or faster incremental rebuilds, if restart time hurts.
- Reverse relations in `expand` (deferred from v0.3).
- Freeze the public API, document the compatibility promise, migration guide from 0.x.
- Generated client SDKs (TypeScript first) from the OpenAPI spec.
- Evaluate dynamic plugins only if compile-time plugins prove too limiting.
- Docs update.

## Deliberately not planned
Multi-tenancy, sandboxing untrusted code, distributed or autoscaling features, caching and message brokers (solved outside Orbit).
