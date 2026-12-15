# Orbit is a library plus a CLI, not a prebuilt server

Go cannot safely load user code into a running binary, and rules, hooks and schemas are Go code. So the user's Project imports Orbit and is compiled into its own binary; the `orbit` CLI builds it, runs it and restarts it in dev mode. A single universal `orbit` server binary was rejected: it could only run user logic through plugins or a subprocess protocol, which breaks "everything is code" and "one binary".

## Consequences
The Project's `main` calls `app.Run()`, which owns `serve` and `migrate`. The CLI only builds and launches it. Hot reload means rebuild and restart, not in-process reload.
