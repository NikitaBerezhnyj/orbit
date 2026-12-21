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
| `POST /api/auth/change-password`, `change-email`, `confirm-email-change`, `DELETE /api/auth/me` | see [Account management](#account-management) | |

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

## Account management

These endpoints need an access token and share the auth [rate limit](/orbit/guides/rate-limiting/).

| Endpoint | Body | Result |
| -------- | ---- | ------ |
| `POST /api/auth/change-password` | `current_password`, `new_password` | 200; every other session of the user is revoked, the current one stays |
| `POST /api/auth/change-email` | `email` (new), `password` | 200; a single-use token, valid 24 hours, is mailed to the new address |
| `POST /api/auth/confirm-email-change` | `token` | 200; the address is switched and marked verified, the other sessions are revoked |
| `DELETE /api/auth/me` | `password` | 204; the user is deleted with sessions, refresh tokens and OAuth identities |

- A user without a password (signed up through [OAuth](/orbit/guides/oauth/)) can set a first password without `current_password`, and can change the email or delete the account without `password`.
- `change-email` always answers 200, so it never reveals whether an address is taken. A token for an address that became taken answers the generic 400.
- The link in the mail is `APP_URL/confirm-email?token=...`. Your frontend serves that page and posts the token to `confirm-email-change`. Mail must be configured, see [Password reset and email verification](/orbit/guides/mail/).
- Relations that point to the user follow their `OnDelete`; a `Restrict` relation makes `DELETE /api/auth/me` answer 409. `BeforeDelete` hooks of `users` run inside the deletion, and an error from one answers 400.

## Auth features

Included: email and password with argon2id, access and rotating refresh tokens, logout that revokes the session, [password reset and email verification](/orbit/guides/mail/), [account management](#account-management), [roles and permissions](/orbit/guides/permissions/), [rate limiting](/orbit/guides/rate-limiting/) and [social login](/orbit/guides/oauth/).

Not included, and how to build each with Orbit:

| Feature | Status | The Orbit way |
| ------- | ------ | ------------- |
| Two-factor authentication | not planned for v1.0 | Add a `totp_secret` field with `UserFields`, check the code in your own [custom route](/orbit/guides/custom-routes/) that you call after login, and keep the secret out of the API with a read rule. |
| Magic links | not planned for v1.0 | A collection of hashed single-use tokens, a custom route that creates one and mails it with [`app.SendMail`](/orbit/guides/mail-templates/), and a second route that exchanges it. |
| Email codes | not planned for v1.0 | The same as magic links with a short numeric code, stored hashed with an expiry and a [rate limit group](/orbit/guides/rate-limiting/) on the route. |
| Passkeys (WebAuthn) | not planned | Use a WebAuthn library in a [plugin](/orbit/guides/plugins/) or route, or sign in through an [OAuth provider](/orbit/guides/oauth/) that supports passkeys. |
| Session list and revocation | not planned for v1.0 | Logout revokes one session and a password change revokes the others. A list needs session endpoints that do not exist yet. |
| Invitations | not planned for v1.0 | An `invites` collection with a token, a role and an expiry, mailed with `app.SendMail`, and a `BeforeCreate` hook on `users` or a custom route that consumes it. |
| Organizations | not planned | Declare an `organizations` and a `members` collection with [relations](/orbit/guides/relations/) and write [rules](/orbit/guides/rules/) that filter by membership. Multi-tenancy is out of scope. |

## Social login

Users can also sign in with Google, GitHub and others through the [OAuth plugin](/orbit/guides/oauth/). Such users have no password.

## Promoting a user

v0.1 has no API to change a role. Promote a user from your own code, for example from a custom route using `c.DB`, or directly in the database.
