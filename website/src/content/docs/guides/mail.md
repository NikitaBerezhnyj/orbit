---
title: Password reset and email verification
description: The Mailer, SMTP settings and the token endpoints.
sidebar:
  order: 7
---

Password reset and email verification send mail through an `orbit.Mailer`.

## Mailer and SMTP

By default Orbit sends through SMTP with STARTTLS, configured by `SMTP_HOST`, `SMTP_PORT` (default 587), `SMTP_USER`, `SMTP_PASS` and `SMTP_FROM`. It refuses to send without STARTTLS unless the host is loopback. Implicit TLS (port 465) is not supported.

- `ENV=development` without `SMTP_HOST`: messages are printed to the log.
- `ENV=production` without `SMTP_HOST`: mail is disabled, startup logs a warning and the mail endpoints answer 404.

Replace the sender with your own implementation:

```go
type Mailer interface {
	Send(ctx context.Context, m orbit.Message) error
}

app.Mailer(myMailer)
```

`orbit.Message` has `To`, `Subject`, `Text` (plain text) and `HTML`. To change the texts of the auth mails or send your own mail, see [Mail templates and SendMail](/orbit/guides/mail-templates/).

## Links go to your frontend

Mails link to `APP_URL` (default `http://localhost:<PORT>`):

- `APP_URL/reset-password?token=...`
- `APP_URL/verify-email?token=...`

Orbit serves no such pages. Your frontend reads the token and posts it to the API below.

## Password reset

| Endpoint                          | Body                    | Result |
| --------------------------------- | ----------------------- | ------ |
| `POST /api/auth/forgot-password`  | `email`                 | always 200 |
| `POST /api/auth/reset-password`   | `token`, `password`     | 200, or 400 for an invalid or expired token |

`forgot-password` answers the same way and in the same time whether or not the email is registered. Tokens are random, stored hashed, single-use and valid for 1 hour. A successful reset revokes every session of the user.

## Email verification

`users.verified` is a built-in boolean, false at registration. A verification mail is sent on registration when mail is available.

| Endpoint                              | Body      | Result |
| ------------------------------------- | --------- | ------ |
| `POST /api/auth/request-verification` | none, `Authorization` header | 200; 404 without mail |
| `POST /api/auth/verify`               | `token`   | 200, or 400 for an invalid or expired token |

Tokens are valid for 24 hours. Login does not require verification. Rules decide what an unverified user may do through `c.User.Verified`:

```go
app.CreateRule("posts", func(c *orbit.Ctx) bool { return c.User != nil && c.User.Verified })
```

Clients cannot set `verified`: the records API answers 400 for a `users` body containing it, and registration ignores it.
