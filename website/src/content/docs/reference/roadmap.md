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

Compile-time plugins, file fields with local disk and S3 storage, `Upload` and `Download` in typed routes, and realtime subscriptions over SSE that respect rules. See [Plugins](/orbit/guides/plugins/), [File fields and storage](/orbit/guides/files/), [S3 storage](/orbit/guides/s3/), [Typed routes](/orbit/guides/typed-routes/) and [Realtime](/orbit/guides/realtime/).

## v0.5: OAuth login

Social login as a plugin, for Google, GitHub, Microsoft, GitLab, Discord and Apple, with a generic provider for others. Users linked by verified email, one-time code and PKCE handoff to the frontend, `OnLogin`, and `app.Auth()` for plugins. See [OAuth login](/orbit/guides/oauth/) and the [provider pages](/orbit/providers/google/).

## v1.0: stability

- Hot reload that keeps the database connection warm, or faster incremental rebuilds, if restart time hurts.
- Reverse relations in `expand`.
- Frozen public API, a documented compatibility promise and a migration guide from 0.x.
- Generated client SDKs, TypeScript first, from the OpenAPI spec.
- When there is demand: WebSocket as a plugin, several files per field, a sweeper for orphaned files, presigned S3 URLs and a ticket-less browser flow for realtime.
- Dynamic plugins only if compile-time plugins prove too limiting.

## Not planned

Multi-tenancy, sandboxing untrusted code, distributed or autoscaling features, caching and message brokers. Solve these outside Orbit.
