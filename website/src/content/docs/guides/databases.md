---
title: Databases
description: SQLite and PostgreSQL behind one DB_URL.
sidebar:
  order: 9
---

Orbit runs on SQLite or PostgreSQL. `DB_URL` is the only database setting and its scheme picks the driver. Nothing is guessed from the shape of a path.

| `DB_URL`                                   | Database                  |
| ------------------------------------------ | ------------------------- |
| `sqlite:./orbit.db`                        | SQLite file (the default) |
| `sqlite::memory:`                          | SQLite in memory          |
| `postgres://user:pass@host:5432/db?sslmode=disable` | PostgreSQL       |
| `postgresql://user:pass@host:5432/db`      | PostgreSQL                |

Any other value, including a bare path without a scheme, stops startup with an error that lists the accepted forms.

## What is the same

Rules, filters, the records API, hooks, auth and migrations behave identically on both databases, including the protection against destructive changes. Timestamps are stored as RFC 3339 UTC text in both.

## What differs

- Migrations: PostgreSQL uses native `ALTER TABLE`; SQLite rebuilds the table inside the migration transaction.
- Bool fields are `BOOLEAN` on PostgreSQL and `INTEGER` on SQLite. The API returns JSON booleans for both.
- SQLite is a single file in one process. PostgreSQL fits several app instances and managed backups.
- An in-memory SQLite database lives in one connection and is gone when the process exits.

## Raw SQL

`c.DB.Raw()` is the plain `*sql.DB`. Raw SQL is not translated, so it must use the active database's syntax: `?` placeholders on SQLite, `$1` on PostgreSQL. Code that must run on both should avoid raw SQL. Inside a hook, `c.DB` is bound to the hook's transaction; do not use `Raw()` there on an in-memory database, it can deadlock.

## No data transfer

Orbit does not copy data between SQLite and PostgreSQL. Pick the database before you have data you care about, or move the data yourself with the tools of both databases. A tool for this is on the [roadmap](/orbit/reference/roadmap/).
