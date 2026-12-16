---
title: Roadmap
description: What is released and what comes next.
sidebar:
  order: 3
---

Every version ends with a documentation update and a tagged release. The scope of a later version is decided when it is planned.

## v0.2: production readiness

PostgreSQL next to SQLite, relations between collections, a mailer with password reset and email verification, and rate limiting on auth endpoints. See [Databases](/orbit/guides/databases/), [Relations](/orbit/guides/relations/), [Password reset and email verification](/orbit/guides/mail/) and [Rate limiting](/orbit/guides/rate-limiting/).

## v0.3: developer experience

`expand` and filters across relations, roles with permissions, typed records, typed routes, an OpenAPI specification with Swagger UI, and `transfer` to copy data between SQLite and PostgreSQL. See [Relations](/orbit/guides/relations/), [Roles and permissions](/orbit/guides/permissions/), [Typed records](/orbit/guides/typed-records/), [Typed routes](/orbit/guides/typed-routes/), [OpenAPI](/orbit/guides/openapi/) and [Databases](/orbit/guides/databases/).

## v0.4: realtime and extensions

- Realtime subscriptions (SSE or WebSocket) that respect rules.
- Webhook support, including `orbit.File` (multipart upload) and `orbit.Download` (file and stream responses) for typed routes.
- Compile-time plugins, the first one for file storage with local disk and S3.

## v1.0: stability

- Hot reload that keeps the database connection warm, or faster incremental rebuilds, if restart time hurts.
- Reverse relations in `expand`.
- Frozen public API, a documented compatibility promise and a migration guide from 0.x.
- Generated client SDKs, TypeScript first, from the OpenAPI spec.
- Dynamic plugins only if compile-time plugins prove too limiting.

## Not planned

Multi-tenancy, sandboxing untrusted code, distributed or autoscaling features, caching and message brokers. Solve these outside Orbit.
