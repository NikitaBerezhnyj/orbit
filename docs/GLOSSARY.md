# Orbit

Self-hosted backend platform for Go. A developer describes data, access and behaviour in Go code and gets a running API.

## Language

**Orbit**:
The library and CLI together.
_Avoid_: framework, BaaS, runtime

**Project**:
The developer's own Go module that imports Orbit and is built into one binary.
_Avoid_: app (when meaning the module), service

**App**:
The `orbit.App` value created in a **Project**'s `main`; it holds all **Collections**, **Rules**, **Hooks** and **Roles**.
_Avoid_: server, instance

**Collection**:
A named set of **Records** with a fixed schema, stored as one SQL table and exposed as REST resources.
_Avoid_: table, model, entity

**Field**:
One typed, named column of a **Collection** (string, int, float, bool, time, password), with constraints such as required or unique.
_Avoid_: column, attribute

**Relation**:
A **Field** whose value is the id of a **Record** in another **Collection**, backed by a foreign key; its delete policy says what happens to the referencing **Records** (cascade, set null or restrict).
_Avoid_: reference, link, foreign key (that is the storage mechanism)

**Expand**:
Including the **Record** a **Relation** points to inside the response, next to its id; limited by the target **Collection**'s read **Rule**.
_Avoid_: join, populate

**Record**:
One row of a **Collection**, read and written through typed getters.
_Avoid_: document, row, item

**User**:
A **Record** of the built-in `users` **Collection**, able to sign in with email and password.
_Avoid_: account, member

**Role**:
A named permission class declared in code and assigned to every **User**; compared as a typed value, never as a loose string.
_Avoid_: group, permission level

**Rule**:
Per-**Collection**, per-operation code that decides what the caller may do; for read, update and delete it returns a **Filter**.
_Avoid_: policy, permission, guard

**Filter**:
A condition over **Fields** that Orbit adds to the SQL of an operation, so a **Rule** limits which **Records** are reachable.
_Avoid_: predicate, where-clause

**Hook**:
Code run before or after a create, update or delete of a **Collection**'s **Records**; a before-**Hook** can change the **Record** or abort the operation.
_Avoid_: trigger, callback, middleware

**Ctx**:
The value passed to **Rules** and **Hooks**, carrying the current **User** (if any), the HTTP request and database access.
_Avoid_: session, context (reserved for Go's `context`)

**Permission**:
A named capability declared in code and granted to **Roles**; a **User** has it when their **Role** holds it.
_Avoid_: scope, privilege

**Typed record**:
A Go struct bound to a **Collection** that gives typed access to its **Records**; it never defines the schema.
_Avoid_: model, entity

**Plugin**:
Go code installed with `app.Use` that extends an **App** through its public API, such as a storage backend.
_Avoid_: extension, module, addon

**Storage**:
Where uploaded files are kept: local disk by default, replaceable by a **Plugin** such as S3.
_Avoid_: bucket, file system

**Subscription**:
An open realtime stream of one client that receives events only for the **Records** its **Rules** allow it to read.
_Avoid_: channel, listener

**Ticket**:
A short-lived, single-use value that lets a browser open a **Subscription** without sending an `Authorization` header.
_Avoid_: session, token (those are the sign-in credentials)

## Mail

**Mailer**:
The component that delivers email for password reset and verification; SMTP by default, replaceable by the **Project**.
_Avoid_: email service, SMTP client

## Schema changes

**Migration**:
The set of SQL changes that brings the database in line with the **Collections** declared in code.
_Avoid_: upgrade, sync

**Safe change**:
A **Migration** step that loses no data: creating a **Collection**, adding a **Field**, adding an index.

**Destructive change**:
A **Migration** step that can lose data: dropping or renaming a **Collection** or **Field**, narrowing a type, removing a **Role** still in use. Applied only after explicit confirmation.
_Avoid_: dangerous migration, breaking migration

## Development

**Dev mode**:
`orbit dev`: watches the **Project**'s Go files, rebuilds on change and restarts the **Project**'s binary.
_Avoid_: hot reload (it restarts the process; state is not preserved)
