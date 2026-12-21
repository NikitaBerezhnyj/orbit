# Permissions are declared and granted in code only

Roles are stored in a table because users reference them. Permissions are not stored: `orbit.Permission` values are declared in code, granted to roles with `app.Grant(role, ...)` and checked with `c.User.Can(p)`. Nothing is read from or written to the database, so adding or removing a permission never causes a migration or a destructive change, and a deploy is the only way to change who may do what, in line with "everything is code".

## Considered Options
- A permissions table editable at runtime: rejected, needs an admin surface and migrations, and makes access depend on data that is not in version control.

## Consequences
Changing grants requires a rebuild. Per-user grants are not possible. Grants are kept in the App, so two Apps in one process do not share them; a request's user keeps a reference to its App's table.
