# Two databases through a small Dialect interface and one DB_URL

Orbit supports SQLite and PostgreSQL. Everything above the store is written once; a `Dialect` hides only what differs: placeholders, column types, schema introspection, how a column change is applied (table rebuild on SQLite, `ALTER TABLE` on PostgreSQL) and recognising unique and foreign-key errors. The database is chosen by one setting, `DB_URL`, whose scheme (`sqlite:` or `postgres://`) names the driver explicitly; unknown values are an error, so a path and a driver can never disagree.

## Considered Options
- An ORM or a migration library: rejected, it brings dependencies and hides the SQL Orbit generates.
- Separate store implementations per database: rejected, filters, CRUD and migration diffing would be duplicated.
- `DB_DRIVER` plus `DB_PATH`/`DB_URL`: rejected, two settings that must agree.
- Guessing the driver from the string: rejected, fragile; the scheme is declared, not inferred.

## Consequences
`Ctx.DB.Raw()` is a plain `*sql.DB`, so raw SQL uses the active database's syntax. There is no data transfer between the databases.
