# Roles are a typed value declared in code, stored in a table

`ctx.User.Role` is an `orbit.Role`, not a `string`, and every role is declared with `app.Roles(...)`. Changing a public `string` into a type later would break every user's code, while the storage can change freely behind it. Roles are stored in a roles table that users reference; undeclared roles fail at startup, and removing a role that users still hold is a destructive migration. Rejected: plain string roles (typos pass silently, hard to migrate) and a roles-only-in-database model (violates "everything is code").
