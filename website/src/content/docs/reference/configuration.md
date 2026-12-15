---
title: Configuration
description: Environment variables and the .env file.
sidebar:
  order: 2
---

`orbit.New()` loads a `.env` file from the working directory if it exists, then reads the environment. Schema, rules and hooks come from code, not from configuration.

| Variable     | Default       | Meaning                                                  |
| ------------ | ------------- | -------------------------------------------------------- |
| `PORT`       | `8080`        | HTTP port                                                |
| `DB_URL`     | `sqlite:./orbit.db` | database: `sqlite:<path>` or `sqlite::memory:`     |
| `JWT_SECRET` | none          | required, at least 32 characters, signs access tokens    |
| `ENV`        | `development` | `development` or `production`                            |

`orbit.New()` returns an error when `JWT_SECRET` is missing or shorter than 32 characters.

`orbit init` generates a random `JWT_SECRET` into `.env` and writes `.env.example` with placeholder values. Commit `.env.example`, never `.env`. Changing `JWT_SECRET` invalidates all access tokens.

`GET /health` answers 200 and can be used for health checks.
