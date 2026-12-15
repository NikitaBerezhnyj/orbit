---
title: Migrations
description: How schema changes reach the database, and what counts as destructive.
sidebar:
  order: 10
---

On `serve` and `migrate`, Orbit compares the collections and roles declared in code with the database.

## Safe changes

Creating a collection, adding a field and adding an index lose no data. Orbit applies them automatically on start. Changes are grouped per collection and applied in one transaction.

A required field added to a non-empty table without a default is an error, not a step. Give it a default.

## Destructive changes

A destructive change can lose data, so Orbit never applies it silently:

- dropping a collection or a field
- narrowing a column type
- adding `Unique()` over existing duplicate values (later duplicates are deleted)
- removing a role that users still hold (those users are deleted)
- adding a required relation to a non-empty table, or a relation over values that have no target (those rows are deleted)

Renames are not detected. A renamed field shows up as a new field plus a destructive drop of the old one.

On SQLite the diff sees storage types (integer, real, text). Changes such as int to bool or string to time are not detected there.

`orbit start` (and `serve`) applies only the safe changes and refuses to start while destructive changes are pending. It tells you to run `orbit migrate`.

## orbit migrate

```sh
orbit migrate
```

- In an interactive terminal it lists the destructive steps and asks `Apply them? [y/N]`.
- With `--allow-destructive` it applies them without asking.
- Without a terminal (CI, Docker) and without the flag it exits non-zero with a message naming the flag. It never waits for input.

```sh
orbit migrate --allow-destructive
```

A collection with any destructive step is held back entirely until confirmed.

## Relations

Collections are created in dependency order, so a collection can reference one declared later. Foreign keys are real constraints on both databases; on SQLite they are switched off while a table is rebuilt and checked again before the migration commits. A migration fails if the check finds a broken reference. See [Relations](/orbit/guides/relations/).

Dropping a collection that another dropped collection references is not ordered yet and may fail.

## PostgreSQL

On PostgreSQL migrations use `ALTER TABLE` in place instead of rebuilding the table, and they see real column types, so int to bool changes are detected there. Foreign keys are named `<table>_<column>_fkey` and unique constraints `<table>_<column>_key`.
