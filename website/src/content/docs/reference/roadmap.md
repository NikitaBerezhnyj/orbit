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

## v0.6: hardening

CORS, rate limit groups, a correct client IP behind proxies, server timeouts, account management (change password, change email, delete account), a `/ready` probe, CI checks (race detector, staticcheck, govulncheck) and a compatibility note. See [CORS](/orbit/guides/cors/), [Rate limiting](/orbit/guides/rate-limiting/), [Authentication](/orbit/guides/auth/#account-management) and [Deployment](/orbit/guides/deployment/).

## v0.7: public API audit

The API changes before the freeze in v1.0, as breaking changes. `app.Grant(role, permissions...)` replaces `role.Grant`, so grants belong to one App. `c.DB` is the `orbit.DB` interface with a small set of methods, not the internal store. Access rules are `CreateRule`, `ReadRule`, `UpdateRule` and `DeleteRule`. Field builders and filter helpers are real functions, and `App.Use` after start panics. See [Roles and permissions](/orbit/guides/permissions/), [Custom routes](/orbit/guides/custom-routes/) and [Rules and filters](/orbit/guides/rules/).

## v1.0: stability

The public API is frozen after the v0.7 audit and the compatibility promise starts: semantic versioning, the public API is package `orbit` and the packages under `plugins/`, and `internal/` is not covered. The release adds mail templates and `app.SendMail`, and finishes the documentation: [Mail templates and SendMail](/orbit/guides/mail-templates/), [Going to production](/orbit/guides/production/) and the [auth feature list](/orbit/guides/auth/#auth-features).

## When there is demand

- WebSocket as a plugin, for clients that stream data to the server.
- Several files per field, a sweeper for orphaned files, presigned S3 URLs and a ticket-less browser flow for realtime.
- Reverse relations in `expand`.
- A gRPC plugin for service-to-service calls, if the public plugin API proves sufficient.
- Two-factor authentication, magic links and email codes, a session list with revocation, passkeys and invitations, see [Auth features](/orbit/guides/auth/#auth-features).
- Generated client SDKs, TypeScript first, from the OpenAPI spec.
- Hot reload that keeps the database connection warm, if restart time hurts.
- Optional plugin start and stop interfaces, `app.Ctx(ctx, user)` and `Auth().Authenticate`, only if a gRPC plugin needs them (additive).
- Dynamic plugins, only if compile-time plugins prove too limiting.
- CORS groups with different policies per route pattern.

## Not planned

Multi-tenancy, sandboxing untrusted code, distributed or autoscaling features, caching and message brokers. Solve these outside Orbit.
