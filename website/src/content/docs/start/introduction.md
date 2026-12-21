---
title: Introduction
description: What Orbit is and why it works the way it does.
sidebar:
  order: 1
---

Orbit is a self-hosted backend platform for Go. It is a library plus a CLI. You write a small Go program, called a **project**, that declares collections, rules, hooks and roles. Orbit supplies the HTTP API, SQLite or PostgreSQL storage, relations, migrations, email and password auth with JWT (including password reset and email verification), rate limiting, CORS, file uploads with local disk or S3 storage, realtime events over SSE, plugins, and a dev mode that rebuilds and restarts on change.

The result is one process and one static binary that you fully control. Orbit suits solo developers, startups, pet projects and internal services.

## Philosophy

**Everything is code.** Schema, access rules and behaviour live in your Go program, next to the rest of your code. You review them in pull requests and test them with `go test`.

**A library, not a runtime.** Go cannot safely load user code into a running binary, so Orbit is not a prebuilt server you configure. Your project imports Orbit and compiles into its own binary. The `orbit` CLI builds it, runs it and restarts it on change.

**Rules are filters.** A read, update or delete rule returns a filter that Orbit adds to the SQL. Lists contain only the records the caller may see, and pagination stays correct. A record a rule hides looks like a record that does not exist.

**Deny by default.** A collection without a rule for an operation rejects that operation.

**Typed roles.** Roles are declared in code as `orbit.Role` values and compared as values, not as loose strings.

**Pure Go.** SQLite comes from `modernc.org/sqlite` and PostgreSQL from the pgx driver, so there is no CGO. Cross-compiling and Docker builds stay simple.

## Compatibility

Orbit follows semantic versioning. From v1.0 the promise holds: the API does not break within a major version, and a breaking change needs a new major version. Versions before 1.0 made no such promise. The public API is package `orbit` and the packages under `plugins/`; `internal/` is not covered and may change at any time. Types such as `Field` are aliases of internal types and show all their exported methods, but only the methods the documentation describes are part of the promise.

## What is not included

Reverse relations, WebSocket and an admin UI are not included. See the [roadmap](/orbit/reference/roadmap/).

## Next

Follow the [quickstart](/orbit/start/quickstart/) to get an API running in a few minutes.
