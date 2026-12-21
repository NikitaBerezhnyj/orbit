---
title: Configuration
description: Environment variables and the .env file.
sidebar:
  order: 2
---

`orbit.New()` loads a `.env` file from the working directory if it exists, then reads the environment. Schema, rules and hooks come from code, not from configuration.

| Variable      | Default                  | Meaning |
| ------------- | ------------------------ | ------- |
| `PORT`        | `8080`                   | HTTP port |
| `DB_URL`      | `sqlite:./orbit.db`      | database, see [Databases](/orbit/guides/databases/): `sqlite:<path>`, `sqlite::memory:`, `postgres://...` |
| `JWT_SECRET`  | none                     | required, at least 32 characters, signs access tokens |
| `ENV`         | `development`            | `development` or `production` |
| `APP_URL`     | `http://localhost:<PORT>` | base URL of your frontend, used in links in [reset and verification mails](/orbit/guides/mail/) and, with `/api/auth/oauth/<provider>/callback`, as the callback URL of [OAuth login](/orbit/guides/oauth/) |
| `STORAGE_PATH` | `./orbit-files`        | directory for uploaded files on local disk, see [File fields and storage](/orbit/guides/files/) |
| `SMTP_HOST`   | none                     | SMTP server; without it mail is logged in development and disabled in production |
| `SMTP_PORT`   | `587`                    | SMTP port (STARTTLS) |
| `SMTP_USER`   | none                     | SMTP user, optional |
| `SMTP_PASS`   | none                     | SMTP password, optional |
| `SMTP_FROM`   | none                     | sender address of outgoing mail |
| `CORS_ORIGINS` | none                    | comma-separated origins allowed by [CORS](/orbit/guides/cors/), `*` allows any; unset leaves CORS off |
| `TRUST_PROXY` | `false`                  | `true` takes the client IP from `X-Forwarded-For` for [rate limiting](/orbit/guides/rate-limiting/); enable only behind a proxy that overwrites the header |

`orbit.New()` returns an error when `JWT_SECRET` is missing or shorter than 32 characters, and the server refuses to start when `DB_URL` is not one of the accepted forms.

`orbit init` generates a random `JWT_SECRET` into `.env` and writes `.env.example` with placeholder values. Commit `.env.example`, never `.env`. Changing `JWT_SECRET` invalidates all access tokens.

`GET /health` answers 200 while the process runs (liveness). `GET /ready` answers 200 when the database answers a ping within 2 seconds and 503 otherwise (readiness). See [Deployment](/orbit/guides/deployment/).
