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

- Relation-aware queries: `expand` and joins, and rule filters that follow relations.
- A tool to copy data between SQLite and PostgreSQL.
- Typed records: generics over Go structs (`orbit.Collection[Post]`) on top of the builder schema, without breaking the builder API.
- OpenAPI specification generated from collections, with a served Swagger UI.
- Roles with permissions that rules can check.
- Hot reload that keeps the database connection warm, or faster incremental rebuilds, if restart time hurts.

## v0.4: realtime and extensions

- Realtime subscriptions (SSE or WebSocket) that respect rules.
- Compile-time plugins, the first one for file storage with local disk and S3.

## v1.0: stability

- Frozen public API, a documented compatibility promise and a migration guide from 0.x.
- Generated client SDKs, TypeScript first, from the OpenAPI spec.
- Dynamic plugins only if compile-time plugins prove too limiting.

## Not planned

Multi-tenancy, sandboxing untrusted code, distributed or autoscaling features, caching and message brokers. Solve these outside Orbit.
