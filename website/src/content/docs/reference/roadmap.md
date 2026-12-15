---
title: Roadmap
description: What comes after v0.1.
sidebar:
  order: 3
---

Every version ends with a documentation update and a tagged release. The scope of a later version is decided when it is planned.

## v0.2: production readiness

- PostgreSQL behind the same database layer.
- Password reset by email (SMTP mailer, single-use expiring tokens).
- Relations between collections, included in the migration diff.
- Rate limiting for auth endpoints.
- Email verification on registration.
- A Docker Compose profile with PostgreSQL.

## v0.3: developer experience

- Typed records with generics over Go structs, without breaking the builder API.
- OpenAPI specification generated from collections, with a Swagger UI.
- Roles with permissions that rules can check.
- Faster reload in dev mode if restart time hurts.

## v0.4: realtime and extensions

- Realtime subscriptions (SSE or WebSocket) that respect rules.
- Compile-time plugins, first one for file storage on local disk and S3.

## v1.0: stability

- Frozen public API, a compatibility promise and a migration guide from 0.x.
- Generated client SDKs, TypeScript first.
- Dynamic plugins only if compile-time plugins prove too limiting.

## Not planned

Multi-tenancy, sandboxing untrusted code, distributed or autoscaling features, caching and message brokers. Solve these outside Orbit.
