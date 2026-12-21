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

`c.DB.Raw()` is the plain `*sql.DB`. Raw SQL is not translated, so it must use the active database's syntax: `?` placeholders on SQLite, `$1` on PostgreSQL. Code that must run on both should avoid raw SQL. Inside a hook, `c.DB` (an `orbit.DB`) is bound to the hook's transaction; do not use `Raw()` there on an in-memory database, it can deadlock.

## Moving data between databases

`transfer` copies the data from the database in `DB_URL` to another one, in either direction between SQLite and PostgreSQL:

```
orbit transfer --to postgres://user:pass@host:5432/db
```

The compiled binary takes the same command: `./app transfer --to <DB_URL>`.

- The source is the current `DB_URL`; run the command with the old value still set.
- The target must hold no data in the collections. Otherwise the command refuses and changes nothing. The target must differ from the source.
- Orbit creates the schema on the target, then copies `users` and your collections in dependency order inside one transaction. If anything fails, nothing is written.
- It prints the row count per table.
- Sessions and tokens (`_orbit_*` tables) are not copied, so users sign in again. Roles come from your code.

Afterwards, set `DB_URL` to the target and start the app.

## Backups

Do not copy a live SQLite file with `cp`: it can be caught mid-write, and in WAL mode the `-wal` file holds recent changes. Take a consistent copy while the app runs with the `sqlite3` tool:

```
sqlite3 orbit.db ".backup backup.db"
sqlite3 orbit.db "VACUUM INTO 'backup.db'"
```

`VACUUM INTO` needs a target file that does not exist yet. Uploaded files on local disk (`STORAGE_PATH`) are not in the database; back that directory up too. For PostgreSQL use `pg_dump`:

```
pg_dump "postgres://user:pass@host:5432/db" > backup.sql
```
