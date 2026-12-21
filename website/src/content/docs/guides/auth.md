---
title: Users, roles and auth
description: The built-in users collection, typed roles and the auth endpoints.
sidebar:
  order: 3
---

## Users

Orbit adds a built-in `users` collection with a unique `email`, a `password` stored as an argon2id hash, a role and a `verified` flag (see [email verification](/orbit/guides/mail/)). `role_id` is a foreign key to the roles table. Add your own fields with `UserFields`:

```go
app.UserFields(orbit.Fields{
	"name": orbit.String(),
})
```

Like any collection, `users` is reachable through the records API only when you declare rules for it.

## Roles

Roles are typed values declared in code. Every app that serves or migrates must declare its roles and a default role:

```go
const (
	Admin = orbit.Role("admin")
	User  = orbit.Role("user")
)

app.Roles(Admin, User)
app.DefaultRole(User)
```

New users receive the default role. A client can never choose its own role at registration. Using an undeclared role fails at startup. Removing a declared role that users still hold is a [destructive migration](/orbit/guides/migrations/).

Rules read the role from `c.User.Role` and compare it with the typed value:

```go
if c.User.Role == Admin {
	return orbit.Allow()
}
```

## Auth endpoints

| Endpoint                      | Body                         | Result                                   |
| ----------------------------- | ---------------------------- | ---------------------------------------- |
| `POST /api/auth/register`     | `email`, `password`, custom user fields | 201 with tokens and user       |
| `POST /api/auth/login`        | `email`, `password`          | 200 with tokens and user                 |
| `POST /api/auth/refresh`      | `refresh_token`              | 200 with a new token pair                |
| `POST /api/auth/logout`       | `refresh_token`              | 204, the session is revoked              |
| `GET /api/auth/me`            | none, `Authorization` header | the current user                         |
| `POST /api/auth/forgot-password`, `reset-password` | see [Password reset](/orbit/guides/mail/) | |
| `POST /api/auth/request-verification`, `verify` | see [Email verification](/orbit/guides/mail/) | |

Register and login answer:

```json
{ "access_token": "...", "refresh_token": "...", "user": { "id": "...", "email": "me@example.com", "role_id": "user" } }
```

Send the access token as `Authorization: Bearer <access_token>`. A request without the header is anonymous (`c.User` is nil). An invalid token answers 401.

- Passwords must have at least 8 characters.
- Access tokens last 15 minutes. Refresh tokens last 30 days, are stored hashed and rotate on every use.
- Using a refresh token a second time revokes the whole session.
- A failed login never reveals whether the email exists. A duplicate registration answers with the generic `registration failed`.
- Logout takes effect immediately: access tokens of a revoked session are rejected.
- All `/api/auth/*` routes are [rate limited](/orbit/guides/rate-limiting/) and answer 429 over the limit.

## Social login

Users can also sign in with Google, GitHub and others through the [OAuth plugin](/orbit/guides/oauth/). Such users have no password.

## Promoting a user

v0.1 has no API to change a role. Promote a user from your own code, for example from a custom route using `c.DB`, or directly in the database.
