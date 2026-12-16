---
title: CLI reference
description: The orbit commands.
sidebar:
  order: 1
---

Run all commands except `init` inside the project directory.

| Command                     | What it does                                          |
| --------------------------- | ----------------------------------------------------- |
| `orbit init <module> [dir]` | scaffold a new project in `dir` (default `.`)         |
| `orbit dev`                 | rebuild and restart the project on change             |
| `orbit start`               | build and run the project (`serve`)                   |
| `orbit migrate [flags]`     | build the project and run its migrations              |
| `orbit transfer --to <url>` | copy the data to another, empty database              |

## init

Creates `go.mod`, `main.go`, `.env` with a generated `JWT_SECRET`, `.env.example`, `.gitignore`, `Dockerfile` and `docker-compose.yaml`, then runs `go mod tidy`.

## dev

Watches `.go` files, `go.mod` and `.env` recursively, debounces changes, rebuilds and restarts the process. On a build error it prints the compiler output and keeps the previous process running. Logs go to stderr. On Windows the child is killed instead of interrupted, so it gets no graceful shutdown.

## start

Builds the project to `.orbit/app` and runs it with `serve`.

## migrate

Builds the project and runs `migrate`. Flag: `--allow-destructive` applies destructive changes without asking. See [migrations](/orbit/guides/migrations/).

## transfer

Builds the project and runs `transfer --to <DB_URL>`: copies the data from the current `DB_URL` to the target and prints row counts. The target must be empty. See [moving data between databases](/orbit/guides/databases/#moving-data-between-databases).

## The project binary

Your own binary accepts the same commands without the CLI: `./app serve` (default) and `./app migrate [--allow-destructive]` and `./app transfer --to <DB_URL>`.
